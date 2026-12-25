package autovpn

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clrmsc/kvas-web/web/internal/config"
	"github.com/clrmsc/kvas-web/web/internal/subscription"
)

// xray2612 ведёт себя как xray 26.12.22: печатает заставку, а конфигурацию
// со старой вложенной записью отвергает той же цепочкой ошибок.
const xray2612 = `#!/bin/sh
banner() {
	echo "Xray 26.12.22 (Xray, Penetrates Everything.) 0a1b2c3 (go1.27.3 linux/arm64)"
	echo "A unified platform for anti-censorship."
}
if [ "$1" = "version" ]; then banner; exit 0; fi
cfg=""
while [ $# -gt 0 ]; do
	[ "$1" = "-c" ] && cfg="$2"
	shift
done
banner
if grep -q '"vnext"' "$cfg"; then
	echo "Failed to start: main: failed to load config files: [$cfg] > infra/conf: failed to build outbound config with tag vless > infra/conf: failed to build outbound handler for protocol vless > common/errors: The feature VLESS outbound \"settings.vnext\" has been removed and migrated to flat \"settings\". Please update your config(s) according to release note and documentation."
	exit 23
fi
echo "Configuration OK."
`

// xrayOld — сборка до 25.10.15: понимает только вложенную запись.
const xrayOld = `#!/bin/sh
if [ "$1" = "version" ]; then echo "Xray 25.9.11 (Xray, Penetrates Everything.) 0a1b2c3 (go1.25 linux/arm64)"; exit 0; fi
echo "Configuration OK."
`

func layoutManager(t *testing.T, xrayScript string) *Manager {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "xray")
	writeScript(t, bin, xrayScript)

	cfg := config.Default()
	cfg.StateDir = dir
	cfg.XrayBin = bin
	cfg.XrayConf = filepath.Join(dir, "kvas.json")
	return &Manager{
		cfg:   cfg,
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: DefaultState(),
	}
}

