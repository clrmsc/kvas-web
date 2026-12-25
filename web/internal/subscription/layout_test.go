package subscription

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLegacyLayoutFor(t *testing.T) {
	cases := map[string]bool{
		"26.12.22":  false, // вложенную запись уже не читает
		"26.11.9":   false,
		"25.10.15":  false, // первая сборка с плоской записью
		"v25.10.15": false,
		"25.10.14":  true,
		"25.9.11":   true,
		"1.8.24":    true,
		"26.2.6-rc": false,
		"":          false, // версия неизвестна — считаем сборку свежей
		"мусор":     false,
	}
	for version, want := range cases {
		if got := LegacyLayoutFor(version); got != want {
			t.Errorf("LegacyLayoutFor(%q) = %v, ожидалось %v", version, got, want)
		}
	}
}

// cliConfig повторяет то, что пишет `kvas vless` из CLI Кваса: порядок
// разделов свой, порт входа строкой, рядом может стоять прямой выход.
const cliConfig = `
{
    "log": {"access": "/tmp/log/xray-access.log", "error": "/tmp/log/xray-errors.log", "loglevel": "error"},
    "routing": {"rules": [], "domainStrategy": "AsIs"},
    "inbounds": [
        {"listen": "127.0.0.1", "port": "1097", "protocol": "socks", "settings": {"udp": true}}
    ],
    "outbounds": [
        {
            "tag": "vless",
            "protocol": "vless",
            "settings": {
                "vnext": [
                    {
                        "address": "example.net",
                        "port": 443,
                        "users": [
                            {"id": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision", "encryption": "none"}
                        ]
                    }
                ]
            },
            "streamSettings": {
                "network": "ws",
                "security": "tls",
                "tlsSettings": {"serverName": "example.net"},
                "wsSettings": {"path": "/de/1?ed=2048&x=1", "headers": {"Host": "example.net", "User-Agent": "kvas"}}
            }
        },
        {"tag": "direct", "protocol": "freedom"}
    ]
}`

func TestModernizeConfigFlattensCLIConfig(t *testing.T) {
	out, changed, err := ModernizeConfig([]byte(cliConfig))
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("старая запись не распознана")
	}
	text := string(out)
	if strings.Contains(text, "vnext") || strings.Contains(text, "users") {
		t.Fatalf("вложенная запись осталась:\n%s", text)
	}
	// Числа и строки переносятся как были: порт входа остаётся строкой,
	// порт сервера — числом, «&» в пути не превращается в \u0026.
	for _, want := range []string{`"port": "1097"`, `"port": 443`, `"path": "/de/1?ed=2048&x=1"`} {
		if !strings.Contains(text, want) {
			t.Errorf("в результате нет %s:\n%s", want, text)
		}
	}

	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	settings, _ := cfg.Outbounds[0]["settings"].(map[string]any)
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

	stream, _ := cfg.Outbounds[0]["streamSettings"].(map[string]any)
	ws, _ := stream["wsSettings"].(map[string]any)
	if ws["host"] != "example.net" {
		t.Errorf("Host не перенесён в поле host: %v", ws)
	}
	headers, _ := ws["headers"].(map[string]any)
	if _, ok := headers["Host"]; ok || headers["User-Agent"] != "kvas" {
		t.Errorf("заголовки websocket: Host должен уйти, остальное остаться: %v", headers)
	}

	if len(cfg.Outbounds) != 2 || cfg.Outbounds[1]["protocol"] != "freedom" || len(cfg.Outbounds[1]) != 2 {
		t.Errorf("прямой выход не должен меняться: %v", cfg.Outbounds[1:])
	}
}

func TestModernizeConfigLeavesFlatAlone(t *testing.T) {
	flat, err := XrayConfig(realityServer(), DefaultXrayOptions())
	if err != nil {
		t.Fatal(err)
	}
	out, changed, err := ModernizeConfig(flat)
	if err != nil {
		t.Fatal(err)
	}
	if changed || string(out) != string(flat) {
		t.Errorf("новую запись трогать незачем:\n%s", out)
	}
}

// Если плоская запись уже есть рядом со старой, прежние сборки брали её.
// Её же и оставляем, а лишнюю vnext убираем.
func TestModernizeConfigPrefersExistingFlat(t *testing.T) {
	both := `{"outbounds": [{"protocol": "vless", "settings": {
		"address": "flat.example", "port": 443, "id": "11111111-2222-3333-4444-555555555555", "encryption": "none",
		"vnext": [{"address": "nested.example", "port": 8443, "users": [{"id": "x"}]}]}}]}`
	out, changed, err := ModernizeConfig([]byte(both))
	if err != nil {
		t.Fatal(err)
	}
	if !changed || strings.Contains(string(out), "vnext") || strings.Contains(string(out), "nested.example") {
		t.Errorf("ожидалась только плоская запись:\n%s", out)
	}
	if !strings.Contains(string(out), `"address": "flat.example"`) {
		t.Errorf("плоская запись потеряна:\n%s", out)
	}
}

// Несколько пользователей плоская запись не вмещает: такую конфигурацию
// собирал человек, и молча выбросить часть её нельзя.
func TestModernizeConfigRefusesSeveralUsers(t *testing.T) {
	two := `{"outbounds": [{"tag": "мой-выход", "protocol": "vless", "settings": {"vnext": [
		{"address": "a.example", "port": 443, "users": [{"id": "1"}, {"id": "2"}]}]}}]}`
	_, _, err := ModernizeConfig([]byte(two))
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), `"мой-выход"`) || !strings.Contains(err.Error(), "пользователей 2") {
		t.Errorf("ошибка должна называть выход и причину: %v", err)
	}
}

func TestModernizeConfigLeavesOtherProtocols(t *testing.T) {
	// Вложенную запись trojan Квас не пишет. Её перевод не наша забота:
	// пусть xray сам скажет, что ему не нравится.
	trojan := `{"outbounds": [{"protocol": "trojan", "settings": {"servers": [{"address": "t.example", "port": 443, "password": "p"}]}}]}`
	out, changed, err := ModernizeConfig([]byte(trojan))
	if err != nil || changed || string(out) != trojan {
		t.Errorf("trojan трогать не должны: changed=%v err=%v\n%s", changed, err, out)
	}
}

func TestModernizeConfigRejectsBrokenJSON(t *testing.T) {
	if _, _, err := ModernizeConfig([]byte(`{"outbounds": [`)); err == nil {
		t.Error("испорченный JSON должен давать ошибку")
	}
}
