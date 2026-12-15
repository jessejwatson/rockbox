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
			b.Message = "Updating firmware"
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
	return b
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
	case "art", "lyrics", "playlists", "done":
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
	case "lyrics":
		return "Lyrics"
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
