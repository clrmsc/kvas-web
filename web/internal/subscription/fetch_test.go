package subscription

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Коды ответа должны превращаться в разные виды сбоя: от этого зависит,
// какую подсказку увидит пользователь — «истёк срок» или «сбой провайдера».
func TestFetchKindByStatus(t *testing.T) {
	cases := []struct {
		code int
		want FailKind
	}{
		{http.StatusUnauthorized, FailAuth},
		{http.StatusForbidden, FailAuth},
		{http.StatusPaymentRequired, FailAuth},
		{http.StatusNotFound, FailNotFound},
		{http.StatusGone, FailNotFound},
		{http.StatusInternalServerError, FailServer},
		{http.StatusBadGateway, FailServer},
		{http.StatusTeapot, FailServer},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.code)
		}))
		_, err := Fetch(context.Background(), srv.URL+"/subscription/vless/token")
		srv.Close()

		if err == nil {
			t.Fatalf("код %d: ошибки нет", c.code)
		}
		if got := KindOf(err); got != c.want {
			t.Errorf("код %d: вид сбоя %q, ожидался %q", c.code, got, c.want)
		}
	}
}

// Пустая и кривая ссылка — это не сетевой сбой, а ошибка ввода.
func TestFetchKindURL(t *testing.T) {
	for _, raw := range []string{"", "   ", "ftp://пример.рф/подписка", "просто текст"} {
		_, err := Fetch(context.Background(), raw)
		if err == nil {
			t.Fatalf("ссылка %q: ошибки нет", raw)
		}
		if got := KindOf(err); got != FailURL {
			t.Errorf("ссылка %q: вид сбоя %q, ожидался %q", raw, got, FailURL)
		}
	}
}

// Домен из зоны .invalid не существует по стандарту — такой сбой должен
// опознаваться как «адрес не разрешается», иначе пользователю посоветуют
// подождать вместо того, чтобы взять новую ссылку.
func TestFetchKindDNS(t *testing.T) {
	_, err := Fetch(context.Background(), "https://нет-такого-домена.invalid/subscription/token")
	if err == nil {
		t.Fatal("ошибки нет")
	}
	switch got := KindOf(err); got {
	case FailDNS:
		// то, что нужно
	case FailNetwork:
		t.Skipf("резолвер подменяет несуществующие домены, вид сбоя %q", got)
	default:
		t.Errorf("вид сбоя %q, ожидался %q", got, FailDNS)
	}
}

// Скачалось, но внутри не подписка: сбой должен быть «формат», а не «сеть».
func TestFetchAndParseKindFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><body>Войдите в личный кабинет</body></html>"))
	}))
	defer srv.Close()

	_, err := FetchAndParse(context.Background(), srv.URL+"/subscription/vless/token")
	if err == nil {
		t.Fatal("ошибки нет")
	}
	if got := KindOf(err); got != FailFormat {
		t.Errorf("вид сбоя %q, ожидался %q", got, FailFormat)
	}
}

// У каждого вида сбоя должна быть подсказка: ради неё всё и затевалось.
func TestFailKindHints(t *testing.T) {
	kinds := []FailKind{FailURL, FailDNS, FailNetwork, FailAuth, FailNotFound, FailServer, FailFormat}
	for _, k := range kinds {
		if strings.TrimSpace(k.Hint()) == "" {
			t.Errorf("вид %q: подсказка пуста", k)
		}
	}
	if FailNone.Hint() != "" {
		t.Error("у отсутствующего сбоя не должно быть подсказки")
	}
}

// Успешная загрузка не должна считаться сбоем.
func TestFetchOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("vless://11111111-2222-3333-4444-555555555555@127.0.0.1:443" +
			"?type=tcp&security=reality&pbk=KEY&sni=example.net&sid=aa&fp=chrome#сервер\n"))
	}))
	defer srv.Close()

	servers, err := FetchAndParse(context.Background(), srv.URL+"/subscription/vless/token")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(servers) != 1 {
		t.Fatalf("получено %d серверов, ожидался 1", len(servers))
	}
	if KindOf(nil) != FailNone {
		t.Error("у пустой ошибки не должно быть вида")
	}
}
