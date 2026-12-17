// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"quaver/internal/briefing"
	"quaver/internal/briefing/voice"
	"quaver/internal/keychain"
)

// quaver briefing voice cloud (DB-T13): a cloud voice (Azure's or
// Google's) is allowed on this computer: the user agrees to the script
// being sent to the provider (voice: cloud_consent, which stays on this
// computer), and gives the key (kept in the keychain, never in
// briefing.yaml). From a script (a server), --yes agrees, and the key is
// read from the input: quaver briefing voice cloud azure --region
// australiaeast --yes < keyfile.
func voiceCloud(w io.Writer, cfg *briefing.Config, cur voice.Config, args []string) error {
	provider := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		provider, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("voice cloud", flag.ContinueOnError)
	fs.SetOutput(w)
	region := fs.String("region", cur.Region, "Azure: the Speech resource's region, e.g. australiaeast")
	yes := fs.Bool("yes", false, "agree to the script being sent, without asking")
	off := fs.Bool("off", false, "no cloud voice here: withdraw the agreement and forget the key")
	newKey := fs.Bool("key", false, "give the key again")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !voice.IsCloud(provider) || fs.NArg() > 0 {
		return errors.New("usage: quaver briefing voice cloud azure|google [--region REGION] [--yes] [--key] [--off]")
	}
	name := voice.ProviderName(provider)
	if *off {
		cur.Consent = false
		if err := briefingSecrets.Delete(voice.KeyAccount(provider)); err != nil && !errors.Is(err, keychain.ErrNotFound) {
			return err
		}
		if err := voice.SetConfig(&cfg.Voice, cur); err != nil {
			return err
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Fprintf(w, "The %s voice is off on this computer: its key is forgotten.\n", name)
		if cur.EngineName() == provider {
			fmt.Fprintln(w, "The briefing is spoken by the local voice (quaver briefing voice set ENGINE ID to choose it).")
		}
		return nil
	}
	if provider == voice.Azure && strings.TrimSpace(*region) == "" {
		return errors.New("the Azure voice needs --region: the Speech resource's region (its Keys and Endpoint page), e.g. australiaeast")
	}
	in := bufio.NewReader(briefingIn)
	f, tty := briefingIn.(*os.File)
	tty = tty && term.IsTerminal(f.Fd())

	fmt.Fprintln(w, voice.CloudNotice(provider))
	if !*yes {
		if !tty {
			return errors.New("not agreed: run it in a terminal to be asked, or add --yes")
		}
		fmt.Fprintf(w, "Send the briefing's script to %s? [y/N] ", strings.TrimPrefix(name, "Microsoft "))
		a, _ := in.ReadString('\n')
		if a = strings.ToLower(strings.TrimSpace(a)); a != "y" && a != "yes" {
			fmt.Fprintln(w, "Not agreed: nothing changed.")
			return nil
		}
	}

	acc := voice.KeyAccount(provider)
	_, err := briefingSecrets.Stored(acc)
	have := err == nil
	if !have || *newKey {
		fmt.Fprintf(w, "The %s key (kept in the keychain): ", name)
		var k string
		if tty {
			b, err := term.ReadPassword(f.Fd())
			if err != nil {
				return err
			}
			k = string(b)
		} else if k, err = in.ReadString('\n'); err != nil && err != io.EOF {
			return err
		}
		fmt.Fprintln(w)
		if k = strings.TrimSpace(k); k == "" {
			return errors.New("no key: nothing changed")
		}
		if err := briefingSecrets.Set(acc, keychain.Secret{Kind: keychain.KindAPIKey, Value: k}); err != nil {
			return err
		}
		if briefingSecrets == briefing.SecretStore(keychain.Default) && keychain.Default.TakeNotice() != "" {
			fmt.Fprintf(w, "No system keyring: the key is stored in %s, readable only by you.\n", keychain.FilePath())
		}
	}
	cur.Consent = true
	if provider == voice.Azure {
		cur.Region = strings.TrimSpace(*region)
	}
	if err := voice.SetConfig(&cfg.Voice, cur); err != nil {
		return err
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(w, "The %s voice may speak on this computer.\n", name)
	if cur.EngineName() != provider {
		fmt.Fprintf(w, "To use it: quaver briefing voice set %s %s (quaver briefing voices --engine %s --accent en-AU lists them)\n",
			provider, voice.NewCloud(provider, nil, "").DefaultVoice(), provider)
	}
	return nil
}
