// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"quaver/internal/config"
	"quaver/internal/device"
)

// ejectCard is device.EjectWith (tests replace it).
var ejectCard = device.EjectWith

// ejectCmd is quaver eject [--device PATH | --card NAME] [--power-off]
// (B1-T72): unmounts the card and ejects it, as a sync does when it's done.
// The player stays on its USB screen and says it's safe to unplug;
// --power-off also powers the drive off (Linux), which the player takes as
// the cable unplugged.
func ejectCmd(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("eject", flag.ContinueOnError)
	devPath := fs.String("device", "", "card mount path")
	cardName := fs.String("card", "", "a card this computer knows, by name or id (quaver cards)")
	powerOff := fs.Bool("power-off", false, "also power the drive off (Linux): the player leaves its USB screen as if unplugged")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mount, err := pickMount(cfg, *devPath, *cardName)
	if err != nil {
		return err
	}
	// not while a sync writes to it
	unlock, err := device.Lock(mount)
	if err != nil {
		if errors.Is(err, device.ErrLocked) {
			return fmt.Errorf("a sync is running on %s: stop it first (quaver sync stop), or let it finish: %w", mount, err)
		}
		return err
	}
	unlock()
	err = ejectCard(mount, device.EjectOptions{PowerOff: *powerOff})
	switch {
	case errors.Is(err, device.ErrNotEjected):
		fmt.Fprintf(w, "Unmounted %s, but couldn't eject it (%v). It's safe to unplug the player.\n", mount, err)
		return nil
	case err != nil:
		return err
	case *powerOff:
		fmt.Fprintf(w, "Ejected and powered off %s. Unplug the player.\n", mount)
	default:
		fmt.Fprintf(w, "Ejected %s. The player says it's safe to unplug.\n", mount)
	}
	return nil
}
