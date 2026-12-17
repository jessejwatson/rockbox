// SPDX-License-Identifier: GPL-2.0-or-later
package config

import "testing"

// The sounds' folder is saved onto what another program saved meanwhile,
// and read in by one that has the config loaded (SFS-T02).
func TestSoundsFolderIsShared(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	if err := Defaults().Save(); err != nil {
		t.Fatal(err)
	}
	a, _ := Load()
	b, _ := Load()
	a.Sounds.ExtraDir = "/home/me/Sounds"
	b.Agent.Notify = !b.Agent.Notify
	for _, c := range []*Config{a, b} {
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := a.Reload(); err != nil || !changed || a.Agent.Notify != b.Agent.Notify || a.Sounds.ExtraDir != "/home/me/Sounds" {
		t.Errorf("a: %v %v %+v", changed, err, a)
	}
	if b.Sounds.ExtraDir != "/home/me/Sounds" {
		t.Errorf("b has %q", b.Sounds.ExtraDir)
	}
}
