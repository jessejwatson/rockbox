// SPDX-License-Identifier: GPL-2.0-or-later

// Package subsonic is a small Subsonic / OpenSubsonic API client.
package subsonic

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Version is the Subsonic API version we speak.
const Version = "1.16.1"

// ErrAuth is returned for bad credentials.
var ErrAuth = errors.New("server rejected the username, password or API key")

// APIError is a Subsonic error response: the server answered, and said no.
// HTTPStatus is the response's status (200 for most servers; Navidrome
// sends some errors, such as a file it can't read, with a 5xx).
type APIError struct {
	Code       int
	Message    string
	HTTPStatus int
}

func (e *APIError) Error() string { return fmt.Sprintf("subsonic error %d: %s", e.Code, e.Message) }

// HTTPError is an HTTP error status without a Subsonic error body (after
// the retries, for a 5xx). Body is the start of the response, if any.
type HTTPError struct {
	Endpoint string
	Status   int
	Body     string
}

func (e *HTTPError) Error() string {
	s := fmt.Sprintf("%s: HTTP %d", e.Endpoint, e.Status)
	if e.Body != "" {
		s += ": " + e.Body
	}
	return s
}

// errorBody reads the start of an error response: a Subsonic error if it
// is one, else its text.
func errorBody(resp *http.Response) (*APIError, string) {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var env envelope
	if json.Unmarshal(b, &env) == nil && env.R.Error != nil {
		return &APIError{Code: env.R.Error.Code, Message: env.R.Error.Message, HTTPStatus: resp.StatusCode}, ""
	}
	t := strings.Join(strings.Fields(string(b)), " ")
	if len(t) > 200 {
		t = t[:200] + "…"
	}
	return nil, t
}

// Client talks to one server.
type Client struct {
	BaseURL  string
	Username string
	Password string // token auth
	APIKey   string // OpenSubsonic apiKeyAuthentication
	HTTP     *http.Client
	Retries  int
	Backoff  time.Duration
	// APITimeout bounds an API call (request and JSON response). Downloads,
	// transcodes and cover art have no total deadline: a large file or a
	// slow server transcode may take many minutes. They fail only when no
	// data arrives for IdleTimeout (B1-T09).
	APITimeout  time.Duration
	IdleTimeout time.Duration

	exts map[string]bool
	// ServerType is what the server says it is (OpenSubsonic "type", e.g.
	// "navidrome"), after Ping; "" for a plain Subsonic server.
	ServerType string
}

// New returns a client with sensible timeouts.
func New(baseURL, username string) *Client {
	return &Client{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		Username: username,
		HTTP:     &http.Client{}, // no total timeout: see APITimeout, IdleTimeout
		Retries:  3,
		Backoff:  500 * time.Millisecond,

		APITimeout:  60 * time.Second,
		IdleTimeout: 2 * time.Minute,
	}
}

func (c *Client) authParams() url.Values {
	v := url.Values{}
	v.Set("v", Version)
	v.Set("c", "quaver")
	v.Set("f", "json")
	if c.APIKey != "" {
		v.Set("apiKey", c.APIKey)
		return v
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	salt := hex.EncodeToString(b[:])
	sum := md5.Sum([]byte(c.Password + salt))
	v.Set("u", c.Username)
	v.Set("t", hex.EncodeToString(sum[:]))
	v.Set("s", salt)
	return v
}

// URL builds a signed endpoint URL.
func (c *Client) URL(endpoint string, params url.Values) string {
	v := c.authParams()
	for k, vs := range params {
		for _, x := range vs {
			v.Add(k, x)
		}
	}
	return c.BaseURL + "/rest/" + endpoint + "?" + v.Encode()
}

type retryable struct{ error }

// do performs a GET with retry/backoff on network errors and 5xx.
func (c *Client) do(ctx context.Context, endpoint string, params url.Values) (*http.Response, error) {
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.Backoff * time.Duration(1<<(attempt-1))):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL(endpoint, params), nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = retryable{err}
			continue
		}
		if resp.StatusCode >= 500 {
			// a Subsonic error in a 5xx (Navidrome: "open /music/...:
			// permission denied") is the server's answer: not retried
			ae, body := errorBody(resp)
			resp.Body.Close()
			if ae != nil {
				return nil, checkError(ae)
			}
			last = &HTTPError{Endpoint: endpoint, Status: resp.StatusCode, Body: body}
			continue
		}
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			resp.Body.Close()
			return nil, ErrAuth
		}
		if resp.StatusCode >= 400 {
			ae, body := errorBody(resp)
			resp.Body.Close()
			if ae != nil {
				return nil, checkError(ae)
			}
			return nil, &HTTPError{Endpoint: endpoint, Status: resp.StatusCode, Body: body}
		}
		return resp, nil
	}
	if r, ok := last.(retryable); ok {
		return nil, fmt.Errorf("%s: %w", endpoint, r.error)
	}
	return nil, last
}

