// SPDX-License-Identifier: GPL-2.0-or-later
package lyrics

import (
	"testing"

	"quaver/internal/subsonic"
)

func TestLRC(t *testing.T) {
	a, b := int64(1500), int64(62250)
	ls := []subsonic.StructuredLyrics{
		{Synced: false, Line: []subsonic.LyricLine{{Value: "plain"}}},
		{Synced: true, Line: []subsonic.LyricLine{{Start: &a, Value: "Hello"}, {Start: &b, Value: "World"}}},
	}
	got := LRC(Pick(ls))
	if got != "[00:01.50]Hello\n[01:02.25]World\n" {
		t.Fatalf("%q", got)
	}
	if LRC(&ls[0]) != "plain\n" || Pick(nil) != nil {
		t.Fatal("unsynced")
	}
}
