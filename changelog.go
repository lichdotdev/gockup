package gockup

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed CHANGELOG.md
var changelogMD string

const (
	// changelogSettings is the settings section of every version's changes.
	changelogSettings = "changelog"
	// changelogSeenSetting is the version the user was last told the changes of.
	changelogSeenSetting = "changelog-seen"
	// newsUnscrolled is how many changes the dialog after an update shows
	// before it scrolls.
	newsUnscrolled = 4
)

// logVersion is one released version of the changelog, its changes by kind:
// Added, Changed, Fixed.
type logVersion struct {
	version, date string
	kinds         []logKind
}

type logKind struct {
	name string
	news []news
}

// changelogOf reads a Keep a Changelog file. The Unreleased section is no
// version anybody has, and is left out.
func changelogOf(md string) []logVersion {
	var out []logVersion
	var body strings.Builder
	in := false
	flush := func() {
		if in && len(out) > 0 {
			v := &out[len(out)-1]
			if len(v.kinds) > 0 {
				v.kinds[len(v.kinds)-1].news = newsOf(body.String())
			}
		}
		body.Reset()
	}
	for line := range strings.Lines(md) {
		switch {
		case strings.HasPrefix(line, "## "):
			flush()
			version, date, ok := strings.Cut(strings.TrimSpace(line[3:]), " - ")
			in = ok
			if ok {
				out = append(out, logVersion{version: strings.Trim(version, "[]"), date: date})
			}
		case strings.HasPrefix(line, "### ") && in:
			flush()
			v := &out[len(out)-1]
			v.kinds = append(v.kinds, logKind{name: strings.TrimSpace(line[4:])})
		default:
			body.WriteString(line)
		}
	}
	flush()
	return out
}

// sinceSeen opens the dialog of what changed at the first start of a newer
// version, and keeps that it was told. Not at the first start of all, nor in
// a build from source. a.mu must be held.
func (a *studio) sinceSeen() {
	now := a.updates.version
	if !releaseVersion.MatchString(now) {
		return
	}
	seen, err := a.db.Setting(changelogSeenSetting)
	if err != nil || seen == now {
		return
	}
	a.db.SetSetting(changelogSeenSetting, now)
	if seen != "" && newer(now, seen) && len(a.changesSince(seen)) > 0 {
		a.dialog, a.seenBefore = "changelog", seen
	}
}

// changesSince is the versions after seen, up to the one in use.
func (a *studio) changesSince(seen string) []logVersion {
	var out []logVersion
	for _, v := range changelogOf(changelogMD) {
		if newer("v"+v.version, seen) && !newer("v"+v.version, a.updates.version) {
			out = append(out, v)
		}
	}
	return out
}

// writeVersion writes one version and its changes, "in use" by the date of
// the one running.
func (a *studio) writeVersion(b *strings.Builder, v logVersion) {
	date := v.date
	if "v"+v.version == a.updates.version {
		date += " · in use"
	}
	fmt.Fprintf(b, "ChangeVersion version=%q date=%q {\n", v.version, date)
	for _, k := range v.kinds {
		fmt.Fprintf(b, "Text text=%q size=11 bold=true color=\"#80726a\"\n", strings.ToUpper(k.name))
		for _, n := range k.news {
			if n.name == "" {
				fmt.Fprintf(b, "UpdateNews { Text text=%q color=\"#dccfc7\" }\n", n.text)
				continue
			}
			fmt.Fprintf(b, "UpdateNews { Text text=%q color=\"#dccfc7\" Text text=%q size=12 color=\"#9c8d84\" }\n", n.name, n.text)
		}
	}
	b.WriteString("}\n")
}

// changelogSection writes Settings › Changelog: every version, the newest first.
func (a *studio) changelogSection(b *strings.Builder) {
	for i, v := range changelogOf(changelogMD) {
		if i > 0 {
			b.WriteString("HLine\n")
		}
		a.writeVersion(b, v)
	}
}

// changelogDialog writes what changed since the version the user had.
func (a *studio) changelogDialog(b *strings.Builder) {
	vs := a.changesSince(a.seenBefore)
	fmt.Fprintf(b, "Flex axis=horizontal justify=center { Inset top=90 { Surface { AgentsBox title=%q text=%q {\n",
		"gockup is now "+strings.TrimPrefix(a.updates.version, "v"),
		"What changed since "+strings.TrimPrefix(a.seenBefore, "v")+", the version you had.")
	count := 0
	for _, v := range vs {
		for _, k := range v.kinds {
			count += len(k.news)
		}
	}
	if count > newsUnscrolled {
		b.WriteString("Sized height=380 { Scroll axis=vertical spacing=20 {\n")
	} else {
		b.WriteString("Flex axis=vertical spacing=20 align=stretch {\n")
	}
	for _, v := range vs {
		a.writeVersion(b, v)
	}
	if count > newsUnscrolled {
		b.WriteString("}\n")
	}
	b.WriteString("}\n")
	b.WriteString("AgentsFoot text=\"Every version in Settings › Changelog\" { AgentsMain text=\"Got it\" open=\"dialog-close\" }\n")
	b.WriteString("} } } }\n")
}
