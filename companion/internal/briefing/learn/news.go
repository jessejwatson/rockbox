// SPDX-License-Identifier: GPL-2.0-or-later

package learn

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"quaver/internal/config"
)

// BSA-T06: the news learner. Each chapter line of the briefing log is
// found in its episode's stories sidecar (BSA-T03); a story's keys (its
// feed, its categories, a few words of its headline) are scored by how it
// was heard. The briefing's news fetch ranks new stories by those scores
// (NewsView), and leaves out the stories already told (SeenStories).

func init() { Register("news", LearnNews, KindChapter) }

// BriefingDir is the briefing's folder on the card (sync.BriefingShow's,
// which this package can't import).
const BriefingDir = "Podcasts/Daily Briefing"

// StoriesSuffix ends an episode's stories sidecar, in place of ".mp3".
const StoriesSuffix = ".stories.json"

// Story is one entry of an episode's stories sidecar
// (sync.BriefingStory, read here without importing sync).
type Story struct {
	Chapter    int      `json:"chapter"`
	Section    string   `json:"section"`
	Feed       string   `json:"feed"`
	Source     string   `json:"source,omitempty"`
	Title      string   `json:"title"`
	URL        string   `json:"url,omitempty"`
	Categories []string `json:"categories,omitempty"`
	Published  string   `json:"published,omitempty"`
}

// ReadStories reads a stories sidecar; no file is none.
func ReadStories(file string) ([]Story, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st []Story
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	return st, nil
}

// How much a chapter moves its story's keys.
const (
	NewsHeardDelta  = 1.0  // heard to the end (or nearly)
	NewsSkipDelta   = -1.0 // skipped early
	NewsReplayDelta = 2.0  // gone back to: wanted again
	NewsHeardFrac   = 0.85 // a skip this far in counts as heard
	NewsEarlyFrac   = 0.20 // a skip before this far in is a skip
	NewsEarlySkip   = 8 * time.Second
)

// ChapterDelta is what a chapter line says of its story: up when heard
// to the end (or skipped after NewsHeardFrac), down when skipped in its first
// NewsEarlyFrac or NewsEarlySkip, up strongly when gone back to; 0 for a stop, or
// a skip half way (no opinion).
func ChapterDelta(c Chapter) float64 {
	switch c.How {
	case HowEnd:
		return NewsHeardDelta
	case HowBack:
		return NewsReplayDelta
	case HowSkip:
		frac := 0.0
		if c.Length > 0 {
			frac = float64(c.Listened) / float64(c.Length)
		}
		switch {
		case c.Listened < NewsEarlySkip || frac < NewsEarlyFrac:
			return NewsSkipDelta
		case frac >= NewsHeardFrac:
			return NewsHeardDelta
		}
	}
	return 0
}

// A NewsKey is one thing a story is scored by.
type NewsKey struct {
	Key   string // "feed:<url>", "cat:<category>", "word:<word>"
	Label string // for the reason: "stories from Hunter News", "crypto stories"
}

// NewsKeyLabel is a news key's label, worded by NewsKeys (one source of
// wording for the reasons and the learned screen, BSA-T14). source names a
// "feed:" key's feed. ok is false for a key that isn't a news key.
func NewsKeyLabel(key, source string) (label string, ok bool) {
	kind, val, _ := strings.Cut(key, ":")
	if val == "" {
		return "", false
	}
	var keys []NewsKey
	switch kind {
	case "feed":
		keys = NewsKeys(val, source, nil, "")
	case "cat":
		keys = NewsKeys("", "", []string{val}, "")
	case "word":
		keys = NewsKeys("", "", nil, val)
	default:
		return "", false
	}
	for _, k := range keys {
		if k.Key == key {
			return k.Label, true
		}
	}
	return key, true // one NewsKeys wouldn't make now (a word since dropped)
}

// MaxTitleWords is how many of a headline's words are keys.
const MaxTitleWords = 4

// NewsKeys are a story's keys: its feed's URL, each category (lower
// case), and up to MaxTitleWords significant words of its title (stop
// words, numbers and short words out; the longest, in order).
func NewsKeys(feed, source string, categories []string, title string) []NewsKey {
	var out []NewsKey
	if feed != "" {
		name := source
		if name == "" {
			name = feed
		}
		out = append(out, NewsKey{"feed:" + feed, "stories from " + name})
	}
	seen := map[string]bool{}
	for _, c := range categories {
		c = strings.ToLower(strings.Join(strings.Fields(c), " "))
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, NewsKey{"cat:" + c, c + " stories"})
		}
	}
	for _, w := range TitleWords(title, MaxTitleWords) {
		out = append(out, NewsKey{"word:" + w, "stories with “" + w + "” in the headline"})
	}
	return out
}

