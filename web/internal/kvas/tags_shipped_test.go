package kvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shippedTags — tags.list, который уезжает на роутеры в пакете.
var shippedTags = filepath.Join("..", "..", "..", "opt", "etc", "conf", "tags.list")

// Файл правят руками, и опечатка в нём всплыла бы только на роутере:
// CLI Кваса примет её за домен. Поэтому каждый домен проверяем тем же
// правилом, что и ввод в интерфейсе.
func TestShippedTagsAreValid(t *testing.T) {
	tags, err := ReadTags(shippedTags)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) == 0 {
		t.Fatal("в tags.list нет ни одной закваски")
	}
	seen := map[string]bool{}
	for _, tag := range tags {
		if seen[tag.Name] {
			t.Errorf("закваска [%s] встречается дважды", tag.Name)
		}
		seen[tag.Name] = true
		if len(tag.Domains) == 0 {
			t.Errorf("закваска [%s] пуста", tag.Name)
		}
		for _, d := range tag.Domains {
			if _, err := NormalizeDomain(d); err != nil {
				t.Errorf("закваска [%s]: некорректный домен %q", tag.Name, d)
			}
		}
	}
}

// Интерфейс строки с решёткой пропускает, а CLI Кваса (get_tag_domain_list)
// нет: комментарий внутри закваски ушёл бы в список как домен.
func TestShippedTagsHaveNoComments(t *testing.T) {
	data, err := os.ReadFile(shippedTags)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Errorf("строка %d: комментарий в tags.list: %q", i+1, line)
		}
	}
}

// plex.direct разрешается в адреса самого сервера Plex, чаще всего
// домашние: через туннель до него из своей же сети не достучаться.
func TestPlexTagKeepsServerDirect(t *testing.T) {
	tags, err := ReadTags(shippedTags)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range tags {
		if tag.Name != "plex" {
			continue
		}
		hasMain := false
		for _, d := range tag.Domains {
			if d == "plex.tv" {
				hasMain = true
			}
			if d == "plex.direct" || strings.HasSuffix(d, ".plex.direct") {
				t.Errorf("в закваске plex не должно быть %s: локальный сервер окажется за туннелем", d)
			}
		}
		if !hasMain {
			t.Error("в закваске plex нет plex.tv")
		}
		return
	}
	t.Fatal("закваски plex нет в tags.list")
}
