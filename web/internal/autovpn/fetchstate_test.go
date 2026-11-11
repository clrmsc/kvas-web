package autovpn

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/clrmsc/kvas-web/web/internal/subscription"
)

// Удачная загрузка подписки должна отмечаться в состоянии: интерфейс
// показывает по этим полям, что со ссылкой всё в порядке.
func TestServersRecordsSuccess(t *testing.T) {
	m, _ := newTestManager(t)

	if _, err := m.Servers(context.Background()); err != nil {
		t.Fatalf("подписка не скачалась: %v", err)
	}

	st := m.State()
	if !st.FetchOK {
		t.Error("FetchOK должен быть выставлен")
	}
	if st.FetchAt.IsZero() {
		t.Error("время попытки не записано")
	}
	if st.FetchOKAt.IsZero() {
		t.Error("время удачной загрузки не записано")
	}
	if st.FetchError != "" || st.FetchKind != "" {
		t.Errorf("при успехе ошибка должна быть пустой: %q / %q", st.FetchError, st.FetchKind)
	}
	if st.FetchFails != 0 {
		t.Errorf("счётчик неудач = %d, ожидался 0", st.FetchFails)
	}
}

// Главный случай, ради которого всё затевалось: ссылка перестала
// отвечать. Сбой должен попасть в состояние, а не только в журнал.
func TestServersRecordsFailure(t *testing.T) {
	m, _ := newTestManager(t)

	// Порт заведомо закрыт — получаем сетевой сбой.
	bad := "http://127.0.0.1:1/subscription/vless/токен"
	if _, err := m.UpdateSettings(Settings{URL: &bad}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Servers(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка загрузки")
	}

	st := m.State()
	if st.FetchOK {
		t.Error("FetchOK не должен быть выставлен")
	}
	if st.FetchError == "" {
		t.Error("текст ошибки не записан")
	}
	if st.FetchKind != string(subscription.FailNetwork) {
		t.Errorf("вид сбоя %q, ожидался %q", st.FetchKind, subscription.FailNetwork)
	}
	if st.FetchFails != 1 {
		t.Errorf("счётчик неудач = %d, ожидался 1", st.FetchFails)
	}

	// Вторая неудача подряд наращивает счётчик: по нему видно, что сбой
	// не разовый.
	if _, err := m.Servers(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка загрузки")
	}
	if got := m.State().FetchFails; got != 2 {
		t.Errorf("счётчик неудач = %d, ожидался 2", got)
	}
}

// После того как ссылка снова заработала, полоса в интерфейсе должна
// исчезнуть — то есть сведения о сбое обязаны обнулиться.
func TestFetchSuccessClearsFailure(t *testing.T) {
	m, good := newTestManager(t)

	bad := "http://127.0.0.1:1/subscription/vless/токен"
	if _, err := m.UpdateSettings(Settings{URL: &bad}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Servers(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка загрузки")
	}

	// Возвращаем рабочую ссылку и качаем снова.
	if _, err := m.UpdateSettings(Settings{URL: &good}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Servers(context.Background()); err != nil {
		t.Fatalf("подписка не скачалась: %v", err)
	}

	st := m.State()
	if !st.FetchOK || st.FetchError != "" || st.FetchKind != "" || st.FetchFails != 0 {
		t.Errorf("сведения о сбое не очищены: ok=%v err=%q вид=%q неудач=%d",
			st.FetchOK, st.FetchError, st.FetchKind, st.FetchFails)
	}
}

// Смена ссылки обнуляет сведения о загрузке: они относились к прежней.
func TestChangingURLResetsFetchState(t *testing.T) {
	m, _ := newTestManager(t)

	bad := "http://127.0.0.1:1/subscription/vless/токен"
	if _, err := m.UpdateSettings(Settings{URL: &bad}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Servers(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка загрузки")
	}

	other := "http://127.0.0.1:1/subscription/vless/другой-токен"
	st, err := m.UpdateSettings(Settings{URL: &other})
	if err != nil {
		t.Fatal(err)
	}
	if st.FetchError != "" || st.FetchKind != "" || st.FetchFails != 0 || !st.FetchAt.IsZero() {
		t.Errorf("сведения о прежней ссылке остались: err=%q вид=%q неудач=%d",
			st.FetchError, st.FetchKind, st.FetchFails)
	}
}

// Сбой должен переживать перезапуск: роутер перезагружается, а причина,
// по которой подписка не качается, никуда не девается.
func TestFetchFailureSurvivesRestart(t *testing.T) {
	m, _ := newTestManager(t)

	bad := "http://127.0.0.1:1/subscription/vless/токен"
	if _, err := m.UpdateSettings(Settings{URL: &bad}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Servers(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка загрузки")
	}

	again, err := New(m.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	st := again.State()
	if st.FetchOK {
		t.Error("после перезапуска подписка считается скачанной")
	}
	if st.FetchError == "" {
		t.Error("текст ошибки не сохранён на диск")
	}
	if st.FetchKind != string(subscription.FailNetwork) {
		t.Errorf("вид сбоя %q не сохранён", st.FetchKind)
	}
}
