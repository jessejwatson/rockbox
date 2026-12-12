// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"context"

	qsync "quaver/internal/sync"
)

// HoldForInstall makes the card safe for a firmware install, like
// sync.HoldForInstall, asking the owner over the socket first: the sync on
// the card pauses at once and says so. The pause file of sync.HoldForInstall
// still guards the eject and reaches a sync the owner doesn't run (an older
// quaver). The returned release lifts both.
func HoldForInstall(ctx context.Context, path, version, mount string, waiting func(string)) (func(), error) {
	var c *Client
	if cl, err := Dial(path, version); err == nil && cl.Pause(mount, qsync.PausedFor) == nil {
		c = cl
	}
	release, err := qsync.HoldForInstall(ctx, mount, waiting)
	if err != nil {
		if c != nil {
			c.Resume(mount, qsync.PausedFor)
		}
		return nil, err
	}
	return func() {
		release()
		if c != nil {
			c.Resume(mount, qsync.PausedFor)
		}
	}, nil
}

// RestartAgent asks the agent at path to exit if it runs another version,
// and waits for the one its service manager starts (see Connect). It does
// nothing if no agent serves the socket.
func RestartAgent(o Options) {
	o.defaults()
	if cl, err := Dial(o.Path, o.Version); err == nil && cl.Hello.Kind == "agent" && cl.Hello.Version != o.Version && o.Version != "dev" {
		restartAgent(cl, o)
	}
}
