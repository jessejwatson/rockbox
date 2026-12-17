// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"os"
	"path/filepath"
	"testing"

	"quaver/internal/config"
)

// SET-T04: briefing.yaml is only its user's once it has something private.
func TestSavePermissions(t *testing.T) {
	for name, c := range map[string]struct {
		sc    SectionConfig
		vault bool
		was   os.FileMode
		want  os.FileMode
	}{
		"nothing private": {sc: SectionConfig{ID: "n", Kind: KindNews, URL: "https://n.example/rss"}, want: 0o644},
		"calendar":        {sc: SectionConfig{ID: "c", Kind: KindCalendar, Calendars: []string{"https://c.example/x.ics"}}, want: 0o600},
		"instapaper":      {sc: SectionConfig{ID: "i", Kind: KindInstapaper, URL: "https://i.example/rss/1"}, want: 0o600},
		"a token":         {sc: SectionConfig{ID: "u", Kind: KindURL, URL: "https://u.example/x?token=T"}, want: 0o600},
		"a vault":         {sc: SectionConfig{ID: "n", Kind: KindNews, URL: "https://n.example/rss"}, vault: true, want: 0o600},
		"private before":  {sc: SectionConfig{ID: "n", Kind: KindNews, URL: "https://n.example/rss"}, was: 0o600, want: 0o600},
		"open before":     {sc: SectionConfig{ID: "c", Kind: KindCalendar, Calendars: []string{"https://c.example/x.ics"}}, was: 0o644, want: 0o600},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
			if c.vault {
				os.WriteFile(filepath.Join(config.Dir(), "vault.json"), []byte("{}"), 0o600)
			}
			if c.was != 0 {
				os.WriteFile(Path(), []byte("enabled: true\n"), c.was)
			}
			if err := (&Config{Sections: []SectionConfig{c.sc}}).Save(); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Stat(Path()); err != nil || fi.Mode().Perm() != c.want {
				t.Errorf("%v, want %v", fi.Mode().Perm(), c.want)
			}
		})
	}
}
