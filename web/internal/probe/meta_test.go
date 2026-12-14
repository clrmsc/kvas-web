package probe

import "testing"

func TestMetaRateAndKnown(t *testing.T) {
	var unmeasured Result
	if unmeasured.MetaKnown() {
		t.Error("непроверенный сервер не должен считаться измеренным")
	}
	if got := unmeasured.MetaRate(); got != 0 {
		t.Errorf("доля у непроверенного сервера = %v, ожидалось 0", got)
	}

	r := Result{MetaOK: 7, MetaTries: 10}
	if !r.MetaKnown() {
		t.Error("измеренный сервер должен считаться измеренным")
	}
	if got := r.MetaRate(); got != 0.7 {
		t.Errorf("доля = %v, ожидалось 0.7", got)
	}
}

func TestMetaBetterIgnoresNoiseAndUnmeasured(t *testing.T) {
	good := Result{MetaOK: 10, MetaTries: 10}
	bad := Result{MetaOK: 5, MetaTries: 10}
	if !MetaBetter(good, bad) {
		t.Error("10 из 10 против 5 из 10 — заметная разница")
	}
	if MetaBetter(bad, good) {
		t.Error("сравнение не должно работать в обе стороны")
	}

	// Один отказ из десяти — шум измерения, а не свойство сервера.
	nine := Result{MetaOK: 9, MetaTries: 10}
	if MetaBetter(good, nine) {
		t.Error("разница в одну попытку не должна ничего решать")
	}

	// Неизмеренный сервер не сравнивается: это не ноль.
	var none Result
	if MetaBetter(good, none) || MetaBetter(none, good) {
		t.Error("непроверенный сервер нельзя сравнивать по доступности")
	}
}

func TestBetterPrefersMetaOverSpeed(t *testing.T) {
	// Ровно случай декабря: немецкий сервер быстрее, но теряет к Meta
	// треть соединений, а чешский медленнее и пускает почти всё.
	fastBadMeta := Result{Latency: 3, Tunnel: 232, Speed: 134, MetaOK: 13, MetaTries: 20}
	slowGoodMeta := Result{Latency: 3, Tunnel: 233, Speed: 107, MetaOK: 18, MetaTries: 20}
	if !Better(slowGoodMeta, fastBadMeta) {
		t.Error("сервер с заметно лучшей доступностью Meta должен выигрывать у более быстрого")
	}
	if Better(fastBadMeta, slowGoodMeta) {
		t.Error("сравнение не должно работать в обе стороны")
	}
}

func TestBetterUnchangedWithoutMetaData(t *testing.T) {
	// Проверка выключена или ещё не доходила до этих серверов — порядок
	// должен остаться прежним, то есть по скорости.
	fast := Result{Latency: 120, Speed: 90}
	slow := Result{Latency: 20, Speed: 30}
	if !Better(fast, slow) {
		t.Error("без замеров доступности должна решать скорость, как и раньше")
	}

	// И при равной доступности — тоже скорость.
	fast.MetaOK, fast.MetaTries = 8, 10
	slow.MetaOK, slow.MetaTries = 8, 10
	if !Better(fast, slow) {
		t.Error("при одинаковой доступности должна решать скорость")
	}
}

func TestBetterKeepsDeadServersLast(t *testing.T) {
	// Мёртвый сервер не должен всплывать наверх из-за того, что
	// доступность Meta у него не мерили, а у живого она неидеальна.
	dead := Result{Error: "connection refused"}
	alive := Result{Latency: 3, Tunnel: 200, Speed: 50, MetaOK: 4, MetaTries: 10}
	if Better(dead, alive) {
		t.Error("недоступный сервер не должен обгонять работающий")
	}
	if !Better(alive, dead) {
		t.Error("работающий сервер должен идти раньше недоступного")
	}
}

func TestMetaCandidatesOrder(t *testing.T) {
	results := []Result{
		{Key: "быстрый", Latency: 3, Tunnel: 100, Speed: 200, MetaOK: 9, MetaTries: 10},
		{Key: "мёртвый", Error: "отказ"},
		{Key: "новый", Latency: 3, Tunnel: 150, Speed: 50},
		{Key: "рабочий", Latency: 3, Tunnel: 120, Speed: 80, MetaOK: 5, MetaTries: 10},
		{Key: "медленный", Latency: 3, Tunnel: 300, Speed: 10, MetaOK: 9, MetaTries: 10},
	}
	idx := metaCandidates(results, 3, "рабочий")
	var keys []string
	for _, i := range idx {
		keys = append(keys, results[i].Key)
	}
	want := []string{"рабочий", "новый", "быстрый"}
	if len(keys) != len(want) {
		t.Fatalf("выбрано %v, ожидалось %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("выбрано %v, ожидалось %v", keys, want)
		}
	}
}

func TestMetaCandidatesSkipsDeadServers(t *testing.T) {
	results := []Result{
		{Key: "мёртвый", Error: "отказ"},
		{Key: "без туннеля", Latency: 3, TunnelError: "нет доступа"},
		{Key: "живой", Latency: 3, Tunnel: 100, Speed: 50},
	}
	idx := metaCandidates(results, 10, "")
	if len(idx) != 1 || results[idx[0]].Key != "живой" {
		t.Errorf("мерить доступность надо только у работающих серверов, выбрано %v", idx)
	}
}

func TestMetaCandidatesRecheckPoorlyRatedServers(t *testing.T) {
	// Сервер с плохим прошлым замером должен попадать на перепроверку:
	// иначе один неудачный вечер навсегда вычеркнул бы его из подписки.
	results := []Result{
		{Key: "хороший", Latency: 3, Tunnel: 100, Speed: 100, MetaOK: 10, MetaTries: 10},
		{Key: "оступившийся", Latency: 3, Tunnel: 100, Speed: 150, MetaOK: 1, MetaTries: 10},
	}
	idx := metaCandidates(results, 1, "")
	if len(idx) != 1 || results[idx[0]].Key != "оступившийся" {
		t.Errorf("перепроверять надо по скорости, а не по прошлой доступности; выбрано %v", idx)
	}
}
