// SPDX-License-Identifier: GPL-2.0-or-later

package briefing

import "context"

// NewVoice makes the configured voice (DB-T03 sets it in its package's
// init), for the TUI's "play a sample" and the episode. nil: no voices in
// this version.
var NewVoice func(VoiceConfig) (Voice, error)

// Voices lists the voices that can be chosen for the config's engine
// (DB-T03 sets it): each one's ID (VoiceConfig.ID) and a label ("Amy,
// English (US), local"). nil, or an empty list: the ID is typed in.
var Voices func(ctx context.Context, vc VoiceConfig) ([]VoiceChoice, error)

// VoiceChoice is one voice to choose from.
type VoiceChoice struct {
	ID, Label string
}

// SampleText is what "play a sample" says.
const SampleText = "Good morning. Here's your briefing for today. Expect a top of 24 degrees, with a light breeze."
