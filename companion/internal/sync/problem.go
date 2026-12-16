// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/subsonic"
)

// Cause is whose side a sync problem is on (B1-T12), so a failure never
// looks like a Quaver bug when it isn't one.
type Cause string

// The causes, in the order USING.md lists them.
const (
	CauseServer  Cause = "server"  // the server answered with an error (5xx, a Subsonic error)
	CauseConnect Cause = "connect" // can't reach the server (DNS, refused, TLS, timeout)
	CauseLogin   Cause = "login"   // the server refused the login
	CauseCard    Cause = "card"    // the player's card: full, read-only, permissions, removed
	CauseMac     Cause = "mac"     // this computer: its disk or permissions
	CauseFeed    Cause = "feed"    // a podcast feed or episode host (B1-T40)
	CauseBug     Cause = "bug"     // anything unexpected: a Quaver bug
)

// Label is the cause in plain words, as the summary starts.
func (c Cause) Label() string {
	switch c {
	case CauseServer:
		return "Server problem"
	case CauseConnect:
		return "Can't reach the server"
	case CauseLogin:
		return "Login problem"
	case CauseCard:
		return "Player card problem"
	case CauseMac:
		return "Problem on this computer"
	case CauseFeed:
		return "Podcast host problem"
	}
	return "Quaver bug"
}

// NotQuaver reports whether the cause is outside Quaver (everything but a bug).
func (c Cause) NotQuaver() bool { return c != CauseBug && c != "" }

// Backoff reports whether the agent should wait before syncing again: the
// server or the connection, which a retry straight away won't fix.
func (c Cause) Backoff() bool { return c == CauseServer || c == CauseConnect }

// Problem is one kind of failure, in plain words, and what to do about it.
// A sync's result counts the downloads that failed with each problem.
type Problem struct {
	Cause   Cause  `json:"cause"`
	Message string `json:"message"`          // what went wrong, plainly
	Detail  string `json:"detail,omitempty"` // the server-side path, the URL, the error's own words
	Next    string `json:"next"`             // what to do
	Count   int    `json:"count,omitempty"`  // downloads that failed with it
	Example string `json:"example,omitempty"`
	Stopped bool   `json:"stopped,omitempty"` // the sync stopped early because of it
	Log     string `json:"log,omitempty"`     // the log, for a bug
	key     string // what makes two failures the same problem
}

// Summary is the problem in one paragraph: the cause, the message (with
// the detail), the count and first example, and the next step.
func (p *Problem) Summary() string {
	var b strings.Builder
	b.WriteString(p.Cause.Label())
	b.WriteString(": ")
	b.WriteString(p.Message)
	if p.Detail != "" {
		b.WriteString(" (" + p.Detail + ")")
	}
	if p.Count > 0 {
		unit := "song"
		if p.Cause == CauseFeed {
			unit = "episode"
		}
		n := "1 " + unit
		if p.Count > 1 {
			n = fmt.Sprintf("%d %ss", p.Count, unit)
		}
		fmt.Fprintf(&b, ". %s failed", n)
		if p.Example != "" {
			b.WriteString(", first " + p.Example)
		}
	}
	if p.Stopped {
		b.WriteString(". The sync stopped early")
	}
	b.WriteString(". " + p.Next)
	if p.Log != "" && !strings.Contains(p.Next, p.Log) {
		b.WriteString(" Log: " + p.Log)
	}
	return b.String()
}

// Short is the problem in a few words, for one failed song in a list.
func (p *Problem) Short() string {
	s := p.Cause.Label() + ": " + p.Message
	if p.Detail != "" && p.Cause != CauseBug {
		s += " (" + p.Detail + ")"
	}
	return s
}

// ProblemError is a sync error with its problem: Error() is the summary, so
// a notification or a status line shows it in plain words.
type ProblemError struct {
	Problem *Problem
	Err     error
}

func (e *ProblemError) Error() string { return e.Problem.Summary() }
func (e *ProblemError) Unwrap() error { return e.Err }

// ProblemOf returns the problem an error carries (a *ProblemError), or nil.
func ProblemOf(err error) *Problem {
	var pe *ProblemError
	if errors.As(err, &pe) {
		return pe.Problem
	}
	return nil
}

