// SPDX-License-Identifier: GPL-2.0-or-later

package vault

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MinPassphrase is the shortest passphrase, in characters. Whoever has the
// card can try as many as they like.
const MinPassphrase = 12

// GeneratedWords is how many words a generated passphrase has: 66 bits.
const GeneratedWords = 6

// words.txt is BIP-39's English word list (MIT licensed): 2048 words of 3
// to 8 letters, no two with the same first four.
//
//go:embed words.txt
var wordList string

// normal is a passphrase as the key is made from it: é is the same typed
// on a Mac and on Linux.
func normal(p string) string { return norm.NFC.String(p) }

// CheckPassphrase says whether a new passphrase will do.
func CheckPassphrase(p string) error {
	if n := utf8.RuneCountInString(strings.TrimSpace(normal(p))); n < MinPassphrase {
		return fmt.Errorf("the passphrase is too short: use at least %d characters, several words for example", MinPassphrase)
	}
	return nil
}

// Generate makes a passphrase of random words.
func Generate() string {
	words := strings.Fields(wordList)
	out := make([]string, GeneratedWords)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
		if err != nil {
			panic(err) // as in random
		}
		out[i] = words[n.Int64()]
	}
	return strings.Join(out, " ")
}
