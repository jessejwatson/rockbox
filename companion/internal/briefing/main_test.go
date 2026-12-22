// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import (
	"os"
	"testing"
)

// TestMain keeps the tests off the real config folder: a briefing made
// with a card saves this computer's copy of its preferences there (BSA-T06's
// SaveCopy), and LearnedComfort reads it (BSA-T07).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "quaver-briefing-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("QUAVER_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
