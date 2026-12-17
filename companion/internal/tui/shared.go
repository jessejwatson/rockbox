// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/device"
)

// DB-T08: the companion's settings on the card. While the terminal UI is
// open, on any screen, the cards plugged in are merged with this computer
// every couple of seconds (reading two small files when nothing changed),
// so a change here is on the card before it's unplugged, and a card's
// changes show at once.

// sharedMsg is a look at the cards' settings done.
type sharedMsg struct{ notes []string }

// shareSettings merges with each card plugged in, after a wait.
func shareSettings(env *Env, after time.Duration) tea.Cmd {
	if env.Poll < 0 {
		return nil
	}
	return tea.Tick(after, func(time.Time) tea.Msg { return mergeCards(env) })
}

func mergeCards(env *Env) sharedMsg {
	var msg sharedMsg
	st := &cardsettings.Store{Log: env.logger()}
	for _, c := range device.Detect(env.Roots()) {
		if _, err := os.Stat(config.DevicePath(c.Mount)); err != nil || device.ReadLock(c.Mount) != nil {
			continue // not set up, or a sync has it (and merges itself)
		}
		r, err := st.Merge(c.Mount)
		if err != nil {
			if st.Log != nil && env.shareErr != err.Error() { // once, not at each look
				st.Log.Warn("couldn't merge the card's settings", "mount", c.Mount, "err", err)
			}
			env.shareErr = err.Error()
			continue
		}
		env.shareErr = ""
		if r.Off {
			continue
		}
		msg.notes = append(msg.notes, r.Notes(env.Keys)...)
		if n := st.Notice(); n != "" {
			msg.notes = append(msg.notes, n)
		}
	}
	return msg
}

// shared shows what the cards brought.
func (m *Model) shared(msg sharedMsg) tea.Cmd {
	// not under a form or a question: they're about the server or show at
	// an index. A form's save keeps both changes, and the next look
	// reloads (config.Save, Reload).
	editing := false
	for _, s := range m.stack {
		if c, ok := s.(capturer); ok && c.capturing() {
			editing = true
		}
		if p, ok := s.(*podcasts); ok && p.confirm >= 0 {
			editing = true
		}
	}
	if !editing {
		if _, err := m.env.Cfg.Reload(); err != nil {
			m.fail(err)
		}
	}
	for _, s := range m.stack { // KM-T04: Kids Mode's settings, from another computer
		if k, ok := s.(*kidsScreen); ok {
			k.reload(m)
		}
		if k, ok := s.(*soundsScreen); ok {
			k.reload(m)
		}
	}
	if len(msg.notes) > 0 {
		m.status = strings.Join(msg.notes, "\n")
	}
	return shareSettings(m.env, 2*m.env.Poll)
}
