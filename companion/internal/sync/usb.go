// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"quaver/internal/device"
	"quaver/internal/firmware"
	"quaver/internal/subsonic"
	"quaver/internal/usbstatus"
)

// B1-T16: the H2's USB screen shows the sync. The block is made from the
// same Status the status file and the TUI show, at each of its writes (see
// statusWriter.flush), so they agree; usbstatus throttles the card writes.

// openUSB opens the card's USB status block (a variable for tests),
// logging to the sync's log what it found (B1-T19).
var openUSB = func(mount string, log *slog.Logger) *usbstatus.Writer {
	w, _ := usbstatus.OpenLog(mount, log)
	return w
}

// errNotRun is a session closed before it synced (a quit at the plan).
var errNotRun = errors.New("ended before syncing")

// songTitle is "Artist – Title" for the screen.
func songTitle(s subsonic.Song) string {
	a := s.Artist
	if a == "" {
		a = s.AlbumArtist
	}
	switch {
	case a == "":
		return s.Title
	case s.Title == "":
		return a
	}
	return a + " – " + s.Title
}

// usbBlock is the block for a sync in progress.
func usbBlock(st *Status, dl Event) usbstatus.Block {
	b := usbstatus.Block{}
	switch st.Stage {
	case StagePreparing:
		b.State, b.Message = usbstatus.Planning, "Preparing"
		switch st.Event.Phase {
		case "upload":
			b.Message = "Uploading play history"
		case "plan":
			b.Message = "Planning"
		case "podcasts":
			b.Message = "Reading podcast feeds"
		case PhaseFirmware:
			if st.Event.File != "" { // B1-T53: installing, with its progress
				return firmwareBlock(st.Event)
			}
			b.Message = "Checking for new firmware"
		}
		return b
	case StagePlanned:
		b.State, b.Message = usbstatus.Planning, "Ready: start the sync on the computer"
		return b
	case StagePaused:
		b.State, b.Message = usbstatus.Paused, pausedMessage(st.Note)
	default:
		b.State = usbstatus.Syncing
		b.Message = phaseMessage(st.Event.Phase)
	}
	progress(&b, st, dl)
	if st.Event.Phase == PhaseBriefing && st.Stage != StagePaused {
		// DB-T15: its stage under the heading (the player shows the
		// title first, so none: it's the last song downloaded)
		b.Title, b.Message = "", short(BriefingMaking+briefingStep(st.Event.File))
	}
	return b
}

// BriefingMaking is the USB screen's words while the briefing is made
// (DB-T15), before its stage: "Making your Daily Briefing: voice 3 of 7".
const BriefingMaking = "Making your Daily Briefing"

func briefingStep(file string) string {
	if file == "" || file == "done" {
		return ""
	}
	return ": " + file
}

// firmwareBlock is a firmware install in progress (B1-T53): "Updating
// firmware", its step in the title (the line under the heading) and its
// percent. The files aren't in the block's counts: the step says them,
// and firmware that shows a firmware block as a sync's would say them
// twice.
//
// B1-T56: the title is "Updating firmware: <step>". Firmware from before
// B1-T53, the one running while an update installs its successor, doesn't
// know the block's kind: its heading says "Syncing", and the title under it
// is the only place to say that the firmware is updating. Firmware that
// knows the kind has "Updating firmware" as the heading, and drops the
// title's "<message>: " (apps/quaver_usb.c).
func firmwareBlock(e Event) usbstatus.Block {
	return usbstatus.Block{State: usbstatus.Planning, Kind: usbstatus.KindFirmware, Message: FirmwareUpdating,
		Title: FirmwareTitle(e.File), Percent: uint16(min(max(e.Percent, 0), 10000)),
		BytesDone: uint64(max(e.Bytes, 0)), BytesTotal: uint64(max(e.TotalBytes, 0))}
}

// FirmwareUpdating is what every surface says while firmware installs
// (B1-T56): the USB screen's heading, the sync screen's title, quaver sync
// and quaver install's line.
const FirmwareUpdating = "Updating firmware"

// FirmwareTitle is a firmware block's title: "Updating firmware: <step>".
func FirmwareTitle(step string) string {
	if step == "" {
		return FirmwareUpdating
	}
	return FirmwareUpdating + ": " + step
}

// InstallUSB shows a firmware install that isn't a sync's (quaver install,
// the TUI's Updates) on the player's USB screen (B1-T53), as the automatic
// update before a sync shows it. A card without the status block shows
// nothing; a nil InstallUSB does nothing.
type InstallUSB struct{ w *usbstatus.Writer }

// OpenInstallUSB opens the card's USB status block for an install.
func OpenInstallUSB(mount string, log *slog.Logger) *InstallUSB {
	w := openUSB(mount, log)
	if w == nil {
		return nil
	}
	return &InstallUSB{w: w}
}

