package gockup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// updateSettings is the settings section of gockup's own version.
const updateSettings = "updates"

const (
	// the settings keys of the updates: "off" when gockup is not to look by
	// itself, when it last looked, what it found, and the version whose
	// notice the user closed
	updateLookSetting   = "update-look"
	updateLookedSetting = "update-looked"
	updateLatestSetting = "update-latest"
	updateClosedSetting = "update-closed"

	// lookEvery is how often gockup looks by itself, when it opens.
	lookEvery = 24 * time.Hour
	// newsShown is how many of a release's changes the page lists.
	newsShown = 6
	megabyte  = 1 << 20
)

// updatesUI is what the window knows of gockup's versions.
type updatesUI struct {
	from    updater
	bin     string
	version string
	install installation

	latest  release
	looked  time.Time
	looking bool
	failed  string
	// cancel stops the update under way; nil when there is none.
	cancel      context.CancelFunc
	done, total int64
	// restart opens the gockup an update put in bin.
	restart func(bin string, env []string) error
}

// loadUpdates reads what the last look found. a.mu must be held.
func (a *studio) loadUpdates() {
	u := &a.updates
	if kept, _ := a.db.Setting(updateLatestSetting); kept != "" {
		json.Unmarshal([]byte(kept), &u.latest)
	}
	if at, _ := a.db.Setting(updateLookedSetting); at != "" {
		u.looked, _ = time.Parse(time.RFC3339, at)
	}
}

// lookByItself looks for a new version unless the user said not to, a look
// was made in the last day, or there is none to have.
func (a *studio) lookByItself() {
	in := howInstalled(baseBin)
	if in.kind == installOwn {
		dropReplaced(baseBin)
	}
	a.mu.Lock()
	a.updates.install = in
	choice, _ := a.db.Setting(updateLookSetting)
	due := in.kind != installSource && choice != "off" && time.Since(a.updates.looked) > lookEvery
	a.regen()
	a.mu.Unlock()
	a.invalidate()
	if due {
		a.look()
	}
}

// look asks GitHub for the latest version, off the window's turn.
func (a *studio) look() {
	a.mu.Lock()
	u := &a.updates
	if u.looking || u.cancel != nil {
		a.mu.Unlock()
		return
	}
	u.looking, u.failed = true, ""
	a.regen()
	from := u.from
	a.mu.Unlock()
	a.invalidate()

	got, err := from.latest(context.Background())

	a.mu.Lock()
	defer a.mu.Unlock()
	u.looking = false
	if err != nil {
		u.failed = "Could not look for a new version: " + err.Error()
	} else {
		u.latest, u.looked = got, time.Now()
		kept, _ := json.Marshal(got)
		err = errors.Join(a.db.SetSetting(updateLatestSetting, string(kept)), a.db.SetSetting(updateLookedSetting, u.looked.Format(time.RFC3339)))
		if err != nil {
			u.failed = err.Error()
		}
	}
	a.regen()
	a.invalidate()
}

// updateOut reports whether there is a newer version for this gockup; one
// built from source is not the releases' to update.
func (a *studio) updateOut() bool {
	return a.updates.install.kind != installSource && newer(a.updates.latest.Version, a.updates.version)
}