func sampleXrayConfig(t *testing.T, legacy bool) []byte {
	t.Helper()
	srv := subscription.Server{
		Name: "Германия", Address: "ap.example.net", Port: 443,
		ID:       "11111111-2222-3333-4444-555555555555",
		Security: "tls", Network: "ws", SNI: "ap.example.net",
		Fingerprint: "firefox", Path: "/de/1", HostHeader: "ap.example.net",
	}
	opt := subscription.DefaultXrayOptions()
	opt.LegacyLayout = legacy
	data, err := subscription.XrayConfig(srv, opt)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeConf(t *testing.T, m *Manager, data []byte) {
	t.Helper()
	if err := os.WriteFile(m.cfg.XrayConf, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Ровно тот случай, на котором сорвалось обновление до 26.12.22: рабочая
// конфигурация записана по-старому, и новый xray с ней не запускается.
func TestPrepareConfigMigratesForNewXray(t *testing.T) {
	m := layoutManager(t, xray2612)
	old := sampleXrayConfig(t, true)
	writeConf(t, m, old)

	got, err := m.PrepareConfig(context.Background(), m.cfg.XrayBin)
	if err != nil {
		t.Fatalf("конфигурация должна была перевестись: %v", err)
	}
	if got == nil || strings.Contains(string(got), "vnext") {
		t.Fatalf("ожидалась конфигурация в новой записи:\n%s", got)
	}
	if !strings.Contains(string(got), `"address": "ap.example.net"`) {
		t.Errorf("адрес сервера потерян:\n%s", got)
	}
	// Сама проверка ничего не пишет: это дело обновления, после замены клиента.
	if disk, _ := os.ReadFile(m.cfg.XrayConf); string(disk) != string(old) {
		t.Error("PrepareConfig не должна менять рабочую конфигурацию")
	}
}

func TestPrepareConfigKeepsAcceptedConfig(t *testing.T) {
	m := layoutManager(t, xray2612)
	writeConf(t, m, sampleXrayConfig(t, false))

	got, err := m.PrepareConfig(context.Background(), m.cfg.XrayBin)
	if err != nil || got != nil {
		t.Errorf("подходящую конфигурацию трогать незачем: got=%q err=%v", got, err)
	}
}

func TestPrepareConfigWithoutTunnel(t *testing.T) {
	m := layoutManager(t, xray2612)
	got, err := m.PrepareConfig(context.Background(), m.cfg.XrayBin)
	if err != nil || got != nil {
		t.Errorf("без конфигурации проверять нечего: got=%q err=%v", got, err)
	}
}

// Если xray не принимает и переведённую конфигурацию, обновление должно
// остановиться с его собственным объяснением, а не гадать дальше.
func TestPrepareConfigReportsXrayReason(t *testing.T) {
	m := layoutManager(t, `#!/bin/sh
echo "Xray 99.1.1 (Xray, Penetrates Everything.)"
echo "Failed to start: main: failed to load config files > infra/conf: что-то ещё сломалось"
exit 23
`)
	writeConf(t, m, sampleXrayConfig(t, true))

	_, err := m.PrepareConfig(context.Background(), m.cfg.XrayBin)
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), "что-то ещё сломалось") {
		t.Errorf("в ошибке нет объяснения xray: %v", err)
	}
	if strings.Contains(err.Error(), "Penetrates") {
		t.Errorf("заставка xray в объяснении лишняя: %v", err)
	}
}

func TestSwapConfigReturnsPrevious(t *testing.T) {
	m := layoutManager(t, xray2612)
	old := sampleXrayConfig(t, true)
	modern := sampleXrayConfig(t, false)
	writeConf(t, m, old)

	prev, err := m.SwapConfig(modern)
	if err != nil {
		t.Fatal(err)
	}
	if string(prev) != string(old) {
		t.Error("должна вернуться прежняя конфигурация")
	}
	if disk, _ := os.ReadFile(m.cfg.XrayConf); string(disk) != string(modern) {
		t.Error("новая конфигурация не записана")
	}
	if bak, _ := os.ReadFile(m.cfg.XrayConf + ".kvasweb-bak"); string(bak) != string(old) {
		t.Error("копия прежней конфигурации должна остаться на диске")
	}

	if _, err := m.SwapConfig(prev); err != nil {
		t.Fatal(err)
	}
	if disk, _ := os.ReadFile(m.cfg.XrayConf); string(disk) != string(old) {
		t.Error("прежняя конфигурация не вернулась")
	}
}

// Служба пишет вывод xray в /dev/null. Когда порт не открылся, причину
// надо спросить у xray отдельно, иначе в журнале не видно ничего.
func TestXrayComplaintExplainsRefusal(t *testing.T) {
	m := layoutManager(t, xray2612)
	writeConf(t, m, sampleXrayConfig(t, true))
	why := m.xrayComplaint(context.Background())
	if !strings.Contains(why, `"settings.vnext" has been removed`) {
		t.Errorf("объяснение xray потеряно: %q", why)
	}
	if strings.Contains(why, "Failed to start") || strings.Contains(why, " > ") {
		t.Errorf("ожидалось только последнее звено цепочки: %q", why)
	}

	writeConf(t, m, sampleXrayConfig(t, false))
	if why := m.xrayComplaint(context.Background()); why != "" {
		t.Errorf("к подходящей конфигурации претензий быть не должно: %q", why)
	}
}

func TestLegacyLayoutFollowsInstalledXray(t *testing.T) {
	if layoutManager(t, xray2612).legacyLayout() {
		t.Error("для 26.12.22 нужна новая запись")
	}
	if !layoutManager(t, xrayOld).legacyLayout() {
		t.Error("для 25.9.11 нужна старая запись")
	}
}

func TestXrayReason(t *testing.T) {
	long := strings.Repeat("я", 500)
	cases := []struct {
		out  string
		err  error
		want string
	}{
		{"Xray 26.12.22\nA unified platform.\nFailed to start: a > b > корень беды\n\n", nil, "корень беды"},
		{"просто строка без цепочки", nil, "просто строка без цепочки"},
		{"", errors.New("exit status 2"), "exit status 2"},
		{"\x1b[31mкрасная\x1b[0m ошибка", nil, "красная ошибка"},
		{long, nil, strings.Repeat("я", 400) + "…"},
	}
	for _, c := range cases {
		if got := xrayReason(c.out, c.err); got != c.want {
			t.Errorf("xrayReason(%q) = %q, ожидалось %q", c.out, got, c.want)
		}
	}
}
