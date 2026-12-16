// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	gosync "sync"
	"sync/atomic"
	"time"
)

// FrameEvery is how often a stream looks for changes to send.
var FrameEvery = 100 * time.Millisecond

// PauseAck is how long a pause request waits for the sync to say it paused.
var PauseAck = 5 * time.Second

// Server serves an owner on the control socket.
type Server struct {
	Owner *Owner
	Hello Hello
	// Shutdown ends the process (the agent's: its service manager starts
	// the installed version). Nil: shutdown is refused.
	Shutdown func()

	l  *listener
	wg gosync.WaitGroup

	mu      gosync.Mutex // makes closing and taking a sync request exclusive
	streams int          // clients starting or following a sync
	closed  atomic.Bool  // set with mu held
}

// Serve takes the socket at path and serves it until Close. ErrBusy if
// another process serves it.
func (s *Server) Serve(path string) error {
	l, err := listen(path)
	if err != nil {
		return err
	}
	s.l = l
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.handle(c)
			}()
		}
	}()
	return nil
}

// Close stops serving (streams end; the syncs keep running in the owner).
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}

func (s *Server) closeLocked() {
	if s.closed.Swap(true) || s.l == nil {
		return
	}
	s.l.Close()
}

// idleLocked is Idle, with s.mu held.
func (s *Server) idleLocked() bool { return s.streams == 0 && len(s.Owner.Active()) == 0 }

// Idle reports that no sync is running and no client starts or follows one.
func (s *Server) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idleLocked()
}

// CloseIfIdle stops serving unless a client came meanwhile. A sync request
// is either taken before (and it isn't idle) or finds the socket gone: never
// taken by a server that's closing, which would leave the sync waiting at
// its plan, with the card locked and nobody to confirm it (B1-T73).
func (s *Server) CloseIfIdle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.idleLocked() {
		return false
	}
	s.closeLocked()
	return true
}

// begin counts a client starting or following a sync, until end; false if
// the server has closed.
func (s *Server) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return false
	}
	s.streams++
	return true
}

func (s *Server) end() {
	s.mu.Lock()
	s.streams--
	s.mu.Unlock()
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		reply(c, Reply{Err: "bad request"})
		return
	}
	o := s.Owner
	switch req.Op {
	case "hello":
		h := s.Hello
		reply(c, Reply{OK: true, Hello: &h})
	case "sync":
		if !s.begin() {
			return // unanswered: the client finds the socket gone (Client.gone)
		}
		defer s.end()
		r, started := o.Sync(req.Mount, req.Confirm)
		if !reply(c, Reply{OK: true, Started: started, Hello: &s.Hello}) {
			if started {
				r.answer(false)
			}
			return
		}
		gone := s.stream(c, br, r)
		// the client that started a sync waiting for its confirm left
		if started && req.Confirm && gone {
			r.answer(false)
		}
	case "watch":
		if !s.begin() {
			return
		}
		defer s.end()
		r := o.get(req.Mount)
		if r == nil {
			reply(c, Reply{Code: "no-run", Err: "no sync on " + req.Mount})
			return
		}
		if reply(c, Reply{OK: true, Hello: &s.Hello}) {
			s.stream(c, br, r)
		}
	case "confirm", "cancel":
		r := o.get(req.Mount)
		if r == nil || !r.answer(req.Op == "confirm") {
			reply(c, Reply{Code: "no-run", Err: "no sync is waiting for confirmation on " + req.Mount})
			return
		}
		reply(c, Reply{OK: true})
	case "pause", "resume", "stop":
		r := o.get(req.Mount)
		if r == nil || r.finished() {
			reply(c, Reply{Code: "no-run", Err: "no sync is running on " + req.Mount})
			return
		}
		switch req.Op {
		case "pause":
			if !r.pause(req.Why, PauseAck) {
				reply(c, Reply{Err: "the sync didn't pause"})
				return
			}
		case "resume":
			r.resume(req.Why)
		case "stop":
			r.stop()
		}
		reply(c, Reply{OK: true})
	case "runs":
		reply(c, Reply{OK: true, Runs: o.Active(), Hello: &s.Hello})
	case "shutdown":
		if s.Shutdown == nil {
			reply(c, Reply{Code: "not-agent", Err: "only the agent shuts down on request"})
			return
		}
		reply(c, Reply{OK: true})
		go func() {
			o.Shutdown(30 * time.Second)
			s.Shutdown()
		}()
	default:
		reply(c, Reply{Err: "unknown op " + req.Op})
	}
}

func reply(c net.Conn, r Reply) bool {
	b, _ := json.Marshal(r)
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.Write(append(b, '\n'))
	c.SetWriteDeadline(time.Time{})
	return err == nil
}

// stream sends r's frames whenever they change, until its last frame, the
// client leaving (gone true), or the server closing.
func (s *Server) stream(c net.Conn, br *bufio.Reader, r *run) (gone bool) {
	left := make(chan struct{})
	go func() { io.Copy(io.Discard, br); close(left) }()
	t := time.NewTicker(FrameEvery)
	defer t.Stop()
	var last []byte
	for {
		f := r.frame()
		b, _ := json.Marshal(f)
		if !bytes.Equal(b, last) {
			c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := c.Write(append(b, '\n')); err != nil {
				return true
			}
			last = b
		}
		if f.End {
			return false
		}
		select {
		case <-left:
			return true
		case <-t.C:
		case <-r.done:
		}
		if s.closed.Load() {
			return false
		}
	}
}
