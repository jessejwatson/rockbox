// SPDX-License-Identifier: GPL-2.0-or-later

// Package control makes one process the owner of every sync on this
// computer (B1-T10). The owner runs the syncs and serves a unix socket in the
// config folder; everyone else is a client of it: the terminal UI, quaver
// sync, quaver install, and quaver sync pause|resume|stop.
//
// The owner is the agent (brew services) when it runs. Without an agent, the
// first quaver that needs a sync becomes the owner in-process and serves the
// socket for as long as it has a sync, so other clients (a second terminal
// UI, an install) always find exactly one owner.
//
// The protocol is one JSON request per connection, one JSON reply, then (for
// sync and watch) a stream of JSON frames, one per line: the sync's status,
// the same model the status file carries (sync.Status).
package control

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"quaver/internal/config"
)

// maxSocketPath is the longest unix socket path every platform takes (macOS:
// 104 bytes including the terminator).
const maxSocketPath = 100

// bindExtra is what listen adds to the socket's folder while it binds it
// (/.sock-<random>/s, see listen).
const bindExtra = len("/.sock-") + 20 + len("/s")

// SocketPath is config.Dir()/control.sock, or, if that path is too long for
// a unix socket, a per-user path in the system temp folder.
func SocketPath() string {
	p := filepath.Join(config.Dir(), "control.sock")
	if len(filepath.Dir(p))+bindExtra <= maxSocketPath {
		return p
	}
	sum := sha256.Sum256([]byte(config.Dir()))
	return filepath.Join(os.TempDir(), fmt.Sprintf("quaver-%d-%s.sock", os.Getuid(), hex.EncodeToString(sum[:6])))
}

// ErrBusy means another process serves the socket (or is starting to).
var ErrBusy = errors.New("another quaver serves the control socket")

// ErrNoOwner means no process serves the socket.
var ErrNoOwner = errors.New("no quaver serves the control socket")

// listener is the served socket and the lock that makes it exclusive.
type listener struct {
	net.Listener
	path string
	lock *os.File
}

// listen serves path: only one process at a time (an flock on path.lock),
// user-only permissions.
//
// The socket is bound in a new private folder (MkdirTemp: 0700), made 0600,
// then renamed into place, so it's never reachable with looser permissions.
// It doesn't set the umask for that: the umask is the whole process's, and
// a sync running meanwhile would create folders on the card without the x
// bit (B1-T11: "mkdir ...: permission denied").
func listen(path string) (*listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lf.Close()
		return nil, ErrBusy
	}
	os.Remove(path) // a socket left by a process that died (we hold the lock)
	ln, err := bindPrivate(path)
	if err != nil {
		lf.Close()
		return nil, err
	}
	return &listener{Listener: ln, path: path, lock: lf}, nil
}

// bindPrivate listens on path, user-only from the start (see listen).
func bindPrivate(path string) (net.Listener, error) {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".sock-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", tmp)
	if err != nil {
		return nil, err
	}
	ul := ln.(*net.UnixListener)
	ul.SetUnlinkOnClose(false) // its name moves; Close removes path
	if err := os.Chmod(tmp, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func (l *listener) Close() error {
	err := l.Listener.Close()
	os.Remove(l.path)
	l.lock.Close() // releases the flock
	return err
}

// dial connects to the owner. The socket must belong to this user.
func dial(path string) (net.Conn, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, ErrNoOwner
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%s belongs to another user: not using it", path)
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, ErrNoOwner
	}
	return c, nil
}
