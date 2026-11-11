package subscription

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxBodySize ограничивает размер подписки: сотня серверов укладывается
// в десятки килобайт, всё остальное — подозрительно.
const maxBodySize = 4 << 20

// FailKind — разобранная причина, по которой подписка не скачалась.
// Интерфейс по ней подбирает подсказку: «сменился адрес», «истёк срок»
// и так далее. Без этого пользователь видит лишь текст ошибки Go.
type FailKind string

const (
	FailNone     FailKind = ""
	FailURL      FailKind = "url"      // ссылка пуста или не похожа на ссылку
	FailDNS      FailKind = "dns"      // домен не разрешается
	FailNetwork  FailKind = "network"  // до сервера не достучались
	FailAuth     FailKind = "auth"     // 401/403 — ключ отклонён
	FailNotFound FailKind = "notfound" // 404/410 — ссылки больше нет
	FailServer   FailKind = "server"   // 5xx и прочие коды
	FailFormat   FailKind = "format"   // ответ не похож на подписку
)

// Hint — что пользователю делать с такой ошибкой. Пустая строка означает,
// что подсказки нет и достаточно текста ошибки.
func (k FailKind) Hint() string {
	switch k {
	case FailURL:
		return "Проверьте ссылку: она должна начинаться с http:// или https://"
	case FailDNS:
		return "Адрес сервера подписки не разрешается. Скорее всего, провайдер " +
			"сменил домен — возьмите свежую ссылку в личном кабинете."
	case FailNetwork:
		return "Сервер подписки не отвечает. Это бывает временно; если не пройдёт " +
			"за час-другой, проверьте ссылку в личном кабинете."
	case FailAuth:
		return "Сервер подписки отклонил ключ. Возможно, истёк срок или ссылка " +
			"отозвана — возьмите новую в личном кабинете."
	case FailNotFound:
		return "По этой ссылке ничего нет. Скорее всего, она устарела — " +
			"возьмите свежую в личном кабинете."
	case FailServer:
		return "Сбой на стороне провайдера. Обычно проходит само; если нет — " +
			"напишите в его поддержку."
	case FailFormat:
		return "Ответ не похож на подписку. Проверьте, что ссылка ведёт именно " +
			"на подписку, а не на страницу личного кабинета."
	}
	return ""
}

// FetchError — сбой загрузки подписки вместе с разобранной причиной.
// Текст уже очищен от полной ссылки: в ней токен доступа.
type FetchError struct {
	Kind FailKind
	Msg  string
	Err  error
}

func (e *FetchError) Error() string { return e.Msg }
func (e *FetchError) Unwrap() error { return e.Err }

// KindOf достаёт вид сбоя из ошибки. Для чужих ошибок возвращает FailNone.
func KindOf(err error) FailKind {
	var fe *FetchError
	if errors.As(err, &fe) {
		return fe.Kind
	}
	return FailNone
}

// Fetch скачивает подписку по ссылке и возвращает её тело.
func Fetch(ctx context.Context, rawURL string) (string, error) {
	if err := ValidateURL(rawURL); err != nil {
		return "", &FetchError{Kind: FailURL, Msg: err.Error(), Err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", &FetchError{Kind: FailURL, Msg: cleanError(err, rawURL), Err: err}
	}
	// Часть провайдеров отдаёт разный формат в зависимости от клиента;
	// нейтральный агент даёт обычный список ссылок.
	req.Header.Set("User-Agent", "kvas-web")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		kind := FailNetwork
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			kind = FailDNS
		}
		return "", &FetchError{
			Kind: kind,
			Msg:  fmt.Sprintf("подписка недоступна: %s", cleanError(err, rawURL)),
			Err:  err,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", &FetchError{
			Kind: kindByStatus(resp.StatusCode),
			Msg:  fmt.Sprintf("сервер подписки ответил кодом %d", resp.StatusCode),
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return "", &FetchError{
			Kind: FailNetwork,
			Msg:  fmt.Sprintf("не удалось прочитать подписку: %s", cleanError(err, rawURL)),
			Err:  err,
		}
	}
	return string(body), nil
}

// kindByStatus переводит код ответа в вид сбоя.
func kindByStatus(code int) FailKind {
	switch {
	case code == http.StatusUnauthorized, code == http.StatusForbidden,
		code == http.StatusPaymentRequired:
		return FailAuth
	case code == http.StatusNotFound, code == http.StatusGone:
		return FailNotFound
	}
	return FailServer
}

// ValidateURL проверяет ссылку на подписку до того, как она будет
// сохранена или запрошена.
func ValidateURL(rawURL string) error {
	u := strings.TrimSpace(rawURL)
	switch {
	case u == "":
		return fmt.Errorf("ссылка на подписку не указана")
	case !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://"):
		return fmt.Errorf("ссылка должна начинаться с http:// или https://")
	case len(u) > 2048:
		return fmt.Errorf("ссылка слишком длинная")
	}
	return nil
}

// FetchAndParse — обычная последовательность: скачать и разобрать.
func FetchAndParse(ctx context.Context, rawURL string) ([]Server, error) {
	body, err := Fetch(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	servers, err := Parse(body)
	if err != nil {
		// Скачалось, но внутри не подписка: отдельный вид сбоя, иначе
		// пользователь будет искать проблему в сети.
		return nil, &FetchError{Kind: FailFormat, Msg: err.Error(), Err: err}
	}
	return servers, nil
}

// MaskURL прячет секретную часть ссылки: в интерфейсе и журнале достаточно
// видеть, что подписка задана, а токен доступа показывать незачем.
func MaskURL(raw string) string {
	if raw == "" {
		return ""
	}
	idx := strings.LastIndex(raw, "/")
	if idx < 0 || idx == len(raw)-1 {
		return raw
	}
	head, tail := raw[:idx+1], raw[idx+1:]
	if len(tail) <= 8 {
		return head + strings.Repeat("•", len(tail))
	}
	return head + tail[:4] + strings.Repeat("•", 6) + tail[len(tail)-4:]
}

// cleanError убирает из текста ошибки полную ссылку: клиент HTTP
// подставляет её в сообщение, а она содержит токен подписки.
func cleanError(err error, rawURL string) string {
	msg := err.Error()
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		msg = urlErr.Err.Error()
	}
	return strings.ReplaceAll(msg, rawURL, MaskURL(rawURL))
}