func (c *Client) call(ctx context.Context, endpoint string, params url.Values) (*response, error) {
	if c.APITimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.APITimeout)
		defer cancel()
	}
	resp, err := c.do(ctx, endpoint, params)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("%s: bad response: %w", endpoint, err)
	}
	return &env.R, checkStatus(&env.R)
}

func checkStatus(r *response) error {
	if r.Status == "ok" {
		return nil
	}
	if r.Error == nil {
		return errors.New("subsonic: request failed")
	}
	return checkError(&APIError{Code: r.Error.Code, Message: r.Error.Message, HTTPStatus: http.StatusOK})
}

// checkError turns the Subsonic login errors into ErrAuth.
func checkError(e *APIError) error {
	switch e.Code {
	case 40, 41, 44:
		return fmt.Errorf("%w (%s)", ErrAuth, e.Message)
	}
	return e
}

// Ping checks reachability and credentials.
func (c *Client) Ping(ctx context.Context) error {
	r, err := c.call(ctx, "ping", nil)
	if r != nil && r.Type != "" {
		c.ServerType = r.Type
	}
	return err
}

// ServerName is the server's name for messages: "Navidrome", or "the
// server" when it doesn't say.
func (c *Client) ServerName() string {
	switch strings.ToLower(c.ServerType) {
	case "":
		return "the server"
	case "navidrome":
		return "Navidrome"
	}
	t := c.ServerType
	return strings.ToUpper(t[:1]) + t[1:]
}

// Extensions loads OpenSubsonic extensions (empty for plain Subsonic).
func (c *Client) Extensions(ctx context.Context) (map[string]bool, error) {
	if c.exts != nil {
		return c.exts, nil
	}
	c.exts = map[string]bool{}
	r, err := c.call(ctx, "getOpenSubsonicExtensions", nil)
	if err != nil {
		if errors.Is(err, ErrAuth) {
			return nil, err
		}
		return c.exts, nil // plain Subsonic
	}
	for _, e := range r.Extensions {
		c.exts[e.Name] = true
	}
	return c.exts, nil
}

// HasExtension reports whether an extension is advertised (after Extensions()).
func (c *Client) HasExtension(name string) bool { return c.exts[name] }

// MusicFolders lists libraries.
func (c *Client) MusicFolders(ctx context.Context) ([]MusicFolder, error) {
	r, err := c.call(ctx, "getMusicFolders", nil)
	if err != nil || r.MusicFolders == nil {
		return nil, err
	}
	return r.MusicFolders.MusicFolder, nil
}

// PageSize for search3 paging.
var PageSize = 500

// LibrarySongs lists every song in a music folder via search3 paging,
// falling back to getAlbumList2 + getAlbum.
func (c *Client) LibrarySongs(ctx context.Context, folderID string) ([]Song, error) {
	var out []Song
	for off := 0; ; off += PageSize {
		p := url.Values{"query": {""}, "songCount": {strconv.Itoa(PageSize)}, "songOffset": {strconv.Itoa(off)},
			"artistCount": {"0"}, "albumCount": {"0"}}
		if folderID != "" {
			p.Set("musicFolderId", folderID)
		}
		r, err := c.call(ctx, "search3", p)
		if err != nil {
			if errors.Is(err, ErrAuth) || ctx.Err() != nil {
				return nil, err
			}
			return c.librarySongsByAlbum(ctx, folderID)
		}
		if r.SearchResult3 == nil || len(r.SearchResult3.Song) == 0 {
			if off == 0 {
				return c.librarySongsByAlbum(ctx, folderID)
			}
			return out, nil
		}
		out = append(out, r.SearchResult3.Song...)
		if len(r.SearchResult3.Song) < PageSize {
			return out, nil
		}
	}
}