// Where tells Classify where things are.
type Where struct {
	Name   string // the server's name ("Navidrome"); "" is "the server"
	Server string // the server's URL
	Mount  string // the card
	Log    string // the log (for a bug)
}

// a server-side path in a server's error: "open /music/a.flac: permission denied"
var serverPath = regexp.MustCompile(`(?:open|stat|lstat|read|readdir) (/[^:]+): (.+)$`)

// Classify says what an error means. A context error (a pause, a stop, a
// quit) isn't a problem: nil.
func Classify(err error, w Where) *Problem {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, ErrStopped) || errors.Is(err, device.ErrLocked) ||
		errors.Is(err, errNotRun) { // a quit at the plan: not a bug (B1-T16)
		return nil
	}
	if p := ProblemOf(err); p != nil {
		return p
	}
	name := w.Name
	if name == "" {
		name = "the server"
	}
	p := classify(err, w, name)
	if p.Cause == CauseBug {
		p.Log = w.Log
		if p.Detail == "" {
			p.Detail = err.Error()
		}
	}
	if p.key == "" {
		p.key = string(p.Cause) + "|" + p.Message
	}
	return p
}

func classify(err error, w Where, name string) *Problem {
	at := name
	if w.Server != "" {
		at = name + " at " + w.Server
	}
	// a podcast episode's host (B1-T40): not the music server
	var ee *EpisodeError
	if errors.As(err, &ee) {
		return podcastProblem(ee.Err, ee.Show)
	}
	// the server's own answer comes first: its message may look like a
	// file error ("open /music/...: permission denied"), but it's the
	// server's disk, not this computer's or the card's
	if errors.Is(err, subsonic.ErrAuth) {
		return &Problem{Cause: CauseLogin, Message: name + " refused the login", Detail: authDetail(err),
			Next: "Check the username and password (or API key) for " + at + " in Servers."}
	}
	var ae *subsonic.APIError
	var pe *PlaylistError
	if errors.As(err, &pe) && errors.As(err, &ae) {
		return playlistProblem(pe, ae, name)
	}
	if errors.As(err, &ae) {
		return apiProblem(ae, name)
	}
	// B1-T71: the card's own files, damaged (a card unplugged mid-write).
	// A damaged state.json is rebuilt (see recover.go): this is only for a
	// caller that can't
	if errors.Is(err, device.ErrStateDamaged) {
		return &Problem{Cause: CauseCard, Message: "the card's record of what Quaver put on it (.quaver/state.json) is damaged",
			Detail: err.Error(), Next: "Sync the card: the sync rebuilds it from the files on it.", key: "card|state"}
	}
	if errors.Is(err, config.ErrDamagedDevice) {
		return &Problem{Cause: CauseCard, Message: "the card's settings (.quaver/device.yaml) can't be read", Detail: err.Error(),
			Next: "Fix the file if you edited it by hand; else delete it and set the card up again in quaver (its music stays on it).", key: "card|device"}
	}
	if errors.Is(err, ErrNoSpace) {
		return &Problem{Cause: CauseCard, Message: "the card is full", Detail: strings.TrimPrefix(err.Error(), ErrNoSpace.Error()+": "),
			Next: "Deselect some music, or lower the reserve.", key: "card|full"}
	}
	var he *subsonic.HTTPError
	if errors.As(err, &he) {
		if he.Status >= 500 {
			return &Problem{Cause: CauseServer, Message: fmt.Sprintf("%s returned an error (HTTP %d)", name, he.Status),
				Detail: he.Body, Next: "Check " + name + "'s log; the sync carries on next time.", key: fmt.Sprintf("server|%d", he.Status)}
		}
		if he.Status == 404 {
			return &Problem{Cause: CauseConnect, Message: "there's no Subsonic server at " + w.Server,
				Next: "Check the server address in Servers (Navidrome's address, without /rest)."}
		}
		return &Problem{Cause: CauseServer, Message: fmt.Sprintf("%s refused the request (HTTP %d)", name, he.Status),
			Detail: he.Body, Next: "Check " + name + "'s log.", key: fmt.Sprintf("server|%d", he.Status)}
	}
	if errors.Is(err, subsonic.ErrIdle) {
		return &Problem{Cause: CauseConnect, Message: name + " stopped sending data", Detail: w.Server,
			Next: "Check the network and that " + name + " is running; the sync carries on next time.", key: "connect|idle"}
	}
	if p := netProblem(err, name, at); p != nil {
		return p
	}
	if p := fileProblem(err, w); p != nil {
		return p
	}
	return &Problem{Cause: CauseBug, Message: "something unexpected went wrong in Quaver",
		Next: "Please report it, with the log.", key: "bug|" + err.Error()}
}

