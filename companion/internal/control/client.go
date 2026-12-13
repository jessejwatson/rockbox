// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// Client talks to the owner on the socket at Path.
type Client struct {
	Path    string
	Version string // ours, sent with each request
	Hello   Hello  // the owner's, from Dial
}

// Dial connects to the owner at path and says hello. ErrNoOwner if no
// process serves it.
func Dial(path, version string) (*Client, error) {
	c := &Client{Path: path, Version: version}
	r, err := c.call(Request{Op: "hello"})
	if err != nil {
		return nil, err
	}
	c.Hello = *r.Hello
	return c, nil
}

// gone is the error for a connection dropped before the owner answered:
// ErrNoOwner if the socket is no longer served (the owner stopped serving
// as we connected: B1-T14), else err.
func (c *Client) gone(err error) error {
	if probe, derr := dial(c.Path); derr != nil {
		if errors.Is(derr, ErrNoOwner) {
			return ErrNoOwner
		}
	} else {
		probe.Close()
	}
	return err
}

// ErrNoRun means the owner has no sync on that card.
var ErrNoRun = errors.New("no sync on this card")

func (c *Client) open(req Request) (net.Conn, *bufio.Reader, Reply, error) {
	conn, err := dial(c.Path)
	if err != nil {
		return nil, nil, Reply{}, err
	}
	req.Version = c.Version
	b, _ := json.Marshal(req)
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(append(b, '\n')); err != nil {
		conn.Close()
		return nil, nil, Reply{}, c.gone(err)
	}
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		conn.Close()
		return nil, nil, Reply{}, c.gone(fmt.Errorf("control socket: %w", err))
	}
	conn.SetDeadline(time.Time{})
	var r Reply
	if err := json.Unmarshal(line, &r); err != nil {
		conn.Close()
		return nil, nil, Reply{}, fmt.Errorf("control socket: %w", err)
	}
	if !r.OK {
		conn.Close()
		if r.Code == "no-run" {
			return nil, nil, r, fmt.Errorf("%w: %s", ErrNoRun, r.Err)
		}
		return nil, nil, r, errors.New(r.Err)
	}
	return conn, br, r, nil
}

func (c *Client) call(req Request) (Reply, error) {
	conn, _, r, err := c.open(req)
	if err != nil {
		return r, err
	}
	conn.Close()
	return r, nil
}

// Stream is a sync's frames.
type Stream struct {
	conn net.Conn
	br   *bufio.Reader
	// Started: this client started the sync (else it follows one in progress).
	Started bool
	Owner   Hello
}

// Next returns the next frame (blocking).
func (s *Stream) Next() (Frame, error) {
	line, err := s.br.ReadBytes('\n')
	if err != nil {
		return Frame{}, err
	}
	var f Frame
	err = json.Unmarshal(line, &f)
	return f, err
}

// Close stops following. A sync this client started and that waits for
// its confirmation is cancelled.
func (s *Stream) Close() error { return s.conn.Close() }

// Sync starts a sync on mount, or follows the one in progress. With
// confirm, a sync it starts waits at its plan for Confirm.
func (c *Client) Sync(mount string, confirm bool) (*Stream, error) {
	conn, br, r, err := c.open(Request{Op: "sync", Mount: mount, Confirm: confirm})
	if err != nil {
		return nil, err
	}
	st := &Stream{conn: conn, br: br, Started: r.Started}
	if r.Hello != nil {
		st.Owner = *r.Hello
	}
	return st, nil
}

// Watch follows the sync on mount (ErrNoRun if there is none).
func (c *Client) Watch(mount string) (*Stream, error) {
	conn, br, r, err := c.open(Request{Op: "watch", Mount: mount})
	if err != nil {
		return nil, err
	}
	st := &Stream{conn: conn, br: br}
	if r.Hello != nil {
		st.Owner = *r.Hello
	}
	return st, nil
}

// Confirm starts a sync waiting at its plan.
func (c *Client) Confirm(mount string) error {
	_, err := c.call(Request{Op: "confirm", Mount: mount})
	return err
}

// Cancel ends a sync waiting at its plan.
func (c *Client) Cancel(mount string) error {
	_, err := c.call(Request{Op: "cancel", Mount: mount})
	return err
}

// Pause pauses the sync on mount for why (qsync.PausedByUser or
// qsync.PausedFor), once it has said so.
func (c *Client) Pause(mount, why string) error {
	_, err := c.call(Request{Op: "pause", Mount: mount, Why: why})
	return err
}

// Resume lifts a pause held for why.
func (c *Client) Resume(mount, why string) error {
	_, err := c.call(Request{Op: "resume", Mount: mount, Why: why})
	return err
}

// Stop ends the sync on mount cleanly.
func (c *Client) Stop(mount string) error {
	_, err := c.call(Request{Op: "stop", Mount: mount})
	return err
}

// Runs lists the mounts with a sync in progress.
func (c *Client) Runs() ([]string, error) {
	r, err := c.call(Request{Op: "runs"})
	return r.Runs, err
}

// Shutdown asks the agent to stop its syncs and exit.
func (c *Client) Shutdown() error {
	_, err := c.call(Request{Op: "shutdown"})
	return err
}
