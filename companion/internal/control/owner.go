// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	gosync "sync"
	"time"

	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// ---- the wire ----

// Request is what a client sends (one per connection).
type Request struct {
	Op      string `json:"op"` // hello sync watch confirm cancel pause resume stop runs shutdown
	Mount   string `json:"mount,omitempty"`
	Confirm bool   `json:"confirm,omitempty"` // sync: wait for confirm before applying the plan
	Why     string `json:"why,omitempty"`     // pause/resume: qsync.PausedByUser or qsync.PausedFor
	Version string `json:"version,omitempty"` // the client's
}

// Hello identifies the owner.
type Hello struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
	Kind    string `json:"kind"` // agent | tui | cli
	ID      string `json:"id"`   // this server (a restarted agent has a new one)
}

// Reply answers a request.
type Reply struct {
	OK      bool     `json:"ok"`
	Err     string   `json:"error,omitempty"`
	Code    string   `json:"code,omitempty"` // no-run, not-agent
	Hello   *Hello   `json:"hello,omitempty"`
	Started bool     `json:"started,omitempty"` // sync: a new sync (else: attached to the running one)
	Runs    []string `json:"runs,omitempty"`    // runs: mounts with a sync in progress
}

// Frame is one update of a sync, streamed after a sync or watch reply.
type Frame struct {
	Status qsync.Status     `json:"status"`
	Await  bool             `json:"await_confirm,omitempty"` // planned, waiting for confirm
	Locked *device.LockInfo `json:"locked,omitempty"`        // the card is locked by a sync this owner doesn't run
	End    bool             `json:"end,omitempty"`           // the last frame
}

// ---- the owner ----

// Config is what an owner needs to run syncs.
type Config struct {
	// Open opens a session on a card (sync.ClientFor + sync.Open).
	Open   func(ctx context.Context, mount string) (*qsync.Session, error)
	Notify bool // notify when a sync ends
	Log    *slog.Logger
}

// Owner runs the syncs, at most one per card.
type Owner struct {
	cfg  Config
	ctx  context.Context
	stop context.CancelFunc
	mu   gosync.Mutex
	runs map[string]*run
}

// NewOwner returns an owner.
func NewOwner(cfg Config) *Owner {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Owner{cfg: cfg, ctx: ctx, stop: stop, runs: map[string]*run{}}
}

// run is one sync on one card.
type run struct {
	o       *Owner
	mount   string
	confirm bool // wait for confirm before Execute
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}

	mu       gosync.Mutex
	sess     *qsync.Session
	pre      qsync.Status // before the session opens, or if it never does
	locked   *device.LockInfo
	await    bool
	decide   chan bool // confirm (true) or cancel (false)
	pending  map[string]bool
	stopping bool
}

// Sync starts a sync on mount, or returns the one in progress (started false).
func (o *Owner) Sync(mount string, confirm bool) (r *run, started bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if r := o.runs[mount]; r != nil && !r.finished() {
		return r, false
	}
	ctx, cancel := context.WithCancel(o.ctx)
	host, _ := os.Hostname()
	now := time.Now()
	r = &run{o: o, mount: mount, confirm: confirm, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		decide: make(chan bool, 1), pending: map[string]bool{},
		pre: qsync.Status{Mount: mount, PID: os.Getpid(), Host: host, Version: qsync.Version, Started: now, Updated: now,
			Stage: qsync.StagePreparing}}
	o.runs[mount] = r
	go r.run()
	return r, true
}

// Run starts (or follows) the sync on mount without confirmation, and waits
// for it to end (or ctx). It returns the last frame.
func (o *Owner) Run(ctx context.Context, mount string) Frame {
	r, _ := o.Sync(mount, false)
	select {
	case <-r.done:
	case <-ctx.Done():
	}
	return r.frame()
}

// get returns the sync on mount (finished or not), or nil.
func (o *Owner) get(mount string) *run {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.runs[mount]
}

// Active lists the mounts with a sync in progress.
func (o *Owner) Active() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []string
	for m, r := range o.runs {
		if !r.finished() {
			out = append(out, m)
		}
	}
	return out
}

