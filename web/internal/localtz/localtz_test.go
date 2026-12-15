package localtz

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

func zoneAt(t *testing.T, loc *time.Location, at time.Time) (string, int) {
	t.Helper()
	return at.In(loc).Zone()
}

func TestFromPOSIXFixedOffset(t *testing.T) {
	loc, err := FromPOSIX("MSK-3")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []time.Month{time.January, time.July} {
		name, off := zoneAt(t, loc, time.Date(2026, m, 15, 12, 0, 0, 0, time.UTC))
		if name != "MSK" || off != 3*3600 {
			t.Errorf("%s: получено %s %d, ожидалось MSK +10800", m, name, off)
		}
	}
	// Ради чего всё затевалось: 04:30 по Москве — это 01:30 UTC.
	if got := time.Date(2026, 12, 16, 4, 30, 0, 0, loc).UTC(); got.Hour() != 1 || got.Minute() != 30 {
		t.Errorf("04:30 по Москве превратилось в %s UTC", got.Format("15:04"))
	}
}

func TestFromPOSIXQuotedName(t *testing.T) {
	loc, err := FromPOSIX("<+03>-3")
	if err != nil {
		t.Fatal(err)
	}
	if name, off := zoneAt(t, loc, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); name != "+03" || off != 3*3600 {
		t.Errorf("получено %s %d", name, off)
	}
}

func TestFromPOSIXDaylightSaving(t *testing.T) {
	loc, err := FromPOSIX("CET-1CEST,M3.5.0,M10.5.0/3")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   time.Time
		name string
		off  int
	}{
		{time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), "CET", 3600},
		{time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC), "CEST", 7200},
		// Переход в последнее воскресенье марта, 29.03.2026, в 01:00 UTC.
		{time.Date(2026, 3, 29, 0, 59, 0, 0, time.UTC), "CET", 3600},
		{time.Date(2026, 3, 29, 1, 1, 0, 0, time.UTC), "CEST", 7200},
	}
	for _, c := range cases {
		if name, off := zoneAt(t, loc, c.at); name != c.name || off != c.off {
			t.Errorf("%s: получено %s %d, ожидалось %s %d", c.at, name, off, c.name, c.off)
		}
	}
}

func TestFromPOSIXRejectsGarbage(t *testing.T) {
	for _, bad := range []string{"", "   ", "12", "MSK", "Europe/Moscow", "M\nSK-3", "CET-1CEST,нечто"} {
		if _, err := FromPOSIX(bad); err == nil {
			t.Errorf("строка %q принята", bad)
		}
	}
}

// files — подмена файловой системы для detect.
type files map[string]string

func (f files) read(path string) ([]byte, error) {
	if s, ok := f[path]; ok {
		return []byte(s), nil
	}
	return nil, fs.ErrNotExist
}

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func TestDetect(t *testing.T) {
	tzif := string(tzifWithFooter("MSK-3"))
	cases := []struct {
		name     string
		current  *time.Location
		env      map[string]string
		files    files
		wantFrom string // "" — пояс не меняется
		wantErr  bool
	}{
		// Так выглядит KN-2710: TZ не задан, Go остался на UTC.
		{"роутер Keenetic", time.UTC, nil, files{posixFile: "MSK-3\n"}, posixFile, false},
		{"Go нашёл пояс сам", time.FixedZone("Local", 0), nil, files{posixFile: "MSK-3"}, "", false},
		{"TZ пуст — UTC выбран явно", time.UTC, map[string]string{"TZ": ""}, files{posixFile: "MSK-3"}, "", false},
		{"TZ=UTC", time.UTC, map[string]string{"TZ": "UTC"}, files{posixFile: "MSK-3"}, "", false},
		{"TZ строкой POSIX", time.UTC, map[string]string{"TZ": "MSK-3"}, nil, "TZ", false},
		{"TZ не разобран", time.UTC, map[string]string{"TZ": "чепуха"}, files{posixFile: "MSK-3"}, "", true},
		{"только tzdata из Entware", time.UTC, nil, files{tzifFile: tzif}, tzifFile, false},
		{"/etc/TZ испорчен, есть tzdata", time.UTC, nil, files{posixFile: "???", tzifFile: tzif}, tzifFile, false},
		{"/etc/TZ испорчен, больше ничего", time.UTC, nil, files{posixFile: "???"}, "", true},
		{"ничего нет", time.UTC, nil, nil, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loc, from, err := detect(c.current, env(c.env), c.files.read)
			if (err != nil) != c.wantErr {
				t.Fatalf("ошибка: %v, ожидалась: %v", err, c.wantErr)
			}
			if from != c.wantFrom {
				t.Fatalf("источник %q, ожидался %q", from, c.wantFrom)
			}
			if c.wantFrom == "" {
				if loc != nil {
					t.Fatalf("пояс не должен меняться, получено %s", loc)
				}
				return
			}
			if name, off := zoneAt(t, loc, time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)); name != "MSK" || off != 3*3600 {
				t.Errorf("получено %s %d, ожидалось MSK +10800", name, off)
			}
		})
	}
}

func TestDetectErrorMentionsSource(t *testing.T) {
	_, _, err := detect(time.UTC, env(nil), files{posixFile: "???"}.read)
	if !errors.Is(err, errBadSpec) {
		t.Errorf("ожидалась ошибка разбора, получено %v", err)
	}
}