// Progress shows where the install is.
func (u *InstallUSB) Progress(p firmware.Progress) {
	if u != nil {
		u.w.Update(firmwareBlock(FirmwareEvent(p)))
	}
}

// Finish shows the install's end, and closes the block: done with the
// version installed, or the error.
func (u *InstallUSB) Finish(version string, err error) {
	if u == nil {
		return
	}
	b := usbstatus.Block{Kind: usbstatus.KindFirmware}
	if err != nil {
		b.State, b.Message = usbstatus.Error, short("Firmware not installed: "+err.Error())
	} else {
		// under "Firmware installed" on a narrow line: what to do first,
		// then the version without its build
		v, _, _ := strings.Cut(version, "+")
		b.State, b.Percent = usbstatus.Done, 10000
		b.Message = short("Reboot when asked (firmware " + v + ")")
	}
	u.w.Finish(b)
}

// progress is the files and bytes downloaded, and the percent: of the
// bytes (of the files if their sizes aren't known); all done once the
// downloads are (art, lyrics and playlists are quick).
func progress(b *usbstatus.Block, st *Status, dl Event) {
	b.Title = dl.Song
	b.FilesDone, b.FilesTotal = uint32(max(dl.Done, 0)), uint32(max(dl.Total, 0))
	b.BytesDone, b.BytesTotal = uint64(max(dl.Bytes, 0)), uint64(max(dl.TotalBytes, 0))
	if dl.Total == 0 && st.Plan != nil { // before the first download finishes
		b.FilesTotal = uint32(st.Plan.Add + st.Plan.Replace)
		b.BytesTotal = uint64(max(st.Plan.AddBytes, 0))
	}
	switch {
	case st.Estimate != nil: // DB-T15: the whole sync's, by expected time
		b.Percent = uint16(min(max(st.Percent, 0), 10000))
	case downloaded(st.Event.Phase):
		b.Percent = 10000
	case b.BytesTotal > 0:
		b.Percent = uint16(min(b.BytesDone*10000/b.BytesTotal, 10000))
	case b.FilesTotal > 0:
		b.Percent = uint16(min(uint64(b.FilesDone)*10000/uint64(b.FilesTotal), 10000))
	}
}

// downloaded reports whether a phase comes after the downloads.
func downloaded(phase string) bool {
	switch phase {
	case "art", "notes", "chapters", PhaseBriefing, "lyrics", "playlists", "done":
		return true
	}
	return false
}

func phaseMessage(phase string) string {
	switch phase {
	case "remove":
		return "Removing songs"
	case "download":
		return "Downloading"
	case "art":
		return "Cover art"
	case "notes":
		return "Show notes"
	case "chapters":
		return "Chapters"
	case PhaseBriefing:
		return "Daily Briefing"
	case "lyrics":
		return "Lyrics"
	case PhaseSounds:
		return "Sounds"
	case "playlists", "done":
		return "Playlists"
	}
	return "Syncing"
}

func pausedMessage(note string) string {
	switch note {
	case PausedFor:
		return "Paused for " + PausedFor // the same words as the terminal and quaver sync
	case PausedByUser:
		return "Paused"
	}
	return "Paused: " + note
}

// usbFinal is the block a sync ends with: done, an error with its problem
// (the cause and the next step), or none for one stopped or cancelled.
func usbFinal(st *Status, dl Event, err error) usbstatus.Block {
	if err != nil && (errors.Is(err, ErrStopped) || errors.Is(err, context.Canceled) ||
		errors.Is(err, errNotRun) || errors.Is(err, device.ErrLocked)) {
		return usbstatus.Block{State: usbstatus.None}
	}
	b := usbstatus.Block{}
	progress(&b, st, dl)
	if err != nil {
		b.State, b.Percent = usbstatus.Error, 0
		b.Message = err.Error()
		if p := ProblemOf(err); p != nil {
			b.Message = p.Cause.Label() + ". " + p.Next
		}
		b.Message = short(b.Message)
		return b
	}
	b.State, b.Percent, b.Title = usbstatus.Done, 10000, ""
	b.Message = "Sync done"
	if r := st.Result; r != nil {
		b.Message = fmt.Sprintf("Done: %d added, %d removed", r.Added+r.Replaced, r.Removed)
		if r.Failed > 0 {
			b.Message += fmt.Sprintf(", %d failed", r.Failed)
		}
	}
	if st.Firmware != "" {
		b.Message = short(b.Message + ". Firmware " + st.Firmware + ": choose Yes to reboot after unplugging")
	}
	return b
}

// short fits a message in the block, with "…" if it's cut (on a
// character boundary). Encode cleans the text (usbstatus.Text).
func short(s string) string {
	if len(s) <= usbstatus.TextMax {
		return s
	}
	i := usbstatus.TextMax - len("…")
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return strings.TrimRight(s[:i], " .,:;") + "…"
}
