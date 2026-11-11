package autovpn

import (
	"io"
	"log/slog"
	"testing"

	"github.com/clrmsc/kvas-web/web/internal/subscription"
)

func findServerManager(st State) *Manager {
	m := &Manager{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m.state = st
	return m
}

// Серверы одного провайдера за общим входом: различает их только путь.
func sharedEntryServers() []subscription.Server {
	return []subscription.Server{
		{Name: "🇭🇺 Hungary - Budapest", Address: "ap5.example.net", Port: 443, Path: "/hu/1"},
		{Name: "🇷🇴 Romania - Bucharest", Address: "ap5.example.net", Port: 443, Path: "/ro/2"},
		{Name: "🇩🇪 Germany - Frankfurt", Address: "ap5.example.net", Port: 443, Path: "/de/4"},
	}
}

func TestFindServerByKey(t *testing.T) {
	servers := sharedEntryServers()
	m := findServerManager(State{})

	got := m.findServer(servers, servers[2].Key())
	if got == nil {
		t.Fatal("сервер по точному ключу не найден")
	}
	if got.Name != "🇩🇪 Germany - Frankfurt" {
		t.Errorf("найден %q вместо Франкфурта", got.Name)
	}
}

// После смены правила построения ключа в состоянии лежит ключ старого
// вида. Сторож связи чинит туннель именно по нему, поэтому прежний выбор
// надо опознать по имени — иначе до ближайшей проверки туннель не поднять.
func TestFindServerRecognisesOldKeyByName(t *testing.T) {
	servers := sharedEntryServers()
	m := findServerManager(State{
		ActiveKey:  "ap5.example.net:443", // ключ прежнего вида
		ActiveName: "🇷🇴 Romania - Bucharest",
	})

	got := m.findServer(servers, "ap5.example.net:443")
	if got == nil {
		t.Fatal("прежний выбор не опознан")
	}
	if got.Name != "🇷🇴 Romania - Bucharest" {
		t.Errorf("опознан %q вместо Бухареста", got.Name)
	}
	if got.Key() == "ap5.example.net:443" {
		t.Error("у найденного сервера должен быть ключ нового вида")
	}
}

// Имя в подписке может повторяться. Угадывать в таком случае нельзя:
// пользователь молча оказался бы в другой стране.
func TestFindServerRefusesAmbiguousName(t *testing.T) {
	servers := append(sharedEntryServers(), subscription.Server{
		Name: "🇷🇴 Romania - Bucharest", Address: "ap5.example.net", Port: 443, Path: "/ro/9",
	})
	m := findServerManager(State{
		ActiveKey:  "ap5.example.net:443",
		ActiveName: "🇷🇴 Romania - Bucharest",
	})

	if got := m.findServer(servers, "ap5.example.net:443"); got != nil {
		t.Errorf("при неоднозначном имени выбран %q", got.Name)
	}
}

// Запасной путь работает только для сохранённого выбора. Чужой ключ из
// запроса не должен превращаться в активный сервер.
func TestFindServerIgnoresUnknownKey(t *testing.T) {
	servers := sharedEntryServers()
	m := findServerManager(State{
		ActiveKey:  "ap5.example.net:443",
		ActiveName: "🇷🇴 Romania - Bucharest",
	})

	if got := m.findServer(servers, "другой.example.net:443"); got != nil {
		t.Errorf("по чужому ключу найден %q", got.Name)
	}
}

// Без сохранённого имени опознавать нечего.
func TestFindServerWithoutActiveName(t *testing.T) {
	servers := sharedEntryServers()
	m := findServerManager(State{ActiveKey: "ap5.example.net:443"})

	if got := m.findServer(servers, "ap5.example.net:443"); got != nil {
		t.Errorf("найден %q, хотя имя прежнего выбора неизвестно", got.Name)
	}
}
