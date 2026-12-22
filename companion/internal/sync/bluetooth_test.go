// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B-T12: the player's Bluetooth files (/.quaver/bluetooth/: the pairing
// keys Bluedroid stores, bt_config.conf.*, and the remembered devices) are
// the player's alone. A sync never reads, moves, rewrites or removes them,
// and never copies them anywhere else on the card.
func TestSyncLeavesBluetoothAlone(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.card, ".quaver", "bluetooth")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"bt_config.conf.0":   []byte("[10:94:bb:01:02:03]\nLinkKey = 00112233445566778899aabbccddeeff\n"),
		"bt_config.conf.tmp": []byte("partial"),
		"devices.txt":        []byte("v1\n10:94:bb:01:02:03|a2dp,|1|1797906085|AirPods Pro\n"),
		"log.txt":            []byte("bt: on\n"),
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.mustSync()
	e.mustSync() // and an incremental one

	for n, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s changed by a sync: %q, %v", n, got, err)
		}
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != len(files) {
		t.Errorf("bluetooth folder has %d entries after a sync, want %d", len(ents), len(files))
	}
	// the key appears nowhere else on the card
	filepath.Walk(e.card, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || strings.HasPrefix(p, dir+string(filepath.Separator)) {
			return nil
		}
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("00112233445566778899aabbccddeeff")) {
			t.Errorf("a pairing key was copied to %s", p)
		}
		return nil
	})
}