func authDetail(err error) string {
	s := err.Error()
	if i := strings.Index(s, "("); i >= 0 && strings.HasSuffix(s, ")") {
		return s[i+1 : len(s)-1]
	}
	return ""
}

// playlistProblem is a server's error for a playlist edit made on the
// player (B1-T13), other than "not yours" (a warning: see Session.refuse).
// The sync stops before the card's playlist files are rewritten, so the
// edits aren't lost; deleting the file on the player gives them up (the
// next sync writes it again from the server).
func playlistProblem(pe *PlaylistError, ae *subsonic.APIError, name string) *Problem {
	did := "save the player's changes to the playlist '" + pe.Name + "'"
	giveUp := "delete Playlists/" + playlistFile(pe.Name) + " on the player: the next sync writes it again from " + name + ", without the player's changes."
	if pe.Created {
		did = "create the playlist '" + pe.Name + "' made on the player"
		giveUp = "rename or delete Playlists/" + playlistFile(pe.Name) + " on the player."
	}
	return &Problem{Cause: CauseServer, Message: name + " couldn't " + did, Detail: fmt.Sprintf("%s (code %d)", ae.Message, ae.Code),
		Next: "Check " + name + "'s log; the sync tries again next time. To give up the changes, " + giveUp,
		key:  "server|playlist|" + pe.Name}
}

// apiProblem is a Subsonic error: the server answered, and said no.
func apiProblem(ae *subsonic.APIError, name string) *Problem {
	msg := ae.Message
	switch ae.Code {
	case 50: // not authorised for this
		return &Problem{Cause: CauseLogin, Message: name + " says this user isn't allowed to do that", Detail: msg,
			Next: "Allow downloads for this user in " + name + ", or sign in as another user."}
	case 70:
		return &Problem{Cause: CauseServer, Message: name + " says this song doesn't exist", Detail: msg,
			Next: "Rescan the library in " + name + "; the next sync picks up the change.", key: "server|gone"}
	case 20, 30: // client or server too old
		return &Problem{Cause: CauseServer, Message: name + " doesn't support this version of the Subsonic API", Detail: msg,
			Next: "Update " + name + ".", key: "server|version"}
	}
	if m := serverPath.FindStringSubmatch(msg); m != nil {
		why := strings.ToLower(m[2])
		switch {
		case strings.Contains(why, "permission denied"):
			return &Problem{Cause: CauseServer, Message: name + " couldn't read this file", Detail: m[1],
				Next: "Check the music folder permissions on the server: the user " + name + " runs as must be able to read every folder and file.",
				key:  "server|permission"}
		case strings.Contains(why, "no such file"):
			return &Problem{Cause: CauseServer, Message: "the file is missing on " + name + "'s disk", Detail: m[1],
				Next: "Rescan the library in " + name + ", or check that its music folder is mounted.", key: "server|missing"}
		}
		return &Problem{Cause: CauseServer, Message: name + " couldn't read this file", Detail: m[1] + ": " + m[2],
			Next: "Check the server's disk and " + name + "'s log.", key: "server|read"}
	}
	return &Problem{Cause: CauseServer, Message: name + " returned an error", Detail: fmt.Sprintf("%s (code %d)", msg, ae.Code),
		Next: "Check " + name + "'s log.", key: "server|" + msg}
}

