// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"fmt"

	"quaver/internal/firmware"
)

// B1-T21: with auto_update_firmware on, the firmware is updated before the
// sync plans (Deps.UpdateFirmware: firmware.Auto.Run). It never stops the
// sync: a failure is a warning, and the sync goes ahead on the firmware the
// player has.

// PhaseFirmware is the event while the firmware is checked or installed.
const PhaseFirmware = "firmware"

// updateFirmware is Prepare's first step. Redone after a pause, it skips
// a check it already finished: one feed request per sync (B1-T24).
func (s *Session) updateFirmware(ctx context.Context) error {
	if s.UpdateFirmware == nil || s.DryRun || s.fwDone {
		return nil
	}
	s.Progress(Event{Phase: PhaseFirmware})
	up, err := s.UpdateFirmware(ctx, s.Mount, func(p firmware.Progress) {
		s.Progress(FirmwareEvent(p)) // B1-T53: the install's bar, then the sync's
	})
	if ctx.Err() != nil {
		return ctx.Err() // a pause (redone) or a stop
	}
	s.fwDone = true
	if up != nil {
		s.Result.FirmwareFrom, s.Result.FirmwareSkipped = up.From, up.Skipped
		if up.Skipped != "" {
			s.Log.Info("firmware: not updated", "why", up.Skipped)
		}
	}
	if err != nil {
		p := firmwareProblem(err, up, s.Mount)
		s.Log.Warn("firmware: automatic update failed; syncing on the current firmware",
			"cause", p.Cause, "err", err)
		s.Result.Warnings = append(s.Result.Warnings, p)
		return nil
	}
	if up != nil && up.Installed != "" {
		s.Result.Firmware = up.Installed
		s.Log.Info("firmware updated before the sync", "from", up.From, "to", up.Installed)
	}
	return nil
}

// FirmwareEvent is a firmware install's progress as a sync event.
func FirmwareEvent(p firmware.Progress) Event {
	return Event{Phase: PhaseFirmware, File: p.Text, Done: p.Files, Total: p.FilesTotal,
		Bytes: p.Bytes, TotalBytes: p.BytesTotal, Percent: p.Percent()}
}

// FirmwareNote is what to do after an automatic firmware update, or "".
// The player asks to reboot when it's unplugged after its firmware file
// changed (apps/misc.c, check_bootfile).
func FirmwareNote(version string) string { return firmwareNote("", version, "") }

// firmwareNote is the automatic update's outcome for the notification and
// sync status (B1-T24): "Updated firmware from → to" and what to do, or
// why it was skipped; "" when the card was up to date (or it's off).
func firmwareNote(from, to, skipped string) string {
	switch {
	case to != "" && from != "":
		return "Updated firmware " + from + " → " + to + `. When you unplug the player, it asks "Reboot now?": choose Yes to start the new firmware.`
	case to != "":
		return "Firmware updated to " + to + `. When you unplug the player, it asks "Reboot now?": choose Yes to start the new firmware.`
	case skipped != "":
		return "Firmware not updated: " + skipped + "."
	}
	return ""
}

// FirmwareOutcome is r's automatic firmware update outcome: what was
// installed, or why nothing was (see firmwareNote); "" if neither.
func (r *Result) FirmwareOutcome() string {
	return firmwareNote(r.FirmwareFrom, r.Firmware, r.FirmwareSkipped)
}

// firmwareProblem says why an automatic update failed, on whose side, and
// what to do: the sync itself goes ahead.
func firmwareProblem(err error, up *firmware.Update, mount string) *Problem {
	stage, version, cause := firmware.StageCheck, "", err
	var ae *firmware.AutoError
	if errors.As(err, &ae) {
		stage, version, cause = ae.Stage, ae.Version, ae.Err
	}
	current := "the firmware the player has"
	if up != nil && up.From != "" {
		current = "its current firmware (" + up.From + ")"
	}
	went := "The sync went ahead on " + current + ". "
	later := fmt.Sprintf("Quaver asks again at the next sync after %d minutes, or update now with: quaver install %s",
		int(firmware.RetryAfter.Minutes()), mount)
	p := &Problem{Detail: cause.Error(), key: "firmware|" + stage}
	switch stage {
	case firmware.StageCheck:
		p.Message = "couldn't check for new firmware"
	case firmware.StageDownload:
		p.Message = "couldn't download firmware " + version
	case firmware.StageVerify:
		p.Cause, p.Message = CauseServer, "the firmware "+version+" download didn't match its checksum"
		p.Next = went + "Nothing was installed. " + later
		return p
	default:
		p.Message = "couldn't install firmware " + version + " on the card"
		if fp := fileProblem(cause, Where{Mount: mount}); fp != nil {
			p.Cause = fp.Cause
		} else {
			p.Cause = CauseBug
		}
		// Install writes quaver.version last: the card still says the old
		// version, so the next update installs it all again
		finish := "Some of its files may be on the card already: finish with quaver install " + mount
		switch p.Cause {
		case CauseCard:
			p.Next = went + "Check the card has space and isn't read-only. " + finish + "."
		case CauseMac:
			p.Next = went + "Check this computer's disk space. " + finish + "."
		default:
			p.Next = went + finish + ". Please report it, with the log."
		}
		return p
	}
	var he *firmware.HTTPError
	switch {
	case netProblem(cause, "the update feed", "the update feed") != nil:
		p.Cause = CauseConnect
		p.Next = went + "Check this computer's internet connection. " + later
	case errors.As(cause, &he):
		p.Cause = CauseServer
		p.Next = went + "The update feed answered with an error (GitHub limits how often it's asked). " + later
	default:
		p.Cause = CauseServer
		p.Next = went + later
	}
	return p
}
