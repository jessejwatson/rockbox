package kids

import (
	"bufio"
	"bytes"
	"os"
	"strings"
)

// MixesFile is the player's saved Sound Mixes (SM-T02), in /.quaver: the
// player keeps it, a sync copies it as it is.
const MixesFile = "mixes.cfg"

// MixNames are the names of the mixes saved on the card at mount, in the
// player's order (SM-T10: what Kids Mode can allow). No file: none. The
// format is the player's (docs/quaver/DESIGN.md, "Sound Mixes: the saved
// mixes"): a line a mix, "name|file:level|...", with \ | : # escaped by a
// backslash, \n and \r for line ends; # starts a comment; a BOM and CRLF
// are fine; a line without a name is skipped. Only the name is read.
func MixNames(mount string) ([]string, error) {
	b, err := os.ReadFile(cardPath(mount, MixesFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || line[0] == '#' {
			continue
		}
		if name := mixName(line); name != "" {
			out = append(out, name)
		}
	}
	return out, sc.Err()
}

// mixName is a line's first field, unescaped: up to the first "|" that
// isn't escaped.
func mixName(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '|':
			return b.String()
		case c == '\\' && i+1 < len(line):
			i++
			switch line[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteByte(line[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
