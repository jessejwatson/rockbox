// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Partial downloads go in a folder of the session's own,
// .quaver/tmp/<host>-<pid>-<start>, never shared (B1-T09). beta.66 used
// .quaver/tmp itself and emptied it when a sync started and ended, so a
// second sync on the card deleted the first one's partial files under it
// ("download failed … no such file or directory").
//
// A session removes only its own folder. When it starts it also removes:
// folders of this computer whose process is gone, folders of other
// computers untouched for TmpStale, and loose files (from versions before
// B1-T09) untouched for TmpLooseStale, so an older sync writing there now
// keeps its files.

// TmpStale is how old another computer's tmp folder must be to be removed.
var TmpStale = 24 * time.Hour

// TmpLooseStale is how old a loose partial file must be to be removed.
var TmpLooseStale = 15 * time.Minute

func (s *Session) tmpRoot() string { return filepath.Join(s.Mount, ".quaver", "tmp") }

// makeTmp cleans up after dead sessions and creates this session's folder.
func (s *Session) makeTmp() error {
	host, _ := os.Hostname()
	if s.tmpDir == "" {
		s.tmpDir = filepath.Join(s.tmpRoot(), tmpName(host, os.Getpid(), s.started))
	}
	ents, _ := os.ReadDir(s.tmpRoot())
	for _, e := range ents {
		p := filepath.Join(s.tmpRoot(), e.Name())
		if p == s.tmpDir {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		old := time.Since(fi.ModTime())
		if !e.IsDir() {
			if old >= TmpLooseStale {
				os.Remove(p)
			}
			continue
		}
		h, pid, ok := parseTmpName(e.Name())
		switch {
		case ok && h == CleanPart(host):
			if !pidAlive(pid) {
				s.Log.Info("removing a dead sync's partial files", "dir", e.Name())
				os.RemoveAll(p)
			}
		case old >= TmpStale && newestIn(p) >= TmpStale:
			os.RemoveAll(p)
		}
	}
	return os.MkdirAll(s.tmpDir, 0o755)
}

// removeTmp removes this session's folder (and .quaver/tmp, if empty).
func (s *Session) removeTmp() {
	if s.tmpDir == "" {
		return
	}
	os.RemoveAll(s.tmpDir)
	os.Remove(s.tmpRoot())
}

func tmpName(host string, pid int, started time.Time) string {
	return CleanPart(host) + "-" + strconv.Itoa(pid) + "-" + strconv.FormatInt(started.Unix(), 10)
}

// parseTmpName splits <host>-<pid>-<start> (the host may contain dashes).
func parseTmpName(name string) (host string, pid int, ok bool) {
	parts := strings.Split(name, "-")
	if len(parts) < 3 {
		return "", 0, false
	}
	pid, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil || pid <= 0 {
		return "", 0, false
	}
	if _, err := strconv.ParseInt(parts[len(parts)-1], 10, 64); err != nil {
		return "", 0, false
	}
	return strings.Join(parts[:len(parts)-2], "-"), pid, true
}

// newestIn is the age of the newest file in dir.
func newestIn(dir string) time.Duration {
	age := time.Duration(1<<62 - 1)
	filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err == nil {
			age = min(age, time.Since(fi.ModTime()))
		}
		return nil
	})
	return age
}
