// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/vault"
)

// quaver vault (SET-T01): the encrypted file on the card that passwords and
// private links travel in.

// envVaultPassphraseFile names a file with the passphrase, for a computer
// without a terminal. A passphrase is never an argument: those show in ps
// and in the shell's history.
const envVaultPassphraseFile = "QUAVER_VAULT_PASSPHRASE_FILE"

const vaultUsage = `quaver vault: passwords and private links, encrypted on the card

Your other settings travel on the card for anyone who has it to read. What's
secret (server passwords, API keys, calendar and Instapaper links, feeds with
a login) travels only in a vault: one encrypted file, opened with a passphrase
you type once on each computer.

  quaver vault [status]           whether the card has one, and what's in it
  quaver vault create             make one, with what this computer has
  quaver vault unlock             use the card's vault on this computer
  quaver vault change-passphrase  your other computers then need the new one
  quaver vault reset [--yes]      forgot it: replace the vault with a new one
                                  that has what this computer has
  quaver vault repair             write a damaged vault again, under the same
                                  passphrase, from what this computer has
  quaver vault remove-server NAME [--yes]
                                  remove a server and its password from the card
                                  and from all your computers (NAME or its URL)

Signing out of a server in quaver affects only that computer. remove-server is
for one you no longer use anywhere.

All take --device PATH or --card NAME. The passphrase is asked for; without a
terminal it's a line on standard input, or in the file that
QUAVER_VAULT_PASSPHRASE_FILE names. create, change-passphrase and reset take
--generate to make one of random words and print it.
`

// vaultIn is where the passphrase is read (tests replace it).
var vaultIn io.Reader = os.Stdin

