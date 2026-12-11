// SPDX-License-Identifier: GPL-2.0-or-later
package art

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"quaver/internal/fakesub"
)

func TestProgressiveToBaseline(t *testing.T) {
	in := fakesub.Progressive()
	if !IsProgressive(in) {
		t.Fatal("fixture is not progressive")
	}
	s := fakesub.New()
	defer s.Close()
	dest := filepath.Join(t.TempDir(), "cover.jpg")
	if err := Fetch(context.Background(), s.Client(), "al-x", 32, dest); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(dest)
	if IsProgressive(out) {
		t.Fatal("output is progressive")
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("bad output %v %v", err, img.Bounds())
	}
}
