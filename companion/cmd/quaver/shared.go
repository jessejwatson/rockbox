// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/vault"
)

// The companion's settings on the card (DB-T08).

// mergeSettings merges this computer's settings with the card's. A problem
// with them never stops a sync: it goes to the log.
func mergeSettings(mount string, log *slog.Logger) *cardsettings.Report {
	r, err := (&cardsettings.Store{Log: log}).Merge(mount)
	if err != nil {
		log.Warn("couldn't merge the card's settings", "mount", mount, "err", err)
	}
	if r != nil && r.Vault != vault.None && r.Vault != vault.Open { // nobody is asked for a passphrase during a sync
		log.Info("the card's vault isn't open here: passwords, private links and this computer's own settings were left out", "mount", mount, "vault", r.Vault.String())
	}
	return r
}

func printNotes(w io.Writer, r *cardsettings.Report) {
	for _, n := range r.Notes(keychain.Default) {
		fmt.Fprintln(w, n)
	}
}

// sharedSettings is quaver settings status|pull|push.
func sharedSettings(w io.Writer, cfg *config.Config, mount, sub string, args []string) error {
	fs := flag.NewFlagSet("settings "+sub, flag.ContinueOnError)
	noAbout := false
	if sub == "push" {
		fs.BoolVar(&noAbout, "no-about", false, "keep the briefing's About me on this computer, from now on")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("usage: quaver settings %s", sub)
	}
	st := &cardsettings.Store{}
	if sub == "status" {
		s, err := st.Status(mount)
		if err != nil {
			return err
		}
		printShared(w, s, deviceName(mount))
		return nil
	}
	if !cfg.SyncSettingsOn() {
		return fmt.Errorf("settings don't travel on the card: turn them on with quaver config set sync_settings_to_card on")
	}
	if noAbout && cfg.SyncAboutOn() {
		off := false
		cfg.SyncAbout = &off
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	do, changed := st.Push, "Changed on the card: "
	if sub == "pull" {
		do, changed = st.Pull, "Changed here: "
	}
	r, err := do(mount)
	if err != nil {
		return err
	}
	l := r.Sent
	if sub == "pull" {
		l = r.Received
	}
	if len(l) == 0 {
		fmt.Fprintln(w, "Nothing to change: the card and this computer have the same settings.")
	}
	for _, x := range l {
		fmt.Fprintln(w, changed+x)
	}
	if sub == "pull" {
		r.Received = nil // listed above
		printNotes(w, r)
	}
	return nil
}

func printShared(w io.Writer, s *cardsettings.Status, name string) {
	if !s.On {
		fmt.Fprintln(w, "Settings don't travel on the card (quaver config set sync_settings_to_card on).")
	}
	if s.NoFile {
		fmt.Fprintf(w, "%s has no settings on it yet: the next sync writes %d.\n", name, s.Here)
	} else {
		fmt.Fprintf(w, "%s has %d settings, this computer %d.\n", name, s.OnCard, s.Here)
	}
	if !s.About {
		fmt.Fprintln(w, "About me stays on this computer (sync_about_to_card is off).")
	}
	for _, d := range s.Differ {
		side := "newer here"
		if d.CardNewer {
			side = "newer on the card"
		}
		fmt.Fprintf(w, "  %s: %s (changed %s on %s)\n", d.Label, side, d.At.Local().Format("2 Jan 15:04"), or(d.By, "another computer"))
	}
	if len(s.Differ) == 0 && !s.NoFile {
		fmt.Fprintln(w, "They're the same.")
	}
	if s.Last.At.IsZero() {
		fmt.Fprintln(w, "Never merged with this computer.")
		return
	}
	fmt.Fprintf(w, "Last merged %s.\n", s.Last.At.Local().Format("2 Jan 15:04"))
	for _, x := range s.Last.Received {
		fmt.Fprintln(w, "  from the card: "+x)
	}
	for _, x := range s.Last.Sent {
		fmt.Fprintln(w, "  to the card: "+x)
	}
}