func vaultCmd(w io.Writer, args []string) error {
	devPath, cardName, args, err := splitDevice(args)
	if err != nil {
		return err
	}
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	if sub == "help" || sub == "-h" || sub == "--help" {
		fmt.Fprint(w, vaultUsage)
		return nil
	}
	generate, yes, server := false, false, ""
	for _, a := range args {
		switch {
		case (a == "--generate" || a == "-generate") && (sub == "create" || sub == "change-passphrase" || sub == "reset"):
			generate = true
		case (a == "--yes" || a == "-yes") && (sub == "reset" || sub == "remove-server"):
			yes = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("quaver vault %s has no option %s (quaver vault help)", sub, a)
		case sub == "remove-server" && server == "":
			server = a
		case sub == "remove-server":
			return errors.New("name one server (in quotes if its name has spaces)")
		default: // not repeated: it may be the passphrase
			return fmt.Errorf("quaver vault %s takes no argument: the passphrase is asked for (quaver vault help)", sub)
		}
	}
	switch sub {
	case "status", "create", "unlock", "change-passphrase", "reset", "repair":
	case "remove-server":
		if server == "" {
			return errors.New("usage: quaver vault remove-server NAME [--yes]")
		}
	default:
		return fmt.Errorf("unknown command %q (quaver vault help)", "vault "+sub)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, card, err := pickCard(cfg, devPath, cardName)
	if err != nil {
		return err
	}
	if mount == "" {
		return fmt.Errorf("%s isn't plugged in: its vault is on the card", card.Name)
	}
	name := deviceName(mount)
	st := &cardsettings.Store{}
	s, err := st.VaultStatus(mount)
	if err != nil {
		return err
	}
	if sub == "status" {
		printVault(w, s, name)
		return nil
	}
	if !cfg.SyncSettingsOn() {
		return cardsettings.ErrVaultNotOn
	}
	if sub == "remove-server" {
		return removeServer(w, st, s, mount, name, server, yes)
	}
	// before anything is typed
	switch {
	case s.State == vault.Newer:
		return vault.ErrNewer
	case sub == "create" && s.State != vault.None:
		return fmt.Errorf("%w (quaver vault status)", cardsettings.ErrVaultExists)
	case sub == "create" && s.Here:
		return cardsettings.ErrVaultHere
	case sub != "create" && s.State == vault.None:
		return fmt.Errorf("%w yet: quaver vault create", vault.ErrNone)
	case sub == "unlock" && s.State == vault.Open:
		fmt.Fprintf(w, "%s's vault is open on this computer already.\n", name)
		return nil
	case sub == "unlock" && s.State == vault.Damaged:
		return fmt.Errorf("%w: quaver vault repair, on a computer that had it open", vault.ErrDamaged)
	case sub == "change-passphrase" && s.State == vault.Locked:
		return fmt.Errorf("%w: quaver vault unlock first, or quaver vault reset if the passphrase is forgotten", vault.ErrLocked)
	case sub == "change-passphrase" && s.State == vault.Damaged:
		return fmt.Errorf("%w: quaver vault repair first", vault.ErrDamaged)
	}

	p := &passphrases{w: w, r: bufio.NewReader(vaultIn)}
	if f, ok := vaultIn.(*os.File); ok && term.IsTerminal(f.Fd()) {
		p.tty = f
	}
	if sub == "reset" && !yes {
		fmt.Fprintf(w, "This replaces %s's vault with one that has only what this computer has. Anything only another computer\n"+
			"put in it is gone from the card, and the others need the new passphrase.\n", name)
		if p.tty == nil {
			return errors.New("not reset: run it in a terminal to be asked, or add --yes")
		}
		fmt.Fprint(w, "Replace it? [y/N] ")
		a, _ := p.r.ReadString('\n')
		if a = strings.ToLower(strings.TrimSpace(a)); a != "y" && a != "yes" {
			fmt.Fprintln(w, "Nothing changed.")
			return nil
		}
	}
	var pass string
	switch sub {
	case "repair":
	case "unlock":
		pass, err = p.read("The vault's passphrase: ")
	default:
		pass, err = p.choose(generate)
	}
	if err != nil {
		return err
	}
	var r *cardsettings.Report
	var done string
	switch sub {
	case "create":
		r, err = st.CreateVault(mount, pass)
		done = "Passwords, private links and this computer's own settings now travel on " + name + ", encrypted. On each other computer, with the card plugged in: quaver vault unlock\n" +
			"If you forget the passphrase, nobody can open the vault. Your computers keep what they have."
	case "unlock":
		r, err = st.UnlockVault(mount, pass)
		done = name + "'s vault is open on this computer, from now on."
	case "change-passphrase":
		r, err = st.ChangeVaultPassphrase(mount, pass)
		done = "The passphrase is changed. Your other computers are locked out until each is given it: quaver vault unlock"
	case "reset":
		r, err = st.ResetVault(mount, pass)
		done = name + " has a new vault, with what this computer has. On each other computer: quaver vault unlock"
	case "repair":
		r, err = st.RepairVault(mount)
		done = name + "'s vault is written again. The passphrase is the same."
	}
	switch {
	case errors.Is(err, vault.ErrPassphrase):
		return errors.New("wrong passphrase: nothing changed (if you're sure it's right, the file may have been altered)")
	case errors.Is(err, vault.ErrNoKey):
		return errors.New("this computer never had this vault open: run quaver vault repair on one that did, or quaver vault reset")
	case err != nil:
		return err
	}
	fmt.Fprintln(w, done)
	if keychain.Default.TakeNotice() != "" {
		fmt.Fprintf(w, "No system keyring: the vault's key is stored in %s, readable only by you.\n", keychain.FilePath())
	}
	printNotes(w, r)
	return nil
}

// removeServer is quaver vault remove-server (SET-T04).
func removeServer(w io.Writer, st *cardsettings.Store, s *cardsettings.VaultStatus, mount, card, name string, yes bool) error {
	why := ""
	switch s.State {
	case vault.None:
		why = card + " has no vault, and the other computers only believe a removal that's in one. Remove it on each computer, in Servers"
	case vault.Locked:
		why = card + "'s vault is locked on this computer. Unlock it first (quaver vault unlock), or do this on a computer that has it open"
	case vault.Damaged:
		why = card + "'s vault is damaged: quaver vault repair first"
	case vault.Newer:
		why = card + "'s vault is from a newer quaver: upgrade this one first"
	}
	if why != "" {
		return errors.New("a server can't be removed everywhere from here: " + why)
	}
	all, err := st.Servers(mount)
	if err != nil {
		return err
	}
	var found []config.Server
	for _, x := range all {
		if strings.EqualFold(x.Name, name) || config.SameFeed(x.URL, name) {
			found = append(found, x)
		}
	}
	show := func(x config.Server) string {
		return fmt.Sprintf("%s (%s at %s)", x.Name, x.Username, config.HideLogin(x.URL))
	}
	switch len(found) {
	case 0:
		var names []string
		for _, x := range all {
			names = append(names, show(x))
		}
		if len(names) == 0 {
			return cardsettings.ErrNoServer
		}
		return fmt.Errorf("%w. There's %s", cardsettings.ErrNoServer, strings.Join(names, ", "))
	case 1:
	default:
		var names []string
		for _, x := range found {
			names = append(names, show(x))
		}
		return fmt.Errorf("several servers match: %s. Give the URL, or rename one first", strings.Join(names, ", "))
	}
	sv := found[0]
	if !yes {
		fmt.Fprintf(w, "This removes %s and its password from %s and this computer, and from each of your other computers\n"+
			"when it next sees the card. Music already on a card stays until its next sync with another server.\n", show(sv), card)
		f, ok := vaultIn.(*os.File)
		if !ok || !term.IsTerminal(f.Fd()) {
			return errors.New("not removed: run it in a terminal to be asked, or add --yes")
		}
		fmt.Fprint(w, "Remove it everywhere? [y/N] ")
		a, _ := bufio.NewReader(f).ReadString('\n')
		if a = strings.ToLower(strings.TrimSpace(a)); a != "y" && a != "yes" {
			fmt.Fprintln(w, "Nothing changed.")
			return nil
		}
	}
	if _, err := st.RemoveServerEverywhere(mount, sv); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s is removed from %s and this computer. Your other computers drop it, with its password, when they next see the card with its vault open.\n", show(sv), card)
	if d, err := config.LoadDevice(mount); err == nil && config.SameFeed(d.Server, sv.URL) && d.Username == sv.Username {
		fmt.Fprintf(w, "%s syncs from this server: choose another in its Device settings before its next sync.\n", card)
	}
	return nil
}

func printVault(w io.Writer, s *cardsettings.VaultStatus, name string) {
	switch s.State {
	case vault.None:
		fmt.Fprintf(w, "%s has no vault: passwords and private links stay on each computer.\n", name)
		if s.Here {
			fmt.Fprintln(w, "This computer has one: the next sync puts it on this card.")
		} else {
			fmt.Fprintln(w, "To have them travel, encrypted: quaver vault create")
		}
	case vault.Locked:
		fmt.Fprintf(w, "%s has a vault, locked on this computer.\n", name)
		switch {
		case s.Changed:
			fmt.Fprintln(w, "Its passphrase was changed on another computer. Give this one the new passphrase: quaver vault unlock")
		case s.Other:
			fmt.Fprintln(w, "It isn't the vault this computer knows. To merge the two: quaver vault unlock, with this card's passphrase.")
		default:
			fmt.Fprintln(w, "To use it here: quaver vault unlock")
		}
	case vault.Open:
		fmt.Fprintf(w, "%s has a vault, open on this computer. In it:\n", name)
		for _, x := range s.Items {
			fmt.Fprintln(w, "  "+x)
		}
		if len(s.Items) == 0 {
			fmt.Fprintln(w, "  nothing yet")
		}
	case vault.Damaged:
		fmt.Fprintf(w, "%s's vault is damaged. To write it again, on a computer that had it open: quaver vault repair\n", name)
	case vault.Newer:
		fmt.Fprintf(w, "%s's vault is from a newer quaver: upgrade this one to use it.\n", name)
	}
	if len(s.LeftOff) > 0 {
		fmt.Fprintln(w, "Not on the card:")
		for _, x := range s.LeftOff {
			fmt.Fprintf(w, "  %s: %s\n", x.Name, x.Why)
		}
		fmt.Fprintln(w, cardsettings.LeftOffFix(s.State))
	}
}

// passphrases asks for them.
type passphrases struct {
	w   io.Writer
	r   *bufio.Reader
	tty *os.File // nil: there's no terminal
}

func (p *passphrases) read(prompt string) (string, error) {
	if path := os.Getenv(envVaultPassphraseFile); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", envVaultPassphraseFile, err)
		}
		return given(string(b))
	}
	fmt.Fprint(p.w, prompt)
	defer fmt.Fprintln(p.w)
	if p.tty != nil {
		b, err := term.ReadPassword(p.tty.Fd())
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil // "": for choose
	}
	l, err := p.r.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return given(l)
}

func given(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", errors.New("no passphrase: nothing changed")
	}
	return s, nil
}

// choose asks for a new passphrase, twice at a terminal, where an empty one
// asks for a generated one.
func (p *passphrases) choose(generate bool) (string, error) {
	made := func() string {
		s := vault.Generate()
		fmt.Fprintf(p.w, "The passphrase: %s\nWrite it down or keep it in a password manager: it isn't shown again.\n", s)
		return s
	}
	if generate {
		return made(), nil
	}
	asked := p.tty != nil && os.Getenv(envVaultPassphraseFile) == ""
	prompt := "A passphrase for the vault: "
	if asked {
		prompt = fmt.Sprintf("A passphrase for the vault, at least %d characters (Enter to have one made): ", vault.MinPassphrase)
	}
	s, err := p.read(prompt)
	if err != nil {
		return "", err
	}
	if asked && s == "" {
		return made(), nil
	}
	if err := vault.CheckPassphrase(s); err != nil {
		return "", fmt.Errorf("%w, or have one made with --generate", err)
	}
	if asked {
		again, err := p.read("The same passphrase again: ")
		if err != nil {
			return "", err
		}
		if again != s {
			return "", errors.New("the passphrases differ: nothing changed")
		}
	}
	return s, nil
}
