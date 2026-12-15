// SPDX-License-Identifier: GPL-2.0-or-later
package podcast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
)

// DownloadTo downloads u to dst (B1-T40). A failure on the host's side (an
// HTTP error, the connection, a body cut short) is a *HostError; dst is
// removed on any failure.
func DownloadTo(ctx context.Context, hc *http.Client, u, dst string) (int64, error) {
	resp, err := Get(ctx, hc, u)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	f, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, resp.Body)
	var rerr error
	if err != nil {
		var pe *os.PathError
		if !errors.As(err, &pe) && ctx.Err() == nil { // reading the body failed: the host's side
			rerr = &HostError{URL: u, Err: err}
		}
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if rerr != nil {
			return 0, rerr
		}
		return 0, err
	}
	if resp.ContentLength > 0 && n < resp.ContentLength {
		os.Remove(dst)
		return 0, &HostError{URL: u, Err: fmt.Errorf("the download stopped at %d of %d bytes", n, resp.ContentLength)}
	}
	return n, nil
}
