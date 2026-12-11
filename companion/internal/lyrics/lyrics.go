// SPDX-License-Identifier: GPL-2.0-or-later

// Package lyrics converts OpenSubsonic structured lyrics to .lrc text.
package lyrics

import (
	"fmt"
	"strings"

	"quaver/internal/subsonic"
)

// Pick chooses the best lyrics set: synced first, then any with lines.
func Pick(ls []subsonic.StructuredLyrics) *subsonic.StructuredLyrics {
	var best *subsonic.StructuredLyrics
	for i := range ls {
		if len(ls[i].Line) == 0 {
			continue
		}
		if best == nil || (ls[i].Synced && !best.Synced) {
			best = &ls[i]
		}
	}
	return best
}

// LRC renders lyrics; unsynced lines are written without timestamps.
func LRC(l *subsonic.StructuredLyrics) string {
	var b strings.Builder
	for _, ln := range l.Line {
		if l.Synced && ln.Start != nil {
			ms := *ln.Start
			fmt.Fprintf(&b, "[%02d:%02d.%02d]", ms/60000, ms/1000%60, ms%1000/10)
		}
		b.WriteString(ln.Value)
		b.WriteByte('\n')
	}
	return b.String()
}
