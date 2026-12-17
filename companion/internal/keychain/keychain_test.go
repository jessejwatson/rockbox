// SPDX-License-Identifier: GPL-2.0-or-later
package keychain

import (
	"os"
	"testing"
)

func TestMemoryAndEncoding(t *testing.T) {
	var s Store = &Memory{}
	acc := Account("jesse", "https://m.example/")
	if acc != "jesse@https://m.example" {
		t.Fatal(acc)
	}
	if _, err := s.Get(acc); err != ErrNotFound {
		t.Fatal(err)
	}
	s.Set(acc, Secret{Kind: KindAPIKey, Value: "a:b"})
	got, _ := s.Get(acc)
	if got.Kind != KindAPIKey || got.Value != "a:b" {
		t.Fatalf("%+v", got)
	}
	if decode("plain").Kind != KindPassword {
		t.Fatal("legacy decode")
	}
	s.Delete(acc)
	if _, err := s.Get(acc); err != ErrNotFound {
		t.Fatal("not deleted")
	}
}

// TestMain keeps the tests out of the user's config folder.
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "quaver-keychain-test")
	os.Setenv("QUAVER_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
