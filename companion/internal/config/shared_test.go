// SPDX-License-Identifier: GPL-2.0-or-later

package config

import (
	"reflect"
	"testing"
)

// DB-T08: two programs with config.yaml loaded save different changes:
// neither undoes the other's.
func TestSaveKeepsOthersChanges(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	load := func() *Config {
		t.Helper()
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	save := func(c *Config) {
		t.Helper()
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	titles := func(c *Config) (out []string) {
		for _, s := range c.Podcasts.Subscriptions {
			out = append(out, s.Title)
		}
		return out
	}
	first := load()
	first.Podcasts.Subscribe("A", "https://p.example/a")
	first.Podcasts.Subscribe("B", "https://p.example/b")
	first.Servers = []Server{{Name: "S", URL: "https://s.example", Username: "u"}}
	save(first)

	ui, cli := load(), load()
	cli.Podcasts.Unsubscribe("A")
	cli.Podcasts.Subscribe("C", "https://p.example/c")
	cli.Channel = ChannelBeta
	save(cli)
	ui.Podcasts.Subscribe("D", "https://p.example/d")
	ui.Servers[0].Name = "Renamed"
	ui.Agent.Notify = false
	save(ui)
	for _, c := range []*Config{ui, load()} { // what was saved is what it has
		if got := titles(c); !reflect.DeepEqual(got, []string{"B", "C", "D"}) {
			t.Errorf("shows %v", got)
		}
		if c.Channel != ChannelBeta || c.Agent.Notify || c.Servers[0].Name != "Renamed" {
			t.Errorf("%+v", c)
		}
	}

	// Reload keeps what isn't saved yet
	cli = load()
	cli.Podcasts.Cache = true
	save(cli)
	ui.Podcasts.Unsubscribe("D")
	if ch, err := ui.Reload(); !ch || err != nil {
		t.Fatal(ch, err)
	}
	if ch, _ := ui.Reload(); ch {
		t.Error("reloaded twice")
	}
	if !ui.Podcasts.Cache || !reflect.DeepEqual(titles(ui), []string{"B", "C"}) {
		t.Errorf("%+v", ui.Podcasts)
	}
	save(ui)
	if got := titles(load()); !reflect.DeepEqual(got, []string{"B", "C"}) {
		t.Errorf("saved %v", got)
	}
}