// startUpdate gets the latest version, puts it in this one's place and
// restarts into it. a.mu must be held.
func (a *studio) startUpdate() {
	u := &a.updates
	if u.cancel != nil || !a.updateOut() || u.install.kind != installOwn {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.failed, u.done, u.total = cancel, "", 0, 0
	a.settings, a.section, a.dialog = true, updateSettings, ""
	from, bin, version := u.from, u.bin, u.latest.Version
	go func() {
		defer cancel()
		err := from.update(ctx, bin, version, func(done, total int64) {
			a.mu.Lock()
			// told by the megabyte: each is a frame
			tell := done/megabyte != u.done/megabyte
			u.done, u.total = done, total
			if tell {
				a.regen()
			}
			a.mu.Unlock()
			if tell {
				a.invalidate()
			}
		})
		a.mu.Lock()
		if err == nil {
			env := append(os.Environ(), appStateEnv+"="+a.savedState())
			a.mu.Unlock()
			if err = u.restart(bin, env); err == nil {
				return
			}
			err = fmt.Errorf("%s is installed, and opens the next time you open gockup: %w", version[1:], err)
			a.mu.Lock()
		}
		u.cancel = nil
		if !errors.Is(err, context.Canceled) {
			u.failed = "Not updated: " + err.Error()
		}
		a.regen()
		a.mu.Unlock()
		a.invalidate()
	}()
}

// updateAct does the updates' actions, named after "update-".
func (a *studio) updateAct(verb string) error {
	u := &a.updates
	switch verb {
	case "look":
		go a.look()
	case "start":
		a.startUpdate()
	case "cancel":
		if u.cancel != nil {
			u.cancel()
		}
	case "close":
		return a.db.SetSetting(updateClosedSetting, u.latest.Version)
	case "page":
		return openPage(u.latest.page())
	case "auto":
		choice, err := a.db.Setting(updateLookSetting)
		if err != nil {
			return err
		}
		if choice == "off" {
			return a.db.SetSetting(updateLookSetting, "")
		}
		return a.db.SetSetting(updateLookSetting, "off")
	}
	return nil
}

// news is one change of a release: its name, when the notes give it one, and
// what it is.
type news struct{ name, text string }

// newsOf reads a release's notes, a list with each change's name in bold.
func newsOf(notes string) []news {
	var items []string
	open := false
	for line := range strings.Lines(notes) {
		line = strings.TrimRight(line, "\r\n")
		text := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "- "):
			items, open = append(items, text[2:]), true
		case text == "" || !strings.HasPrefix(line, " "):
			open = false
		case open:
			items[len(items)-1] += " " + text
		}
	}
	out := make([]news, 0, len(items))
	for _, item := range items {
		n := news{text: item}
		if rest, ok := strings.CutPrefix(item, "**"); ok {
			if name, text, ok := strings.Cut(rest, "**"); ok {
				n = news{strings.TrimSuffix(name, "."), strings.TrimLeft(text, ":. ")}
			}
		}
		n.text = strings.NewReplacer("**", "", "`", "").Replace(n.text)
		if n.name != "" && n.text != "" {
			r, size := utf8.DecodeRuneInString(n.text)
			n.text = string(unicode.ToUpper(r)) + n.text[size:]
		}
		out = append(out, n)
	}
	return out
}

// updateHead writes the version out, or how getting it goes, with what is to
// be done about it at its right.
func (a *studio) updateHead(b *strings.Builder, text, right string) {
	fmt.Fprintf(b, "UpdateHead title=%q text=%q icon=\"down.svg\" color=\"#ff5f3d\" tint=\"#ff5f3d26\" {\n%s\n}\n",
		"gockup "+a.updates.latest.Version[1:]+" is out", text, right)
}

// updateNotice tells, over the projects, of a version the user has not been
// told of.
func (a *studio) updateNotice(b *strings.Builder) {
	closed, _ := a.db.Setting(updateClosedSetting)
	if !a.updateOut() || closed == a.updates.latest.Version {
		return
	}
	right := `Inset right=6 { Text text="Not now" size=12 color="#9c8d84" goto="update-close" }` + "\n"
	if a.updates.install.kind == installOwn {
		right += `Inset right=6 { Text text="What is new" size=12 color="#dccfc7" goto="update-open" }` + "\n" + `AgentsMain text="Update and restart" open="update-start"`
	} else {
		right += `AgentsMain text="See how to update" open="update-open"`
	}
	b.WriteString("AgentList {\n")
	a.updateHead(b, "You have "+strings.TrimPrefix(a.updates.version, "v")+".", right)
	b.WriteString("}\n")
}

