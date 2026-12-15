// Пакет localtz выставляет часовой пояс роутера, когда Go не может
// определить его сам.
//
// Keenetic хранит пояс строкой POSIX в /etc/TZ («MSK-3»), а /etc/localtime
// у него — ссылка на такой же текстовый файл, не на базу tzdata. Go этот
// формат не читает и молча откатывается к UTC: расписание «04:30»
// срабатывало в 07:30 по Москве, а интерфейс и журнал показывали время на
// три часа меньше настоящего.
package localtz

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Где искать пояс, если Go остался на UTC: сначала настройка самого
// Keenetic, затем база tzdata из Entware.
const (
	posixFile = "/etc/TZ"
	tzifFile  = "/opt/etc/localtime"
)

var errBadSpec = errors.New("строка часового пояса не распознана")

// Setup выставляет time.Local по настройкам роутера и сообщает, откуда
// взят пояс; пустая строка — менять ничего не понадобилось. Вызывать в
// самом начале работы, пока не запущены горутины.
func Setup() (string, error) {
	loc, from, err := detect(time.Local, os.LookupEnv, os.ReadFile)
	if loc != nil {
		time.Local = loc
	}
	return from, err
}

// detect решает, какой пояс поставить. Возвращает nil, если текущий
// подходит: Go нашёл пояс сам или UTC выбран явно.
func detect(current *time.Location, lookupEnv func(string) (string, bool),
	readFile func(string) ([]byte, error)) (*time.Location, string, error) {

	// Go разобрался сам: /etc/localtime оказался настоящей базой tzdata,
	// либо её указывает переменная TZ.
	if current.String() != "UTC" {
		return nil, "", nil
	}

	// Заданная переменная TZ решает за всех: пустая или «UTC» означает
	// осознанный выбор UTC, остальное Go не понял — разбираем как POSIX.
	if tz, ok := lookupEnv("TZ"); ok {
		tz = strings.TrimPrefix(strings.TrimSpace(tz), ":")
		if tz == "" || tz == "UTC" {
			return nil, "", nil
		}
		loc, err := FromPOSIX(tz)
		if err != nil {
			return nil, "", fmt.Errorf("переменная TZ=%q: %w", tz, err)
		}
		return loc, "TZ", nil
	}

	var posixErr error
	if data, err := readFile(posixFile); err == nil {
		if spec := strings.TrimSpace(string(data)); spec != "" {
			loc, err := FromPOSIX(spec)
			if err == nil {
				return loc, posixFile, nil
			}
			posixErr = fmt.Errorf("%s: %q: %w", posixFile, spec, err)
		}
	}
	if data, err := readFile(tzifFile); err == nil {
		if loc, err := time.LoadLocationFromTZData("Local", data); err == nil {
			return loc, tzifFile, nil
		}
	}
	return nil, "", posixErr
}

// FromPOSIX строит пояс по строке POSIX TZ: «MSK-3», «<+03>-3»,
// «CET-1CEST,M3.5.0,M10.5.0/3». Правила разбирает сам Go: строка ложится
// хвостом в минимальный файл TZif без переходов, и время любого момента
// считается по ней.
func FromPOSIX(spec string) (*time.Location, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.ContainsAny(spec, "\n\x00") {
		return nil, errBadSpec
	}
	loc, err := time.LoadLocationFromTZData("Local", tzifWithFooter(spec))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBadSpec, err)
	}
	// Нераспознанную строку Go молча заменяет зоной-заглушкой из файла,
	// поэтому проверяем, что пояс действительно взят из строки — зимой
	// и летом, раз правила перехода могут быть только у одной половины.
	year := time.Now().Year()
	for _, m := range []time.Month{time.January, time.July} {
		if name, _ := time.Date(year, m, 1, 12, 0, 0, 0, loc).Zone(); name == placeholder {
			return nil, errBadSpec
		}
	}
	return loc, nil
}

// placeholder — имя зоны-заглушки в собранном файле. Строка POSIX такого
// имени не даёт: без угловых скобок в нём не меньше трёх букв.
const placeholder = "?"

// tzifWithFooter собирает файл TZif версии 2 без переходов, с одной
// зоной-заглушкой и строкой POSIX в хвосте (RFC 8536, раздел 3.3).
func tzifWithFooter(spec string) []byte {
	abbrev := []byte(placeholder + "\x00")
	block := func(b []byte) []byte {
		b = append(b, "TZif2"...)
		b = append(b, make([]byte, 15)...)
		// isutcnt, isstdcnt, leapcnt, timecnt, typecnt, charcnt.
		for _, n := range []uint32{0, 0, 0, 0, 1, uint32(len(abbrev))} {
			b = binary.BigEndian.AppendUint32(b, n)
		}
		// Единственный ttinfo: смещение 0, не летнее, имя с позиции 0.
		b = append(b, 0, 0, 0, 0, 0, 0)
		return append(b, abbrev...)
	}
	// Данные версии 1 и версии 2: без переходов они совпадают.
	data := block(block(nil))
	data = append(data, '\n')
	data = append(data, spec...)
	return append(data, '\n')
}
