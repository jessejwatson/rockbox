// SPDX-License-Identifier: GPL-2.0-or-later
package keychain

import "testing"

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