// updateSection writes the settings' Updates section.
func (a *studio) updateSection(b *strings.Builder) {
	u := &a.updates
	have := strings.TrimPrefix(u.version, "v")
	if u.install.kind == installSource {
		fmt.Fprintf(b, "AgentList {\nUpdateHead title=%q text=\"Built from source: update the checkout and build it again.\" icon=\"code.svg\" color=\"#9c8d84\" tint=\"#9c8d8426\"\n}\n", "gockup "+have)
		return
	}
	b.WriteString("AgentList {\n")
	switch {
	case u.cancel != nil:
		text := "Starting the download."
		if u.total > 0 {
			text = fmt.Sprintf("%d of %d MB. gockup restarts where you are when it is done.", u.done/megabyte, (u.total+megabyte-1)/megabyte)
		}
		fmt.Fprintf(b, "UpdateHead title=%q text=%q icon=\"down.svg\" color=\"#ff5f3d\" tint=\"#ff5f3d26\" { AgentButton text=\"Cancel\" open=\"update-cancel\" }\n", "Updating to "+u.latest.Version[1:], text)
		part := float64(u.done) / float64(max(u.total, 1))
		// a weight of 0 takes its own size: neither part is left with none
		fmt.Fprintf(b, "UpdateProgress done=%.3f left=%.3f\n", max(part, 0.001), max(1-part, 0.001))
	case a.updateOut():
		text, right := "You have "+have+".", `AgentsMain text="Update and restart" open="update-start"`
		switch u.install.kind {
		case installPackaged:
			text, right = "You have "+have+", installed from "+u.install.by+": update it there, then open gockup again.", ""
		case installFixed:
			text, right = "You have "+have+", where gockup cannot write: download the new one and put it in its place.", `AgentsMain text="Download" open="update-page"`
		}
		a.updateHead(b, text, right)
		if u.install.command != "" {
			b.WriteString("Inset left=14 right=14 bottom=14 {\n")
			a.copyBox(b, u.install.command)
			b.WriteString("}\n")
		}
		b.WriteString("HLine\nInset all=14 { Flex axis=vertical spacing=12 align=stretch {\nText text=\"WHAT IS NEW\" size=11 bold=true color=\"#80726a\"\n")
		all := newsOf(u.latest.Notes)
		for _, n := range all[:min(len(all), newsShown)] {
			if n.name == "" {
				fmt.Fprintf(b, "UpdateNews { Text text=%q color=\"#dccfc7\" }\n", n.text)
				continue
			}
			fmt.Fprintf(b, "UpdateNews { Text text=%q color=\"#dccfc7\" Text text=%q size=12 color=\"#9c8d84\" }\n", n.name, n.text)
		}
		b.WriteString("Flex axis=horizontal { Text text=\"All of it on GitHub\" size=12 color=\"#ff9a80\" goto=\"update-page\" }\n} }\n")
	default:
		text, right := "Not looked for a newer one yet.", `AgentButton text="Look now" open="update-look"`
		if !u.looked.IsZero() {
			text = "The latest version. Looked for " + ago(u.looked, time.Now()) + "."
		}
		if u.looking {
			text, right = "Looking for a newer one…", ""
		}
		fmt.Fprintf(b, "UpdateHead title=%q text=%q { %s }\n", "gockup "+have, text, right)
	}
	b.WriteString("}\n")
	if u.failed != "" {
		fmt.Fprintf(b, "Notice text=%q color=%q textColor=%q\n", u.failed, "#2e131b", errColor)
	}
	toggle := "SwitchOn"
	if choice, _ := a.db.Setting(updateLookSetting); choice == "off" {
		toggle = "SwitchOff"
	}
	fmt.Fprintf(b, "Flex axis=horizontal align=center spacing=12 {\nInset weight=1 { SettingsTitle title=\"Look for updates by itself\" text=%q }\n%s open=\"update-auto\"\n}\n",
		"Once a day, when gockup opens. It asks GitHub for the latest release and sends nothing about you.", toggle)
}
