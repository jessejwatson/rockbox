// SPDX-License-Identifier: GPL-2.0-or-later
package known

import "quaver/internal/devsettings"

// PlayerSettings are a card's player settings: on the card when it's
// mounted (OnCard), else this computer's copy, where changes wait for the
// card's next sync (Unplugged).
type PlayerSettings interface {
	Read() (*devsettings.State, error)
	Applied() (*devsettings.Applied, error)
	Queue(changes devsettings.File) error
	Discard(names ...string) error
	// Unplugged says changes are saved on this computer, not the card.
	Unplugged() bool
}

// OnCard is a mounted card's player settings.
type OnCard string

func (m OnCard) Read() (*devsettings.State, error)      { return devsettings.Read(string(m)) }
func (m OnCard) Applied() (*devsettings.Applied, error) { return devsettings.ReadApplied(string(m)) }
func (m OnCard) Queue(f devsettings.File) error         { return devsettings.Queue(string(m), f) }
func (m OnCard) Discard(names ...string) error          { return devsettings.Discard(string(m), names...) }
func (m OnCard) Unplugged() bool                        { return false }

// Unplugged is a card's player settings while it's unplugged.
type Unplugged struct {
	R  *Registry
	ID string
}

func (u Unplugged) card() (*Card, error) {
	c, err := u.R.Get(u.ID)
	if err == nil && c == nil {
		err = errNoCard(u.ID)
	}
	return c, err
}

func (u Unplugged) Read() (*devsettings.State, error) {
	c, err := u.card()
	if err != nil {
		return nil, err
	}
	return c.PlayerState(), nil
}

// Applied is unknown while unplugged.
func (u Unplugged) Applied() (*devsettings.Applied, error) { return nil, nil }
func (u Unplugged) Queue(f devsettings.File) error         { return u.R.QueuePlayer(u.ID, f) }
func (u Unplugged) Discard(names ...string) error          { return u.R.DiscardPlayer(u.ID, names...) }
func (u Unplugged) Unplugged() bool                        { return true }

type errNoCard string

func (e errNoCard) Error() string { return "no card " + string(e) + " on this computer" }
