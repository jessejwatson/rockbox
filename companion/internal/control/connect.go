// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	gosync "sync"
	"time"

	"quaver/internal/config"
)

// Options say how to reach the owner, or become it.
type Options struct {
	Path    string // default SocketPath()
	Version string // ours
	Kind    string // what we are as a local owner: tui | cli
	Owner   Config // to run syncs as a local owner
	Out     io.Writer
	// RestartWait is how long to wait for brew services to start the new
	// agent after asking one of another version to exit.
	RestartWait time.Duration
	// IdleClose is how long a local owner keeps serving once it has no
	// sync, no client following one, and was released.
	IdleClose time.Duration
	// OnLocal, if set, is told when this process becomes the owner: in
	// Connect, or later in Conn.Sync.
	OnLocal func(*Local)
}

func (o *Options) defaults() {
	if o.Path == "" {
		o.Path = SocketPath()
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	if o.RestartWait == 0 {
		o.RestartWait = 20 * time.Second
	}
	if o.IdleClose == 0 {
		o.IdleClose = 2 * time.Second
	}
}

// Conn is a client of the owner, which may be this process (Local).
type Conn struct {
	*Client
	Local *Local // nil when another process owns the syncs
	opts  Options
}

// Sync is Client.Sync. An owner that stopped serving since Connect (another
// quaver that finished its sync, or exited) took no request: this reaches,
// or becomes, the next one (B1-T73). Don't use c from elsewhere meanwhile.
func (c *Conn) Sync(mount string, confirm bool) (*Stream, error) {
	for i := 0; ; i++ {
		st, err := c.Client.Sync(mount, confirm)
		if !errors.Is(err, ErrNoOwner) || c.opts.Path == "" || i >= 5 {
			return st, err
		}
		n, err := Connect(c.opts)
		if err != nil {
			return nil, err
		}
		c.Close()
		*c = *n
	}
}

// Close releases the connection: a local owner stops serving once its syncs
// have ended and nobody follows them.
func (c *Conn) Close() {
	if c.Local != nil {
		c.Local.Release()
	}
}

// Connect reaches the owner: the agent or another quaver serving the
// socket. With none, this process becomes the owner (Local) and serves the
// socket. An agent of another version is asked to exit first (brew services
// starts the installed one); if no new one comes, this process owns the
// syncs.
func Connect(o Options) (*Conn, error) {
	o.defaults()
	for i := 0; i < 100; i++ {
		cl, err := Dial(o.Path, o.Version)
		switch {
		case err == nil && cl.Hello.Kind == "agent" && cl.Hello.Version != o.Version && o.Version != "dev":
			if n := restartAgent(cl, o); n != nil {
				return &Conn{Client: n, opts: o}, nil
			}
			continue // gone without a successor: become the owner
		case err == nil:
			return &Conn{Client: cl, opts: o}, nil
		case !errors.Is(err, ErrNoOwner):
			return nil, err
		}
		l, err := StartLocal(o)
		if errors.Is(err, ErrBusy) { // another process is starting to serve
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err != nil {
			return nil, err
		}
		cl, err = Dial(o.Path, o.Version)
		if err != nil {
			l.Shutdown(time.Second)
			return nil, err
		}
		if o.OnLocal != nil {
			o.OnLocal(l)
		}
		return &Conn{Client: cl, Local: l, opts: o}, nil
	}
	return nil, ErrBusy
}

// ServiceName is the Homebrew formula (and brew services name) of this
// build: quaver-beta for a beta build, quaver otherwise.
func ServiceName() string {
	if config.BuildChannel() == config.ChannelBeta {
		return "quaver-beta"
	}
	return "quaver"
}

// restartAgent asks an agent of another version to exit and waits for its
// successor. It returns a client of the successor, or nil if none came.
func restartAgent(old *Client, o Options) *Client {
	fmt.Fprintf(o.Out, "The sync agent (pid %d) runs quaver %s, not %s: restarting it…\n", old.Hello.PID, old.Hello.Version, o.Version)
	if err := old.Shutdown(); err != nil {
		fmt.Fprintf(o.Out, "Couldn't restart it (%v). Run: brew services restart %s\n", err, ServiceName())
		return old
	}
	deadline := time.Now().Add(o.RestartWait)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		cl, err := Dial(o.Path, o.Version)
		if err != nil || cl.Hello.ID == old.Hello.ID {
			continue
		}
		if cl.Hello.Version != o.Version {
			fmt.Fprintf(o.Out, "The agent restarted as quaver %s. Run: brew services restart %s\n", cl.Hello.Version, ServiceName())
		} else if cl.Hello.Kind == "agent" {
			fmt.Fprintf(o.Out, "The agent now runs quaver %s.\n", cl.Hello.Version)
		}
		return cl
	}
	fmt.Fprintf(o.Out, "The old agent stopped, but no new one started. Start it with: brew services restart %s\n", ServiceName())
	return nil
}

// Local is this process as the owner.
type Local struct {
	Owner  *Owner
	Server *Server

	mu       gosync.Mutex
	released bool
	stopped  chan struct{}
	once     gosync.Once
}

// StartLocal makes this process the owner and serves the socket until it's
// released and idle (or Shutdown).
func StartLocal(o Options) (*Local, error) {
	o.defaults()
	kind := o.Kind
	if kind == "" {
		kind = "cli"
	}
	owner := NewOwner(o.Owner)
	srv := &Server{Owner: owner, Hello: Hello{Version: o.Version, PID: os.Getpid(), Kind: kind, ID: config.NewID()}}
	if err := srv.Serve(o.Path); err != nil {
		return nil, err
	}
	l := &Local{Owner: owner, Server: srv, stopped: make(chan struct{})}
	go l.closeWhenIdle(o.IdleClose)
	return l, nil
}

// Release lets the local owner stop serving once it's idle.
func (l *Local) Release() {
	l.mu.Lock()
	l.released = true
	l.mu.Unlock()
}

func (l *Local) closeWhenIdle(after time.Duration) {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	var idle time.Time
	for {
		select {
		case <-l.stopped:
			return
		case <-t.C:
		}
		l.mu.Lock()
		released := l.released
		l.mu.Unlock()
		if !released || !l.Server.Idle() {
			idle = time.Time{}
			continue
		}
		if idle.IsZero() {
			idle = time.Now()
		}
		if time.Since(idle) >= after && l.Server.CloseIfIdle() {
			l.close()
			return
		}
	}
}

func (l *Local) close() {
	l.once.Do(func() {
		// stop serving first, then say so: Done means the socket is gone,
		// so a client that dials after it gets ErrNoOwner (and can become
		// the owner itself), never a connection the closing listener
		// drops ("broken pipe"). B1-T14: the other order was the flake.
		l.Server.Close()
		close(l.stopped)
	})
}

// Done is closed when the local owner has stopped serving.
func (l *Local) Done() <-chan struct{} { return l.stopped }

// Shutdown stops the local syncs cleanly (progress saved) and stops
// serving: for a process that's exiting.
func (l *Local) Shutdown(timeout time.Duration) {
	l.Owner.Shutdown(timeout)
	l.close()
}

// ServeAgent makes the agent the owner for as long as ctx lasts. While
// another quaver serves the socket (a terminal UI syncing in-process) it
// waits and takes over when that one stops. shutdown is called on request
// (a client of another version): the process should exit, and its service
// manager starts the installed version.
func ServeAgent(ctx context.Context, o Options, shutdown func()) *Owner {
	o.defaults()
	owner := NewOwner(o.Owner)
	srv := &Server{Owner: owner, Hello: Hello{Version: o.Version, PID: os.Getpid(), Kind: "agent", ID: config.NewID()}, Shutdown: shutdown}
	go func() {
		for {
			err := srv.Serve(o.Path)
			if err == nil {
				break
			}
			if !errors.Is(err, ErrBusy) {
				o.Owner.Log.Warn("control socket", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		<-ctx.Done()
		owner.Shutdown(30 * time.Second)
		srv.Close()
	}()
	return owner
}

// Wait follows a stream to its last frame, calling each (if not nil).
func Wait(s *Stream, each func(Frame)) (Frame, error) {
	var last Frame
	for {
		f, err := s.Next()
		if err != nil {
			return last, err
		}
		last = f
		if each != nil {
			each(f)
		}
		if f.End {
			return f, nil
		}
	}
}