// TitleWords are a headline's significant words, lower case: no stop
// words, numbers or words under 3 letters, each once; at most max (0: all)
// of them, the longest kept, in the headline's order.
func TitleWords(title string, max int) []string {
	var words []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’'
	}) {
		w = strings.TrimSuffix(strings.TrimSuffix(strings.Trim(w, "'’"), "'s"), "’s")
		if len([]rune(w)) < 3 || stopWords[w] || seen[w] || strings.IndexFunc(w, unicode.IsLetter) < 0 {
			continue
		}
		seen[w] = true
		words = append(words, w)
	}
	if max <= 0 || len(words) <= max {
		return words
	}
	byLen := append([]string(nil), words...)
	sort.SliceStable(byLen, func(i, j int) bool { return len([]rune(byLen[i])) > len([]rune(byLen[j])) })
	keep := map[string]bool{}
	for _, w := range byLen[:max] {
		keep[w] = true
	}
	out := words[:0:0]
	for _, w := range words {
		if keep[w] {
			out = append(out, w)
		}
	}
	return out
}

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`the and for are but not you all any can had her was one our out has him his how its may new now old see two who boy did get let put say she too use
		that with this from they will have been were what when your which their there about would these other into more some than then them could after over also
		says said say just like most only very back first year years being where while still before because those under again since what's here's it's
		who's than ever even many much make makes made off down why way per amid via set sets gets top new news report reports update live
		day days week today tomorrow yesterday monday tuesday wednesday thursday friday saturday sunday`) {
		m[w] = true
	}
	return m
}()

// reasonRe reads the counts a reason starts with (reasonText's).
var reasonRe = regexp.MustCompile(`^skipped (\d+) of (\d+)\b.*?(?:, gone back to (\d+))?$`)

// reasonText is a key's readable reason: of the n chapters learned from,
// how many were skipped, and gone back to.
func reasonText(skipped, n, back int, label string) string {
	s := fmt.Sprintf("skipped %d of %d %s", skipped, n, label)
	if back > 0 {
		s += fmt.Sprintf(", gone back to %d", back)
	}
	return s
}

// reasonCounts are the counts in a reason reasonText wrote (0s for any
// other).
func reasonCounts(r string) (skipped, n, back int) {
	m := reasonRe.FindStringSubmatch(r)
	if m == nil {
		return 0, 0, 0
	}
	skipped, _ = strconv.Atoi(m[1])
	n, _ = strconv.Atoi(m[2])
	back, _ = strconv.Atoi(m[3])
	return
}