// netProblem is a connection that failed: the server can't be reached.
func netProblem(err error, name, at string) *Problem {
	p := &Problem{Cause: CauseConnect, Message: "can't reach " + at,
		Next: "Check that " + name + " is running and this computer is on its network (or VPN); the sync carries on next time."}
	var dns *net.DNSError
	var op *net.OpError
	var cert *tls.CertificateVerificationError
	var unk x509.UnknownAuthorityError
	var host x509.HostnameError
	var inv x509.CertificateInvalidError
	var rec tls.RecordHeaderError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		p.Detail, p.key = "the name "+dns.Name+" isn't known", "connect|dns"
		p.Next = "Check the server address in Servers, and the network."
	case errors.As(err, &cert), errors.As(err, &unk), errors.As(err, &host), errors.As(err, &inv):
		p.Detail, p.key = "its certificate isn't trusted", "connect|tls"
		p.Next = "Check " + name + "'s HTTPS certificate (or use its http:// address on the local network)."
	case errors.As(err, &rec):
		p.Detail, p.key = "it doesn't speak HTTPS on that port", "connect|tls"
		p.Next = "Check the address in Servers: http:// or https://, and the port."
	case errors.Is(err, syscall.ECONNREFUSED):
		p.Detail, p.key = "the connection was refused", "connect|refused"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		p.Detail, p.key = "it didn't answer in time", "connect|timeout"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH),
		errors.Is(err, syscall.EPIPE), errors.As(err, &op):
		p.Detail, p.key = "the connection failed", "connect|failed"
	default:
		return nil
	}
	return p
}

// fileProblem is a file error, on the card or on this computer.
func fileProblem(err error, w Where) *Problem {
	var pe *fs.PathError
	var le *os.LinkError
	path := ""
	switch {
	case errors.As(err, &pe):
		path = pe.Path
	case errors.As(err, &le):
		path = le.New
	default:
		if !errors.Is(err, syscall.ENOSPC) && !errors.Is(err, syscall.EROFS) {
			return nil
		}
	}
	onCard := w.Mount != "" && (path == "" || within(path, w.Mount))
	if onCard {
		p := &Problem{Cause: CauseCard, Detail: rel(path, w.Mount)}
		switch {
		case errors.Is(err, syscall.ENOSPC):
			p.Message, p.Next, p.key = "the card is full", "Deselect some music, or lower the reserve.", "card|full"
		case errors.Is(err, syscall.EROFS):
			p.Message, p.Next, p.key = "the card is read-only", "Eject the card, check its lock switch and the player's USB mode, then plug it in again.", "card|readonly"
		case errors.Is(err, fs.ErrPermission):
			p.Message, p.Next, p.key = "Quaver isn't allowed to write to the card", "Check the card's permissions in Finder (Get Info), or reformat it as FAT32 on the player.", "card|permission"
		case gone(w.Mount):
			p.Message, p.Next, p.key, p.Detail = "the card was removed", "Plug the player in again; the next sync carries on from where this one stopped.", "card|removed", ""
		case errors.Is(err, syscall.EIO):
			p.Message, p.Next, p.key = "the card couldn't be read or written", "Eject the card and plug it in again; if it keeps happening, check the card on the player or reformat it.", "card|io"
		default:
			p.Message, p.Next, p.key = "a file on the card couldn't be written", "Eject the card and plug it in again.", "card|other"
		}
		return p
	}
	if path == "" {
		return nil
	}
	p := &Problem{Cause: CauseMac, Detail: path}
	switch {
	case errors.Is(err, syscall.ENOSPC):
		p.Message, p.Next, p.key = "this computer's disk is full", "Free some space on this computer.", "mac|full"
	case errors.Is(err, fs.ErrPermission):
		p.Message, p.Next, p.key = "Quaver isn't allowed to use a file on this computer", "Check the permissions of "+filepath.Dir(path)+" (it should belong to you).", "mac|permission"
	default:
		p.Message, p.Next, p.key = "a file on this computer couldn't be used", "Check "+filepath.Dir(path)+".", "mac|other"
	}
	return p
}

func within(path, dir string) bool {
	r, err := filepath.Rel(dir, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

func rel(path, dir string) string {
	if r, err := filepath.Rel(dir, path); err == nil && path != "" {
		return filepath.ToSlash(r)
	}
	return path
}

// gone reports whether the card is no longer there.
func gone(mount string) bool {
	_, err := os.Stat(config.DevicePath(mount))
	return err != nil
}