func (c *Client) librarySongsByAlbum(ctx context.Context, folderID string) ([]Song, error) {
	var out []Song
	err := c.EachAlbum(ctx, "alphabeticalByName", folderID, func(a Album) (bool, error) {
		full, err := c.Album(ctx, a.ID)
		if err != nil {
			return false, err
		}
		out = append(out, full.Song...)
		return true, nil
	})
	return out, err
}

// EachAlbum pages getAlbumList2 of the given type, calling fn until it returns false.
func (c *Client) EachAlbum(ctx context.Context, typ, folderID string, fn func(Album) (bool, error)) error {
	for off := 0; ; off += PageSize {
		p := url.Values{"type": {typ}, "size": {strconv.Itoa(PageSize)}, "offset": {strconv.Itoa(off)}}
		if folderID != "" {
			p.Set("musicFolderId", folderID)
		}
		r, err := c.call(ctx, "getAlbumList2", p)
		if err != nil {
			return err
		}
		if r.AlbumList2 == nil || len(r.AlbumList2.Album) == 0 {
			return nil
		}
		for _, a := range r.AlbumList2.Album {
			more, err := fn(a)
			if err != nil || !more {
				return err
			}
		}
		if len(r.AlbumList2.Album) < PageSize || typ == "random" {
			return nil
		}
	}
}

// Album returns an album with songs.
func (c *Client) Album(ctx context.Context, id string) (*Album, error) {
	r, err := c.call(ctx, "getAlbum", url.Values{"id": {id}})
	if err != nil {
		return nil, err
	}
	if r.Album == nil {
		return nil, fmt.Errorf("getAlbum %s: empty", id)
	}
	return r.Album, nil
}

// Search returns songs matching a query.
func (c *Client) Search(ctx context.Context, q string, n int) ([]Song, error) {
	r, err := c.call(ctx, "search3", url.Values{"query": {q}, "songCount": {strconv.Itoa(n)}, "artistCount": {"0"}, "albumCount": {"0"}})
	if err != nil || r.SearchResult3 == nil {
		return nil, err
	}
	return r.SearchResult3.Song, nil
}

// Playlists lists playlists.
func (c *Client) Playlists(ctx context.Context) ([]Playlist, error) {
	r, err := c.call(ctx, "getPlaylists", nil)
	if err != nil || r.Playlists == nil {
		return nil, err
	}
	return r.Playlists.Playlist, nil
}

// Playlist returns a playlist with entries.
func (c *Client) Playlist(ctx context.Context, id string) (*Playlist, error) {
	r, err := c.call(ctx, "getPlaylist", url.Values{"id": {id}})
	if err != nil {
		return nil, err
	}
	if r.Playlist == nil {
		return nil, fmt.Errorf("getPlaylist %s: empty", id)
	}
	return r.Playlist, nil
}

// UpdatePlaylist adds songs to the end of a playlist and removes the
// songs at the given indexes (0-based, in the playlist as it is now), in
// one call: the server removes first, then adds (B1-T13).
func (c *Client) UpdatePlaylist(ctx context.Context, id string, add []string, remove []int) error {
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	p := url.Values{"playlistId": {id}}
	for _, s := range add {
		p.Add("songIdToAdd", s)
	}
	for _, i := range remove {
		p.Add("songIndexToRemove", strconv.Itoa(i))
	}
	_, err := c.call(ctx, "updatePlaylist", p)
	return err
}

// CreatePlaylist creates a playlist with songs, in order, and returns it.
// A server that doesn't return it (Subsonic before 1.14) is asked for it
// by name.
func (c *Client) CreatePlaylist(ctx context.Context, name string, songs []string) (*Playlist, error) {
	p := url.Values{"name": {name}}
	for _, s := range songs {
		p.Add("songId", s)
	}
	r, err := c.call(ctx, "createPlaylist", p)
	if err != nil {
		return nil, err
	}
	if r.Playlist != nil && r.Playlist.ID != "" {
		return r.Playlist, nil
	}
	all, err := c.Playlists(ctx)
	if err != nil {
		return nil, err
	}
	for i := len(all) - 1; i >= 0; i-- { // the newest of that name
		if all[i].Name == name {
			return &all[i], nil
		}
	}
	return nil, fmt.Errorf("createPlaylist %s: the server didn't return it", name)
}

