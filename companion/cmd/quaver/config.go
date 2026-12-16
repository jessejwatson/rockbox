// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
)

// quaver config (B1-T21): the companion's own options on this computer
// (config.yaml), as the TUI's Updates screen and the agent's settings use.

const configUsage = `Usage: quaver config [list | get NAME | set NAME VALUE]

  auto_update_firmware on|off  install a newer firmware from the channel
                               before each sync (default off)
  channel stable|beta          the firmware update channel
  auto_sync on|off             the agent syncs a card when it's plugged in
  notify on|off                desktop notifications when a sync ends
  update_check on|off          say when a newer quaver is available (default on;
                               QUAVER_NO_UPDATE_CHECK=1 also turns it off)
  podcasts.cache on|off        the agent downloads new podcast episodes to this
                               computer in the background, so syncs copy them
                               (default off; quaver podcast help)
  sync_settings_to_card on|off these settings travel on the card to your other
                               computers (default on; quaver settings status)
  sync_about_to_card on|off    the briefing's About me travels with them
                               (default on: anyone with the card can read it)

The agent reads the options at each sync.
`

// option is one companion option: how to show and set it.
type option struct {
	name string
	get  func(c *config.Config) string
	set  func(c *config.Config, v string) error
}

func boolOption(name string, field func(c *config.Config) *bool) option {
	return option{
		name: name,
		get:  func(c *config.Config) string { return onOff(*field(c)) },
		set: func(c *config.Config, v string) error {
			switch strings.ToLower(v) {
			case "on", "true", "yes", "1":
				*field(c) = true
			case "off", "false", "no", "0":
				*field(c) = false
			default:
				return fmt.Errorf("%s is on or off, not %q", name, v)
			}
			return nil
		},
	}
}

var options = []option{
	boolOption("auto_update_firmware", func(c *config.Config) *bool { return &c.AutoUpdateFirmware }),
	{
		name: "channel",
		get:  func(c *config.Config) string { return c.EffectiveChannel() + " (" + c.ChannelSource() + ")" },
		set: func(c *config.Config, v string) error {
			switch v = strings.ToLower(v); v {
			case config.ChannelStable, config.ChannelBeta:
				c.Channel = v
				return nil
			}
			return fmt.Errorf("channel is stable or beta, not %q", v)
		},
	},
	boolOption("auto_sync", func(c *config.Config) *bool { return &c.Agent.AutoSync }),
	boolOption("podcasts.cache", func(c *config.Config) *bool { return &c.Podcasts.Cache }), // B1-T39
	boolOption("notify", func(c *config.Config) *bool { return &c.Agent.Notify }),
	onOption("update_check", (*config.Config).UpdateCheckOn, func(c *config.Config) **bool { return &c.UpdateCheck }),
	// DB-T08
	onOption("sync_settings_to_card", (*config.Config).SyncSettingsOn, func(c *config.Config) **bool { return &c.SyncSettings }),
	onOption("sync_about_to_card", (*config.Config).SyncAboutOn, func(c *config.Config) **bool { return &c.SyncAbout }),
}

// onOption is an option that's on unless the file says off.
func onOption(name string, get func(*config.Config) bool, field func(*config.Config) **bool) option {
	return option{
		name: name,
		get:  func(c *config.Config) string { return onOff(get(c)) },
		set: func(c *config.Config, v string) error {
			var on bool
			if err := boolOption(name, func(*config.Config) *bool { return &on }).set(c, v); err != nil {
				return err
			}
			if on {
				*field(c) = nil // the default
			} else {
				*field(c) = &on
			}
			return nil
		},
	}
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func findOption(name string) (option, error) {
	for _, o := range options {
		if o.name == strings.ToLower(name) {
			return o, nil
		}
	}
	return option{}, fmt.Errorf("unknown option %q\n\n%s", name, configUsage)
}

func configCmd(args []string) error { return configRun(os.Stdout, args) }

func configRun(w io.Writer, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cmd := "list"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "list", "ls":
		for _, o := range options {
			fmt.Fprintf(w, "%-21s %s\n", o.name, o.get(cfg))
		}
		fmt.Fprintf(w, "(%s)\n", config.Path())
		return nil
	case "get":
		if len(args) != 1 {
			return errors.New(configUsage)
		}
		o, err := findOption(args[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(w, o.get(cfg))
		return nil
	case "set":
		if len(args) != 2 {
			return errors.New(configUsage)
		}
		o, err := findOption(args[0])
		if err != nil {
			return err
		}
		if err := o.set(cfg, args[1]); err != nil {
			return err
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s: %s\n", o.name, o.get(cfg))
		if o.name == "auto_update_firmware" && cfg.AutoUpdateFirmware {
			fmt.Fprintf(w, "Each sync first installs a newer %s firmware, if there's one (the feed is checked at most once an hour).\n",
				cfg.EffectiveChannel())
		}
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(w, configUsage)
		return nil
	}
	return fmt.Errorf("unknown config command %q\n\n%s", cmd, configUsage)
}

// printFirmwareAuto is quaver sync status's line about automatic firmware
// updates (B1-T21): on or off, and the last feed check. The feed is asked
// at every sync; after a failed check, not again for firmware.RetryAfter
// (B1-T24).
func printFirmwareAuto(w io.Writer, cfg *config.Config, now time.Time) {
	if !cfg.AutoUpdateFirmware {
		fmt.Fprintln(w, "Firmware auto-update: off (turn on: quaver config set auto_update_firmware on)")
		return
	}
	line := "Firmware auto-update: on, " + cfg.EffectiveChannel() + " channel"
	if checked, latest, errText, ok := firmware.LastCheck(); ok {
		at := checked.Local().Format("2 Jan 15:04")
		switch {
		case errText != "":
			line += "; the last check (" + at + ") failed: " + errText
			if next := checked.Add(firmware.RetryAfter); now.Before(next) {
				line += "; asks again at a sync from " + next.Local().Format("15:04")
			}
		case latest != "":
			line += "; newest " + latest + " (checked " + at + ")"
		}
		line += "; checked at every sync"
	}
	fmt.Fprintln(w, line)
}
