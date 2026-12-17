// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// PreviewFor is how long a preview plays.
const PreviewFor = 10 * time.Second

// player is the program that plays path on this computer, with its
// arguments; nil for none. aplay takes anything that isn't a WAV for
// samples, and plays it as a roar.
func player(goos, path string, look func(string) (string, error)) []string {
	cands := [][]string{{"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet"}, {"paplay"}, {"pw-play"}}
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		cands = append(cands, []string{"aplay", "-q"})
	}
	if goos == "darwin" {
		cands = append([][]string{{"afplay"}}, cands...)
	}
	for _, c := range cands {
		if p, err := look(c[0]); err == nil {
			return append(append([]string{p}, c[1:]...), path)
		}
	}
	return nil
}

// Play plays the start of a sound on this computer, for up to PreviewFor.
func Play(ctx context.Context, path string) error {
	c := player(runtime.GOOS, path, exec.LookPath)
	if c == nil {
		return errors.New("no audio player found on this computer (afplay, ffplay, paplay or pw-play)")
	}
	short, cancel := context.WithTimeout(ctx, PreviewFor)
	defer cancel()
	err := exec.CommandContext(short, c[0], c[1:]...).Run()
	if short.Err() != nil { // the end of the preview
		return ctx.Err()
	}
	if err != nil {
		return errors.New(filepath.Base(c[0]) + " couldn't play it: " + err.Error())
	}
	return nil
}
