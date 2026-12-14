package autovpn

import (
	"testing"

	"github.com/clrmsc/kvas-web/web/internal/probe"
)

func TestKeepCurrentSwitchesForBetterMeta(t *testing.T) {
	// Декабрьский случай: текущий сервер быстрее, и запас по скорости в
	// 15% удержал бы нас на нём — но через него не открывается лента.
	results := []probe.Result{
		{Key: "чешский", Latency: 3, Tunnel: 233, Speed: 107, MetaOK: 18, MetaTries: 20},
		{Key: "текущий", Latency: 3, Tunnel: 232, Speed: 134, MetaOK: 13, MetaTries: 20},
	}
	keep, reason := keepCurrent(results, "текущий")
	if keep {
		t.Errorf("ради заметно лучшей доступности Meta нужно переключаться, остались: %s", reason)
	}
}

func TestKeepCurrentHoldsServerWithBetterMeta(t *testing.T) {
	// Обратный случай: соперник быстрее, но к Meta пускает заметно хуже.
	results := []probe.Result{
		{Key: "быстрый", Latency: 3, Tunnel: 200, Speed: 300, MetaOK: 8, MetaTries: 20},
		{Key: "текущий", Latency: 3, Tunnel: 232, Speed: 100, MetaOK: 19, MetaTries: 20},
	}
	keep, reason := keepCurrent(results, "текущий")
	if !keep {
		t.Error("нельзя уходить с сервера, который заметно лучше пускает к Meta")
	}
	if reason == "" {
		t.Error("причина должна попадать в журнал")
	}
}

func TestKeepCurrentUnchangedWithoutMetaData(t *testing.T) {
	// Проверка выключена — поведение должно остаться прежним.
	results := []probe.Result{
		{Key: "лучший", Latency: 3, Speed: 103},
		{Key: "текущий", Latency: 3, Speed: 99},
	}
	if keep, _ := keepCurrent(results, "текущий"); !keep {
		t.Error("без замеров доступности должен работать прежний запас по скорости")
	}
}

func TestMetaCheckOnByDefault(t *testing.T) {
	if !DefaultState().MetaCheck {
		t.Error("проверка доступности Meta должна быть включена по умолчанию")
	}
}

func TestDisablingMetaCheckClearsMeasurements(t *testing.T) {
	m, _ := newTestManager(t)

	m.mu.Lock()
	m.state.MetaCheck = true
	m.state.Results = []probe.Result{
		{Key: "один", Speed: 100, MetaOK: 4, MetaTries: 10, MetaError: "обрыв"},
		{Key: "два", Speed: 90, MetaOK: 9, MetaTries: 10},
	}
	m.mu.Unlock()

	off := false
	st, err := m.UpdateSettings(Settings{MetaCheck: &off})
	if err != nil {
		t.Fatal(err)
	}
	if st.MetaCheck {
		t.Error("настройка должна была выключиться")
	}
	for _, r := range st.Results {
		if r.MetaKnown() || r.MetaError != "" {
			t.Errorf("после выключения замеры должны быть стёрты, остался %+v", r)
		}
		if r.Speed == 0 {
			t.Error("скорость стирать не надо — она к проверке Meta не относится")
		}
	}
}

func TestEnablingMetaCheckKeepsOtherResults(t *testing.T) {
	m, _ := newTestManager(t)

	m.mu.Lock()
	m.state.MetaCheck = false
	m.state.Results = []probe.Result{{Key: "один", Speed: 100}}
	m.mu.Unlock()

	on := true
	st, err := m.UpdateSettings(Settings{MetaCheck: &on})
	if err != nil {
		t.Fatal(err)
	}
	if !st.MetaCheck {
		t.Error("настройка должна была включиться")
	}
	if len(st.Results) != 1 || st.Results[0].Speed != 100 {
		t.Errorf("включение проверки не должно трогать результаты: %+v", st.Results)
	}
}
