// SPDX-License-Identifier: GPL-2.0-or-later

package sounds

// Pack is the nature pack's sounds (Group Nature), for SFS-T03 to fill in;
// none until then. It's asked each time the sounds are listed, so it
// answers from what's built in or cached, never from the network: a pack
// that isn't downloaded yet is listed with its sizes and Cached false, and
// each Sound's File downloads it. An error is shown with the list; the
// other sounds still work.
func Pack() ([]Sound, error) { return nil, nil }
