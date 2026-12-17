package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func settingsFixture(t *testing.T) (repo, home, dest string) {
	t.Helper()
	repo, home = fixture(t)
	write(t, filepath.Join(repo, "install.yml"), strings.Replace(installYML, "    agents: all\n", "    agents: all\n    settings: settings/claude.json\n", 1))
	write(t, filepath.Join(repo, "settings", "claude.json"), `{"outputStyle": "Concise"}`)
	dest = filepath.Join(home, ".claude", "settings.json")
	write(t, dest, `{"theme": "dark"}`)
	return repo, home, dest
}

func TestSettingsVerdictsCarryTheOwnedPath(t *testing.T) {
	repo, home, dest := settingsFixture(t)
	s := load(t, repo, home)
	var got []string
	for _, v := range s.Status() {
		if v.Destination == dest {
			got = append(got, v.Code+" "+v.Key)
		}
	}
	if strings.Join(got, ",") != "MISSING /outputStyle" {
		t.Fatalf("settings verdicts = %v", got)
	}
	d, err := s.Diff(dest)
	if err != nil {
		t.Fatal(err)
	}
	u := d.Unified(3)
	if !strings.Contains(u, `+  "outputStyle": "Concise",`) || !strings.Contains(u, `"theme": "dark"`) {
		t.Fatalf("diff:\n%s", u)
	}
	installed(t, s)
	if got := read(t, dest); !strings.Contains(got, `"theme": "dark"`) || !strings.Contains(got, `"outputStyle": "Concise"`) {
		t.Fatalf("installed %q", got)
	}
	if got := verdict(t, load(t, repo, home), dest); got != "OK" {
		t.Fatalf("after install: %s", got)
	}
}

func TestSettingsInvalidDestinationReadsInvalidWithReason(t *testing.T) {
	repo, home, dest := settingsFixture(t)
	write(t, dest, `not json`)
	s := load(t, repo, home)
	for _, v := range s.Status() {
		if v.Destination == dest {
			if v.Code != "INVALID" || !strings.Contains(v.Reason, "not valid JSON") {
				t.Fatalf("verdict %+v", v)
			}
			return
		}
	}
	t.Fatal("no verdict for the settings file")
}

func TestDroppedSettingsDiffRemovesOnlyOwnedKeys(t *testing.T) {
	repo, home, dest := settingsFixture(t)
	installed(t, load(t, repo, home))
	write(t, filepath.Join(repo, "install.yml"), installYML)
	d, err := load(t, repo, home).Diff(dest)
	if err != nil {
		t.Fatal(err)
	}
	u := d.Unified(3)
	if !strings.Contains(u, `-  "outputStyle": "Concise",`) || strings.Contains(u, `-  "theme"`) {
		t.Fatalf("diff:\n%s", u)
	}
}