// Starred returns starred songs.
func (c *Client) Starred(ctx context.Context) ([]Song, error) {
	r, err := c.call(ctx, "getStarred2", nil)
	if err != nil || r.Starred2 == nil {
		return nil, err
	}
	return r.Starred2.Song, nil
}

// Star stars a song.
func (c *Client) Star(ctx context.Context, id string) error {
	_, err := c.call(ctx, "star", url.Values{"id": {id}})
	return err
}

// Unstar unstars a song.
func (c *Client) Unstar(ctx context.Context, id string) error {
	_, err := c.call(ctx, "unstar", url.Values{"id": {id}})
	return err
}

// Scrobble submits a play. A zero time omits the timestamp.
func (c *Client) Scrobble(ctx context.Context, id string, at time.Time) error {
	p := url.Values{"id": {id}, "submission": {"true"}}
	if !at.IsZero() {
		p.Set("time", strconv.FormatInt(at.UnixMilli(), 10))
	}
	_, err := c.call(ctx, "scrobble", p)
	return err
}

// Lyrics returns structured lyrics (requires the songLyrics extension).
func (c *Client) Lyrics(ctx context.Context, id string) ([]StructuredLyrics, error) {
	if !c.HasExtension("songLyrics") {
		return nil, nil
	}
	r, err := c.call(ctx, "getLyricsBySongId", url.Values{"id": {id}})
	if err != nil || r.LyricsList == nil {
		return nil, err
	}
	return r.LyricsList.StructuredLyrics, nil
}

// openBinary returns the body of a binary endpoint, detecting JSON error bodies.
func (c *Client) openBinary(ctx context.Context, endpoint string, p url.Values) (_ io.ReadCloser, err error) {
	ib := &idleBody{endpoint: endpoint, idle: c.IdleTimeout}
	ctx, ib.cancel = context.WithCancel(ctx)
	if ib.idle > 0 {
		ib.t = time.AfterFunc(ib.idle, func() { ib.timedOut.Store(true); ib.cancel() })
	}
	defer func() {
		if err != nil {
			ib.stop()
			if ib.timedOut.Load() {
				err = ib.idleErr()
			}
		}
	}()
	resp, err := c.do(ctx, endpoint, p)
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/xml") {
		defer resp.Body.Close()
		var env envelope
		if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
			return nil, fmt.Errorf("%s: unexpected %s body", endpoint, ct)
		}
		if err := checkStatus(&env.R); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s: unexpected %s body", endpoint, ct)
	}
	ib.rc = resp.Body
	return ib, nil
}

// ErrIdle means the server sent nothing for IdleTimeout during a download.
var ErrIdle = errors.New("no data from the server")

// idleBody is a download's body: it fails when no data arrives for idle,
// however long the whole download takes.
type idleBody struct {
	endpoint string
	rc       io.ReadCloser
	idle     time.Duration
	t        *time.Timer
	cancel   context.CancelFunc
	timedOut atomic.Bool
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 && b.t != nil && !b.timedOut.Load() {
		b.t.Reset(b.idle)
	}
	if err != nil && err != io.EOF && b.timedOut.Load() {
		err = b.idleErr()
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.stop()
	return b.rc.Close()
}

func (b *idleBody) stop() {
	if b.t != nil {
		b.t.Stop()
	}
	b.cancel()
}

func (b *idleBody) idleErr() error {
	return fmt.Errorf("%s: %w for %s", b.endpoint, ErrIdle, b.idle)
}

// Download opens the original file.
func (c *Client) Download(ctx context.Context, id string) (io.ReadCloser, error) {
	return c.openBinary(ctx, "download", url.Values{"id": {id}})
}

// Stream opens a transcoded stream.
func (c *Client) Stream(ctx context.Context, id, format string, maxBitRate int) (io.ReadCloser, error) {
	return c.openBinary(ctx, "stream", url.Values{"id": {id}, "format": {format}, "maxBitRate": {strconv.Itoa(maxBitRate)}})
}

// CoverArt opens cover art at a given size.
func (c *Client) CoverArt(ctx context.Context, id string, size int) (io.ReadCloser, error) {
	return c.openBinary(ctx, "getCoverArt", url.Values{"id": {id}, "size": {strconv.Itoa(size)}})
}
