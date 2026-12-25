package subscription

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// FlatLayoutSince — первая сборка xray, которая понимает плоскую запись
// исходящего соединения: address, port и id прямо в settings.
const FlatLayoutSince = "25.10.15"

// LegacyLayoutFor сообщает, что xray указанной версии понимает только
// старую вложенную запись settings.vnext. Пустая или неразборчивая версия
// считается свежей: и Entware, и обновление из веб-интерфейса ставят сборки
// новее 25.10.15, а начиная с 26.12.22 вложенную запись xray не читает.
func LegacyLayoutFor(version string) bool {
	v, ok := parseVersion(version)
	if !ok {
		return false
	}
	floor, _ := parseVersion(FlatLayoutSince)
	for i := range v {
		if v[i] != floor[i] {
			return v[i] < floor[i]
		}
	}
	return false
}

// parseVersion разбирает «26.11.9», «v25.10.15» и «1.8.24». Хвосты вроде
// «-rc1» отбрасываются, недостающие части считаются нулями.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.SplitN(s, ".", 3)
	if len(parts) < 2 {
		return v, false
	}
	for i, p := range parts {
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		if end == 0 {
			return v, false
		}
		n, err := strconv.Atoi(p[:end])
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// ModernizeConfig переводит готовую конфигурацию xray на плоскую запись.
// У исходящих VLESS и VMess адрес, порт и поля пользователя переносятся из
// settings.vnext[0] прямо в settings. Заголовок Host у websocket переезжает
// в отдельное поле host. Остальное не трогается. changed=false означает,
// что переводить было нечего.
//
// Нужна при обновлении xray: начиная с 26.12.22 он не читает вложенную
// запись и не запускается. А рабочую конфигурацию мог записать и CLI Кваса,
// и прежняя версия веб-интерфейса.
func ModernizeConfig(data []byte) (out []byte, changed bool, err error) {
	var cfg map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // числа переносим как есть, без перевода в float
	if err := dec.Decode(&cfg); err != nil {
		return nil, false, fmt.Errorf("конфигурация xray не разобрана: %w", err)
	}

	outbounds, _ := cfg["outbounds"].([]any)
	for i, raw := range outbounds {
		ob, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		flattened, err := flattenVnext(ob, outboundName(ob, i))
		if err != nil {
			return nil, false, err
		}
		moved := moveWSHost(ob)
		changed = changed || flattened || moved
	}
	if !changed {
		return data, false, nil
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // «&» в пути websocket оставляем читаемым
	enc.SetIndent("", "    ")
	if err := enc.Encode(cfg); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), true, nil
}

// flattenVnext переносит settings.vnext[0] и его единственного пользователя
// прямо в settings. Несколько серверов или пользователей в одном исходящем
// соединении плоская запись не умеет. Такую конфигурацию составлял не Квас,
// и угадывать за человека нельзя.
func flattenVnext(ob map[string]any, name string) (bool, error) {
	proto, _ := ob["protocol"].(string)
	switch strings.ToLower(proto) {
	case "vless", "vmess":
	default:
		return false, nil
	}
	settings, _ := ob["settings"].(map[string]any)
	raw, ok := settings["vnext"]
	if !ok {
		return false, nil
	}
	if _, flat := settings["address"]; flat {
		// Плоская запись уже есть. Прежние сборки брали её, а vnext
		// пропускали, так что лишнее просто убираем.
		delete(settings, "vnext")
		return true, nil
	}

	cantFlatten := func(why string) error {
		return fmt.Errorf("в исходящем соединении %s %s: перевести его на новую запись автоматически нельзя", name, why)
	}
	vnext, _ := raw.([]any)
	if len(vnext) != 1 {
		return false, cantFlatten(fmt.Sprintf("серверов %d, а не один", len(vnext)))
	}
	server, _ := vnext[0].(map[string]any)
	if server == nil {
		return false, cantFlatten("сервер описан не объектом")
	}
	users, _ := server["users"].([]any)
	if len(users) != 1 {
		return false, cantFlatten(fmt.Sprintf("пользователей %d, а не один", len(users)))
	}
	user, _ := users[0].(map[string]any)
	if user == nil {
		return false, cantFlatten("пользователь описан не объектом")
	}

	delete(settings, "vnext")
	for _, k := range []string{"address", "port"} {
		if v, ok := server[k]; ok {
			settings[k] = v
		}
	}
	for k, v := range user {
		settings[k] = v
	}
	return true, nil
}

// moveWSHost переносит заголовок Host у websocket в поле host. Так делает и
// сам xray при чтении, но заголовок он принимает уже с предупреждением, что
// эта запись устарела.
func moveWSHost(ob map[string]any) bool {
	stream, _ := ob["streamSettings"].(map[string]any)
	ws, _ := stream["wsSettings"].(map[string]any)
	headers, _ := ws["headers"].(map[string]any)
	moved := false
	for k, v := range headers {
		if !strings.EqualFold(k, "host") {
			continue
		}
		if cur, _ := ws["host"].(string); cur == "" {
			ws["host"] = v
		}
		delete(headers, k)
		moved = true
	}
	if moved && len(headers) == 0 {
		delete(ws, "headers")
	}
	return moved
}

func outboundName(ob map[string]any, i int) string {
	if tag, _ := ob["tag"].(string); tag != "" {
		return strconv.Quote(tag)
	}
	return fmt.Sprintf("№%d", i+1)
}
