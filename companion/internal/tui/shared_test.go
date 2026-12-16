// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"strings"
	"testing"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
)

// DB-T08: a card plugged in brings another computer's settings, live, on
// any screen; what's changed here goes to the card without a sync.
func TestCardSettingsLive(t *testing.T) {
	f := newFixture(t)
	here := t.TempDir()
	other := t.TempDir()
	on := func(dir string, fn func(*config.Config)) {
		t.Helper()
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		defer t.Setenv("QUAVER_CONFIG_DIR", here)
		c, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		if fn != nil {
			fn(c)
			if err := c.Save(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := (&cardsettings.Store{}).Merge(f.card); err != nil {
			t.Fatal(err)
		}
	}
	on(other, func(c *config.Config) {
		c.Podcasts.Subscribe("History", "https://p.example/h")
		c.Podcasts.Subscribe("Other", "https://p.example/o")
		c.Servers = []config.Server{{Name: "Work", URL: "https://work.example", Username: "jesse"}}
	})

	t.Setenv("QUAVER_CONFIG_DIR", here)
	var err error
	if f.env.Cfg, err = config.Load(); err != nil {
		t.Fatal(err)
	}
	f.env.SaveCfg = nil
	m := New(f.env)
	m.push(newPodcasts(m))
	look := func() { drive(t, m, m.shared(mergeCards(f.env))) }
	look()
	v := m.View()
	for _, want := range []string{"History", "password for server Work", "travel on the card"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in:\n%s", want, v)
		}
	}

	// a question about the show at an index isn't moved to another show
	press(t, m, "down", "d")
	if !strings.Contains(m.View(), "Unsubscribe from History?") {
		t.Fatalf("no question:\n%s", m.View())
	}
	on(other, func(c *config.Config) { c.Podcasts.Unsubscribe("History") })
	look()
	if !strings.Contains(m.View(), "Unsubscribe from History?") {
		t.Errorf("the list changed under the question:\n%s", m.View())
	}
	press(t, m, "n")
	look()
	if v := m.View(); strings.Contains(v, "History ·") || !strings.Contains(v, "Other") {
		t.Errorf("not live:\n%s", v)
	}

	// and from here to the other computer
	press(t, m, " ") // a show: nothing
	press(t, m, "c") // pre-download on
	look()
	on(other, nil)
	t.Setenv("QUAVER_CONFIG_DIR", other)
	if c, _ := config.Load(); !c.Podcasts.Cache {
		t.Error("the change here didn't reach the other computer")
	}
}