// Shutdown stops every sync (cleanly: progress saved) and waits up to
// timeout for them to end.
func (o *Owner) Shutdown(timeout time.Duration) {
	o.mu.Lock()
	var rs []*run
	for _, r := range o.runs {
		rs = append(rs, r)
	}
	o.mu.Unlock()
	deadline := time.After(timeout)
	for _, r := range rs {
		r.stop()
	}
	for _, r := range rs {
		select {
		case <-r.done:
		case <-deadline:
			o.stop()
			return
		}
	}
	o.stop()
}

func (r *run) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *run) run() {
	defer close(r.done)
	defer r.cancel()
	log := r.o.cfg.Log
	sess, err := r.o.cfg.Open(r.ctx, r.mount)
	if err != nil {
		r.mu.Lock()
		if errors.Is(err, device.ErrLocked) {
			r.locked = device.ReadLock(r.mount)
		}
		r.end(nil, err)
		r.mu.Unlock()
		log.Info("sync not started", "mount", r.mount, "err", err)
		return
	}
	r.mu.Lock()
	r.sess = sess
	for why := range r.pending {
		go sess.PauseFor(why, 0)
	}
	if r.stopping {
		sess.Stop()
	}
	r.mu.Unlock()
	defer sess.Close()
	notify := r.o.cfg.Notify
	if err := sess.Prepare(r.ctx); err != nil {
		sess.Finish(notify && !errors.Is(err, context.Canceled), nil, err)
		return
	}
	if r.confirm {
		r.mu.Lock()
		r.await = true
		r.mu.Unlock()
		var ok bool
		select {
		case ok = <-r.decide:
		case <-r.ctx.Done():
		}
		r.mu.Lock()
		r.await = false
		r.mu.Unlock()
		if !ok {
			return // Close publishes "ended before syncing"
		}
	}
	res, err := sess.Execute(r.ctx)
	sess.Finish(notify, res, err)
}

// end records the outcome of a sync that never opened. Call with r.mu held.
func (r *run) end(res *qsync.Result, err error) {
	r.pre.Finished, r.pre.Stage, r.pre.Updated = true, qsync.StageDone, time.Now()
	r.pre.Result = res
	if err != nil {
		r.pre.Err = err.Error()
		// whose side it's on (B1-T12): a sync that never opened failed on
		// the server, the connection or the login, as often as not
		if p := qsync.ProblemOf(err); p != nil {
			c := *p
			r.pre.Problem = &c
		}
	}
}

// frame is the sync's current state.
func (r *run) frame() Frame {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := Frame{Status: r.pre, Await: r.await, Locked: r.locked}
	if r.sess != nil {
		if st, ok := r.sess.Status(); ok {
			f.Status = st
		}
	}
	f.End = r.finished()
	return f
}

// answer confirms (true) or cancels (false) a sync waiting at its plan.
func (r *run) answer(ok bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.confirm {
		return false
	}
	select {
	case r.decide <- ok:
		return true
	default:
		return false
	}
}

// pause pauses the sync for why and waits up to timeout for it to say so.
// One that hasn't opened yet pauses as soon as it does.
func (r *run) pause(why string, timeout time.Duration) bool {
	r.mu.Lock()
	sess := r.sess
	if sess == nil {
		r.pending[why] = true
	}
	r.mu.Unlock()
	if sess == nil {
		return true
	}
	return sess.PauseFor(why, timeout)
}

func (r *run) resume(why string) {
	r.mu.Lock()
	sess := r.sess
	delete(r.pending, why)
	r.mu.Unlock()
	if sess != nil {
		sess.Resume(why)
	}
}

// stop ends the sync cleanly (or cancels it at its plan, or before it opens).
func (r *run) stop() {
	r.mu.Lock()
	r.stopping = true
	sess := r.sess
	r.mu.Unlock()
	r.answer(false)
	if sess != nil {
		sess.Stop()
	} else {
		r.cancel()
	}
}
