package subscription

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Конфигурация обязана закреплять IPv4: адрес сервера подписки часто
// резолвится и в IPv6, которого на домашнем роутере нет, а свежие сборки
// xray в этом случае выбирают IPv6 и молча ждут таймаута.
func TestXrayConfigPinsIPv4(t *testing.T) {
	srv := Server{
		Name: "проверка", Address: "example.net", Port: 443,
		ID:       "11111111-2222-3333-4444-555555555555",
		Security: "reality", Network: "tcp",
		PublicKey: "KEY", SNI: "example.com", ShortID: "aa", Fingerprint: "chrome",
	}
	data, err := XrayConfig(srv, DefaultXrayOptions())
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Outbounds []struct {
			StreamSettings struct {
				Sockopt struct {
					DomainStrategy string `json:"domainStrategy"`
				} `json:"sockopt"`
			} `json:"streamSettings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Outbounds) == 0 {
		t.Fatal("в конфигурации нет исходящего соединения")
	}
	if got := cfg.Outbounds[0].StreamSettings.Sockopt.DomainStrategy; got != "UseIPv4" {
		t.Errorf("стратегия выбора адреса: %q, ожидалось UseIPv4", got)
	}
}

// outbound разбирает первое исходящее соединение конфигурации в общем виде.
func outbound(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("конфигурация не является корректным JSON: %v", err)
	}
	if len(cfg.Outbounds) == 0 {
		t.Fatal("в конфигурации нет исходящего соединения")
	}
	return cfg.Outbounds[0]
}

func realityServer() Server {
	return Server{
		Name: "проверка", Address: "example.net", Port: 443,
		ID:       "11111111-2222-3333-4444-555555555555",
		Security: "reality", Network: "tcp",
		PublicKey: "KEY", SNI: "example.com", ShortID: "aa", Fingerprint: "chrome",
	}
}

func wsServer() Server {
	return Server{
		Name: "ws", Address: "ap.example.net", Port: 443,
		ID:       "11111111-2222-3333-4444-555555555555",
		Security: "tls", Network: "ws", SNI: "ap.example.net",
		Fingerprint: "firefox", Path: "/de/1", HostHeader: "ap.example.net",
	}
}

// Xray 26.12.22 не запускается со вложенной записью settings.vnext, поэтому
// по умолчанию сервер и пользователь пишутся прямо в settings.
func TestXrayConfigFlatByDefault(t *testing.T) {
	data, err := XrayConfig(realityServer(), DefaultXrayOptions())
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := outbound(t, data)["settings"].(map[string]any)
	if _, ok := settings["vnext"]; ok {
		t.Fatalf("вложенной записи быть не должно: %v", settings)
	}
	want := map[string]any{
		"address":    "example.net",
		"port":       float64(443),
		"id":         "11111111-2222-3333-4444-555555555555",
		"flow":       "xtls-rprx-vision",
		"encryption": "none",
	}
	for k, v := range want {
		if settings[k] != v {
			t.Errorf("settings.%s = %v, ожидалось %v", k, settings[k], v)
		}
	}
	if len(settings) != len(want) {
		t.Errorf("лишние поля в settings: %v", settings)
	}
}

// Сборкам старше 25.10.15 нужна прежняя вложенная запись.
func TestXrayConfigLegacyLayout(t *testing.T) {
	opt := DefaultXrayOptions()
	opt.LegacyLayout = true
	data, err := XrayConfig(realityServer(), opt)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Outbounds []struct {
			Settings struct {
				Address string `json:"address"`
				Vnext   []struct {
					Address string `json:"address"`
					Port    int    `json:"port"`
					Users   []struct {
						ID         string `json:"id"`
						Flow       string `json:"flow"`
						Encryption string `json:"encryption"`
					} `json:"users"`
				} `json:"vnext"`
			} `json:"settings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	s := cfg.Outbounds[0].Settings
	if s.Address != "" {
		t.Error("в старой записи адрес лежит только внутри vnext")
	}
	if len(s.Vnext) != 1 || len(s.Vnext[0].Users) != 1 {
		t.Fatalf("ожидался один сервер с одним пользователем: %+v", s)
	}
	if s.Vnext[0].Address != "example.net" || s.Vnext[0].Port != 443 {
		t.Errorf("сервер записан неверно: %+v", s.Vnext[0])
	}
	u := s.Vnext[0].Users[0]
	if u.Flow != "xtls-rprx-vision" || u.Encryption != "none" || u.ID == "" {
		t.Errorf("пользователь записан неверно: %+v", u)
	}
}

func TestXrayConfigWSHostByLayout(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		opt := DefaultXrayOptions()
		opt.LegacyLayout = legacy
		data, err := XrayConfig(wsServer(), opt)
		if err != nil {
			t.Fatal(err)
		}
		stream, _ := outbound(t, data)["streamSettings"].(map[string]any)
		ws, _ := stream["wsSettings"].(map[string]any)
		headers, _ := ws["headers"].(map[string]any)
		if legacy {
			if headers["Host"] != "ap.example.net" || ws["host"] != nil {
				t.Errorf("старая запись: Host ожидался в заголовках: %v", ws)
			}
		} else {
			if ws["host"] != "ap.example.net" || headers != nil {
				t.Errorf("новая запись: Host ожидался в поле host: %v", ws)
			}
		}
		if ws["path"] != "/de/1" {
			t.Errorf("путь websocket потерян: %v", ws)
		}
	}
}

// Перевод готовой старой конфигурации обязан давать то же самое, что
// сборщик пишет для свежего xray: иначе после обновления клиента туннель
// работал бы не так, как после следующего переключения сервера.
func TestModernizeMatchesFlatLayout(t *testing.T) {
	xhttp := realityServer()
	xhttp.Network, xhttp.Security, xhttp.Path = "xhttp", "tls", "/dl"
	for _, srv := range []Server{realityServer(), wsServer(), xhttp} {
		legacyOpt := DefaultXrayOptions()
		legacyOpt.LegacyLayout = true
		legacy, err := XrayConfig(srv, legacyOpt)
		if err != nil {
			t.Fatal(err)
		}
		modern, err := XrayConfig(srv, DefaultXrayOptions())
		if err != nil {
			t.Fatal(err)
		}
		got, changed, err := ModernizeConfig(legacy)
		if err != nil {
			t.Fatalf("%s: %v", srv.Name, err)
		}
		if !changed {
			t.Fatalf("%s: старая запись не распознана", srv.Name)
		}
		var a, b any
		if err := json.Unmarshal(got, &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(modern, &b); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: перевод разошёлся со сборщиком\nперевод: %s\nсборщик: %s", srv.Name, got, modern)
		}
	}
}