// LearnNews is the news learner: every chapter that is a story (its
// episode's sidecar names it) moves its keys by ChapterDelta, with the
// key's tally as its reason; then every story in the card's sidecars is
// recorded as told (MarkTold). A chapter of an episode whose sidecar is
// gone, or that isn't a story, is passed over.
func LearnNews(log *Log, p *Preferences, now time.Time) error {
	if log.Mount == "" {
		return nil
	}
	sidecars := map[string][]Story{}
	var errs []error
	stories := func(episode string) []Story {
		if st, ok := sidecars[episode]; ok {
			return st
		}
		st, err := ReadStories(filepath.Join(log.Mount, BriefingDir, SidecarName(episode)))
		if err != nil {
			errs = append(errs, err)
		}
		sidecars[episode] = st
		return st
	}
	for _, c := range log.Chapters {
		d := ChapterDelta(c)
		if d == 0 {
			continue
		}
		for _, s := range stories(c.Episode) {
			if s.Chapter != c.Index {
				continue
			}
			for _, k := range NewsKeys(s.Feed, s.Source, s.Categories, s.Title) {
				skipped, n, back := 0, 0, 0
				if sc := p.News[k.Key]; sc != nil {
					skipped, n, back = reasonCounts(sc.Reason)
				}
				n++
				if d < 0 {
					skipped++
				}
				if c.How == HowBack {
					back++
				}
				p.News.Bump(k.Key, d, reasonText(skipped, n, back, k.Label), now)
			}
		}
	}
	// every story on the card was told (the learner runs before the next
	// briefing replaces them)
	ents, err := os.ReadDir(filepath.Join(log.Mount, BriefingDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), StoriesSuffix) {
			continue
		}
		st, err := ReadStories(filepath.Join(log.Mount, BriefingDir, e.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, s := range st {
			p.MarkTold(s.URL, s.Title, now)
		}
	}
	p.PruneTold(now)
	return errors.Join(errs...)
}

// SidecarName is an episode's stories sidecar's name ("2026-12-17 Daily
// Briefing.mp3" → "2026-12-17 Daily Briefing.stories.json").
func SidecarName(episode string) string {
	return strings.TrimSuffix(episode, path.Ext(episode)) + StoriesSuffix
}

// SeenDays is how long a told story is remembered (seen_stories).
const SeenDays = 7

// MarkTold records a story as told at now: its link and its normalised
// title, each a seen_stories entry "<YYYY-MM-DD> link:<url>" or
// "<YYYY-MM-DD> title:<words>"; one already there keeps its date.
func (p *Preferences) MarkTold(link, title string, now time.Time) {
	have := map[string]bool{}
	for _, e := range p.SeenStories {
		if _, k, ok := strings.Cut(e, " "); ok {
			have[k] = true
		}
	}
	day := now.UTC().Format("2006-01-02")
	for _, k := range toldKeys(link, title) {
		if !have[k] {
			have[k] = true
			p.SeenStories = append(p.SeenStories, day+" "+k)
		}
	}
}

// PruneTold forgets the stories told more than SeenDays ago, and entries
// it can't read.
func (p *Preferences) PruneTold(now time.Time) {
	cut := now.UTC().AddDate(0, 0, -SeenDays).Format("2006-01-02")
	kept := p.SeenStories[:0]
	for _, e := range p.SeenStories {
		day, _, ok := strings.Cut(e, " ")
		if _, err := time.Parse("2006-01-02", day); ok && err == nil && day >= cut {
			kept = append(kept, e)
		}
	}
	p.SeenStories = kept
}

func toldKeys(link, title string) []string {
	var out []string
	if link = strings.TrimSpace(link); link != "" {
		out = append(out, "link:"+link)
	}
	if t := NormTitle(title); t != "" {
		out = append(out, "title:"+t)
	}
	return out
}

// NormTitle is a headline for comparing: lower case, its letters and
// digits only, single spaces.
func NormTitle(title string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// SameStory reports whether two headlines are one story told by two feeds:
// the same normalised title, or significant words mostly shared (at least
// DupMinWords of them, and DupOverlap of the shorter headline's).
func SameStory(a, b string) bool {
	na, nb := NormTitle(a), NormTitle(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	wa, wb := TitleWords(a, 0), TitleWords(b, 0)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	in := map[string]bool{}
	for _, w := range wa {
		in[w] = true
	}
	shared := 0
	for _, w := range wb {
		if in[w] {
			shared++
		}
	}
	return shared >= DupMinWords && float64(shared) >= DupOverlap*float64(min(len(wa), len(wb)))
}

// Two headlines are one story when they share at least DupMinWords
// significant words, and DupOverlap of the shorter one's.
const (
	DupMinWords = 3
	DupOverlap  = 0.6
)

// NewsView is what the news fetch needs of the preferences at a time:
// the stories' scores and the stories told.
type NewsView struct {
	Scores Scores
	now    time.Time
	told   map[string]bool
	last   time.Time // the day the last story was told (zero: none)
}

// NewsView is p's news at now (nil p: an empty one).
func (p *Preferences) NewsView(now time.Time) *NewsView {
	v := &NewsView{Scores: Scores{}, now: now, told: map[string]bool{}}
	if p == nil {
		return v
	}
	v.Scores = p.News
	for _, e := range p.SeenStories {
		day, k, ok := strings.Cut(e, " ")
		t, err := time.Parse("2006-01-02", day)
		if !ok || err != nil {
			continue
		}
		v.told[k] = true
		if t.After(v.last) {
			v.last = t
		}
	}
	return v
}

// Told reports whether a story was told in an earlier briefing (by its
// link or its normalised title).
func (v *NewsView) Told(link, title string) bool {
	if v == nil {
		return false
	}
	for _, k := range toldKeys(link, title) {
		if v.told[k] {
			return true
		}
	}
	return false
}

// LastTold is the day (UTC midnight) a story was last told, zero if none
// is remembered.
func (v *NewsView) LastTold() time.Time {
	if v == nil {
		return time.Time{}
	}
	return v.last
}

// Score is a story's score: the sum of its keys' (decayed; an unknown key
// is 0). If any key was set by the person (manual), those alone count:
// what they chose wins over what was learned. known is how many of its
// keys have been learned or set.
func (v *NewsView) Score(feed string, categories []string, title string) (score float64, known int) {
	if v == nil {
		return 0, 0
	}
	var learned, manual float64
	anyManual := false
	for _, k := range NewsKeys(feed, "", categories, title) {
		sc := v.Scores[k.Key]
		if sc == nil {
			continue
		}
		known++
		if sc.Manual {
			anyManual = true
			manual += sc.Value
			continue
		}
		learned += sc.Decayed(v.now)
	}
	if anyManual {
		return round2(manual), known
	}
	return round2(learned), known
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// CopyPath is this computer's copy of the last card's preferences, for a
// briefing made away from the card (scheduled ahead, a preview).
func CopyPath() string { return filepath.Join(config.Dir(), "briefing-preferences.json") }

// SaveCopy writes p as this computer's copy (CopyPath).
func (p *Preferences) SaveCopy() error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(CopyPath()), 0o755); err != nil {
		return err
	}
	return config.WriteAtomic(CopyPath(), append(b, '\n'), 0o600)
}

// LoadCopy reads this computer's copy: none (or one it can't read) is
// empty preferences.
func LoadCopy() *Preferences {
	b, err := os.ReadFile(CopyPath())
	if err != nil {
		return New()
	}
	p := &Preferences{}
	if json.Unmarshal(b, p) != nil || p.Version > Version {
		return New()
	}
	return p
}
