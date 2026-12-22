// SPDX-License-Identifier: GPL-2.0-or-later

package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"quaver/internal/briefing"
)

// The reply's schema is built per briefing from the facts (BSA-T15): the
// exact ids the model may write, in the order they're said. A small model
// (phi4-mini) given only a prompt sentence wrote a news section as one
// entry; with the story ids in the schema, Ollama's constrained output
// (format) and Anthropic's structured outputs make it write each story:
// one object keyed by id.
// The OpenAI-compatible provider has no schema (json_object mode): the
// user prompt lists the same ids (replyShapeText).

// entry is one id the reply may have.
type entry struct {
	ID       string
	Required bool // missing() flags it when absent
	LeadIn   bool // a news section's optional few words before its stories
}

// entries are the ids of a briefing's reply, in the order they're said:
// intro, each section (a news section's optional lead-in, then each
// story's StoryID), outro. Required are the intro and outro, a section
// with items, and every story of a news section that isn't relevant_only
// or instructed: what missing() checks for. A relevant_only or instructed
// section's stories are optional (it may leave some out; missing() asks
// for them only if it leaves out all, which a schema can't say).
func entries(f briefing.Facts) []entry {
	out := []entry{{ID: briefing.IntroID, Required: true}}
	for _, s := range f.Sections {
		if !briefing.HasStories(s) {
			out = append(out, entry{ID: s.ID, Required: len(s.Items) > 0})
			continue
		}
		out = append(out, entry{ID: s.ID, LeadIn: true})
		all := !s.RelevantOnly && s.Instruction == ""
		for i := range s.Items {
			out = append(out, entry{ID: briefing.StoryID(s.ID, i), Required: all})
		}
	}
	return append(out, entry{ID: briefing.OutroID, Required: true})
}

// replySchema is the reply's JSON schema for these facts: one object
// whose properties are the entry ids, in the order they're said, each a
// string, nothing else allowed. (An array of {id,text} with the id an enum
// was tried too: on phi4-mini it read each story's fields out, and a
// retry hit Ollama's token repeat limit.)
func replySchema(f briefing.Facts) map[string]any {
	var props orderedProps
	required := []any{}
	for _, e := range entries(f) {
		props = append(props, prop{e.ID, map[string]any{"type": "string"}})
		if e.Required {
			required = append(required, e.ID)
		}
	}
	return map[string]any{
		"type":                 "object",
		"properties":           props,
		"required":             required,
		"additionalProperties": false,
	}
}

// replyShapeText describes the reply's shape with these facts' ids, for
// the user prompt: the one description every provider gets, and all the
// OpenAI-compatible one has.
func replyShapeText(f briefing.Facts) string {
	var ids []string
	for _, e := range entries(f) {
		q := fmt.Sprintf("%q", e.ID)
		switch {
		case e.LeadIn:
			q += " (optional lead-in, a few words)"
		case !e.Required:
			q += " (optional)"
		}
		ids = append(ids, q)
	}
	list := strings.Join(ids, ", ")
	return "Reply with JSON only: one object whose keys are these ids, in this order, each with its text as a string: " + list +
		`. Each news story has its own key; a story is never inside another entry. Leave out an optional key to skip it.`
}

// prop is one schema property; orderedProps keeps them in order in the
// JSON (a map would sort them), so a constrained model writes the
// entries in the order they're said.
type prop struct {
	Name   string
	Schema any
}

type orderedProps []prop

func (ps orderedProps) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range ps {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(p.Name)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(p.Schema)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// replyTexts reads a reply: one object of id → text, or the shape asked
// for before BSA-T15, {"sections":[{id,text}]}, which a model without the
// schema (OpenAI-compatible) may still send. In that, the first of an id
// wins. Values that aren't strings are passed over.
func replyTexts(text string) (map[string]string, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, err
	}
	texts := map[string]string{}
	if secs, ok := raw["sections"]; ok && bytes.HasPrefix(bytes.TrimSpace(secs), []byte("[")) {
		var r reply
		if err := json.Unmarshal([]byte(text), &r); err != nil {
			return nil, err
		}
		for _, s := range r.Sections {
			if t := strings.TrimSpace(s.Text); t != "" {
				if _, dup := texts[s.ID]; !dup {
					texts[s.ID] = t
				}
			}
		}
		return texts, nil
	}
	for id, v := range raw {
		var s string
		if json.Unmarshal(v, &s) != nil {
			continue
		}
		if t := strings.TrimSpace(s); t != "" {
			texts[id] = t
		}
	}
	return texts, nil
}
