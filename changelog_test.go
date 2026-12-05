package gockup

import (
	"strings"
	"testing"
)

func TestChangelogOf(t *testing.T) {
	got := changelogOf("# Changelog\n\nIntro.\n\n## [Unreleased]\n\n### Added\n\n- Not out.\n\n" +
		"## [0.2.0] - 2026-12-03\n\n### Added\n\n- **Journeys**: name a way.\n\n### Fixed\n\n- A crash\n  on start.\n\n" +
		"## [0.1.0] - 2026-12-02\n\n### Added\n\n- First.\n")
	if len(got) != 2 {
		t.Fatalf("versions = %+v", got)
	}
	v := got[0]
	if v.version != "0.2.0" || v.date != "2026-12-03" || len(v.kinds) != 2 {
		t.Fatalf("0.2.0 = %+v", v)
	}
	if k := v.kinds[0]; k.name != "Added" || len(k.news) != 1 || k.news[0] != (news{"Journeys", "Name a way."}) {
		t.Errorf("added = %+v", k)
	}
	if k := v.kinds[1]; k.name != "Fixed" || len(k.news) != 1 || k.news[0].text != "A crash on start." {
		t.Errorf("fixed = %+v", k)
	}
	if got[1].version != "0.1.0" || got[1].kinds[0].news[0].text != "First." {
		t.Errorf("0.1.0 = %+v", got[1])
	}
}

func TestTheChangesOpenOnceAfterAnUpdate(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.db.SetSetting(changelogSeenSetting, "v0.6.0")
	a.updates.version = "v0.6.2"
	a.sinceSeen()
	if a.dialog != "changelog" {
		t.Fatalf("dialog = %q", a.dialog)
	}
	src := a.overPage(a.homeScreen())
	for _, want := range []string{"gockup is now 0.6.2", "since 0.6.0", `version="0.6.2"`, `version="0.6.1"`, "· in use"} {
		if !strings.Contains(src, want) {
			t.Errorf("the dialog has no %q", want)
		}
	}
	if strings.Contains(src, `version="0.6.0"`) {
		t.Error("the dialog tells of the version the user had")
	}
	a.act("dialog-close")
	a.sinceSeen()
	if a.dialog != "" {
		t.Error("told again")
	}
}

func TestTheChangesAreNotToldAtTheFirstStart(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.updates.version = "v0.6.2"
	a.sinceSeen()
	if seen, _ := a.db.Setting(changelogSeenSetting); a.dialog != "" || seen != "v0.6.2" {
		t.Errorf("dialog %q, seen %q", a.dialog, seen)
	}
	a.updates.version = "(devel)"
	a.sinceSeen()
	if seen, _ := a.db.Setting(changelogSeenSetting); a.dialog != "" || seen != "v0.6.2" {
		t.Errorf("from source: dialog %q, seen %q", a.dialog, seen)
	}
}

func TestSettingsListEveryVersion(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.updates.version = "v0.6.2"
	a.act("settings-section:" + changelogSettings)
	src := a.settingsScreen()
	for _, want := range []string{`version="0.6.2" date="2026-12-04 · in use"`, `version="0.1.0"`, "FIXED"} {
		if !strings.Contains(src, want) {
			t.Errorf("the section has no %q", want)
		}
	}
}
