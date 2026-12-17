// SPDX-License-Identifier: GPL-2.0-or-later

// Package voice speaks the Daily Briefing (DB-T03): text-to-speech engines
// that run locally on the CPU, and the episode made from what they say (an
// MP3, its chapters, and its notes).
//
// The engines, best first:
//
//   - kokoro: Kokoro-82M v1.0 (int8), a neural voice that sounds natural,
//     run by sherpa-onnx's command-line tool. quaver briefing setup
//     downloads both into DataDir()/tts (~150 MB).
//   - piper: a Piper (VITS) voice, run by the same tool: much faster,
//     less natural. Its voices are downloaded one by one (~67 MB each).
//   - say: macOS's own voices (always there; the fallback on macOS),
//     among them the Australian Lee (Premium), once downloaded.
//   - espeak-ng: the Linux fallback, if it's installed (robotic).
//   - azure, google: a provider's neural voice (cloud.go), opt-in: the
//     text is sent away.
//
// Every engine writes a WAV file; the rest is Go (wav.go, mp3.go).
package voice

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Engine names.
const (
	Kokoro = "kokoro"
	Piper  = "piper"
	Say    = "say"
	Espeak = "espeak-ng"
)

// Config is the voice: the config's voice: section.
type Config struct {
	// Engine is kokoro (the default), piper, say or espeak-ng.
	Engine string `yaml:"engine,omitempty"`
	// Voice is the engine's voice id ("" for its default): quaver
	// briefing voices lists them.
	Voice string `yaml:"voice,omitempty"`
	// Rate is the speaking rate: 1 normal (0 means 1), 0.5–2.
	Rate float64 `yaml:"rate,omitempty"`
	// Region is the Azure Speech resource's (a cloud voice's).
	Region string `yaml:"region,omitempty"`
	// Consent: the briefing's text may be sent to the cloud voice's
	// provider (this computer's answer: it isn't put on the card).
	Consent bool `yaml:"cloud_consent,omitempty"`
}

// EngineName is the engine c names, kokoro if none.
func (c Config) EngineName() string {
	if c.Engine == "" {
		return Kokoro
	}
	return strings.ToLower(strings.TrimSpace(c.Engine))
}

// Speed is the rate, 1 when unset, kept within 0.5–2.
func (c Config) Speed() float64 {
	switch r := c.Rate; {
	case r <= 0:
		return 1
	case r < 0.5:
		return 0.5
	case r > 2:
		return 2
	default:
		return r
	}
}

// Info is one of an engine's voices.
type Info struct {
	ID   string
	Name string // e.g. "Heart (US English, female)"
	// Installed: its files are on this computer (always, for say and
	// espeak-ng).
	Installed bool
	// Accent is the voice's language and region, e.g. en-GB, en-AU ("" if
	// unknown): quaver briefing voices --accent.
	Accent string
	// Gender is "male", "female" or "" (unknown).
	Gender string
}

// Accent is a language tag as voices are listed: en_au, EN-AU → en-AU.
func Accent(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "_", "-")
	lang, region, ok := strings.Cut(s, "-")
	if !ok {
		return strings.ToLower(s)
	}
	if i := strings.IndexByte(region, '-'); i >= 0 {
		region = region[:i] // en-GB-x-rp → en-GB
	}
	return strings.ToLower(lang) + "-" + strings.ToUpper(region)
}

// accentNames are the accents voices' names say.
var accentNames = map[string]string{
	"en-US": "US English", "en-GB": "British English", "en-AU": "Australian English",
	"en-IE": "Irish English", "en-IN": "Indian English", "en-ZA": "South African English",
	"en-NZ": "New Zealand English", "en-SC": "Scottish English", "en-CA": "Canadian English",
}

// AccentName is "British English" for en-GB (the tag itself if unknown).
func AccentName(tag string) string {
	if n, ok := accentNames[Accent(tag)]; ok {
		return n
	}
	return tag
}

// Engine speaks text into a WAV file.
type Engine interface {
	Name() string
	// Ready is nil when the engine can speak now, or why it can't.
	Ready() error
	// Voices are its voices (the installed ones for say and espeak-ng).
	Voices(ctx context.Context) ([]Info, error)
	// DefaultVoice is the voice used when the config names none.
	DefaultVoice() string
	// Speak says text in voice at rate (1 normal) into a WAV file.
	Speak(ctx context.Context, text, voice string, rate float64, wav string) error
}

// DataDir is where quaver keeps downloaded data: QUAVER_DATA_DIR, else
// $XDG_DATA_HOME/quaver, else ~/.local/share/quaver (on macOS too, as the
// task names it, so the files are in one place on both).
func DataDir() string {
	if d := os.Getenv("QUAVER_DATA_DIR"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "quaver")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "quaver")
}

// TTSDir is where the speech engine and its voices are downloaded.
func TTSDir() string { return filepath.Join(DataDir(), "tts") }

// Engines are the engines that exist (whether they're ready or not), in
// order of preference, their files under dir (TTSDir()).
func Engines(dir string) []Engine {
	return []Engine{
		&sherpa{kind: Kokoro, dir: dir},
		&sherpa{kind: Piper, dir: dir},
		&sayEngine{},
		&espeakEngine{},
		NewCloud(Azure, nil, ""),
		NewCloud(Google, nil, ""),
	}
}

// For is the engine c names, set up as c says (a cloud voice's region and
// consent); nil if there's none.
func For(engines []Engine, c Config) Engine {
	e := Find(engines, c.EngineName())
	if ce, ok := e.(*cloudEngine); ok {
		return ce.with(c)
	}
	return e
}

// EngineNames are the engines' names, for messages.
const EngineNames = "kokoro, piper, say, espeak-ng, azure or google"

// Find is the engine named name.
func Find(engines []Engine, name string) Engine {
	for _, e := range engines {
		if e.Name() == name {
			return e
		}
	}
	return nil
}

// Choice is the engine and voice a briefing is spoken with.
type Choice struct {
	Engine Engine
	Voice  string
	Rate   float64
	// Warning says why it isn't the configured engine or voice ("" if it
	// is).
	Warning string
	// Fallback speaks the briefing if Engine fails as it speaks (a cloud
	// voice's: the network, the provider): nil, none.
	Fallback *Choice
}

// Fallback is the system voice for when the configured engine can't
// speak: say on macOS, espeak-ng elsewhere.
func Fallback(engines []Engine) Engine {
	if runtime.GOOS == "darwin" {
		return Find(engines, Say)
	}
	return Find(engines, Espeak)
}

// local is the best local voice that's ready, not skip: Kokoro, then a
// Piper voice that's downloaded, then the system's (say or espeak-ng). Of
// the voice's gender, if known: a man for a cloud Australian man (Kokoro's
// British George).
func local(engines []Engine, skip Engine, gender string, rate float64) (Choice, error) {
	var errs []string
	try := func(e Engine) bool {
		if e == nil || e == skip {
			return false
		}
		if err := e.Ready(); err != nil {
			errs = append(errs, err.Error())
			return false
		}
		return true
	}
	if e := Find(engines, Kokoro); try(e) {
		v := e.DefaultVoice()
		switch gender {
		case "male":
			v = "bm_george"
		case "female":
			v = "bf_emma"
		}
		return Choice{Engine: e, Voice: v, Rate: rate}, nil
	}
	if e := Find(engines, Piper); try(e) {
		v := e.DefaultVoice()
		if s, ok := e.(*sherpa); ok && gender != "" {
			for _, id := range s.installedPiper() {
				if d, _ := piperVoice(id); d.Gender == gender {
					v = id
					break
				}
			}
		}
		return Choice{Engine: e, Voice: v, Rate: rate}, nil
	}
	if e := Fallback(engines); try(e) {
		return Choice{Engine: e, Voice: e.DefaultVoice(), Rate: rate}, nil
	}
	if len(errs) == 0 {
		return Choice{}, errors.New("voice: no other voice")
	}
	return Choice{}, errors.New(errs[len(errs)-1])
}

// Choose picks the engine for c: the configured one if it's ready, else
// with a warning the system's voice (for a cloud voice or say, the best
// local one: Kokoro, Piper, then the system's). An error when none can speak. A
// cloud voice's choice has the local one as its Fallback.
func Choose(engines []Engine, c Config) (Choice, error) {
	e := For(engines, c)
	if e == nil {
		return Choice{}, fmt.Errorf("voice: no engine %q (%s)", c.Engine, EngineNames)
	}
	ch := Choice{Engine: e, Voice: c.Voice, Rate: c.Speed()}
	err := e.Ready()
	if err == nil && ch.Voice != "" {
		err = voiceReady(e, ch.Voice)
	}
	gender := ""
	if IsCloud(e.Name()) {
		gender = voiceGender(e, ch.Voice)
		if gender == "" {
			gender = "male" // the cloud voice is there for an Australian man
		}
	} else if e.Name() == Say && ch.Voice != "" {
		gender = sayGender(ch.Voice)
	}
	if err == nil {
		if ch.Voice == "" {
			ch.Voice = e.DefaultVoice()
		}
		if IsCloud(e.Name()) {
			if fb, ferr := local(engines, e, gender, ch.Rate); ferr == nil {
				ch.Fallback = &fb
			}
		}
		return ch, nil
	}
	var fb Choice
	var ferr error
	if IsCloud(e.Name()) || e.Name() == Say {
		// the local voice that's best (Lee on the card, on a Linux server)
		fb, ferr = local(engines, e, gender, ch.Rate)
	} else if sys := Fallback(engines); sys == nil || sys == e {
		return Choice{}, err
	} else if ferr = sys.Ready(); ferr == nil {
		fb = Choice{Engine: sys, Voice: sys.DefaultVoice(), Rate: ch.Rate}
	}
	if ferr != nil {
		return Choice{}, fmt.Errorf("%v; and the fallback voice: %v", err, ferr)
	}
	fb.Warning = fmt.Sprintf("%v: using the %s voice instead", err, fb.Engine.Name())
	return fb, nil
}

// voiceGender is a known voice's gender ("" if not known).
func voiceGender(e Engine, id string) string {
	if c, ok := e.(*cloudEngine); ok {
		for _, v := range cloudVoices[c.provider] {
			if v.ID == id {
				return v.Gender
			}
		}
	}
	return ""
}

// voiceReady is nil when the engine's voice id is installed.
func voiceReady(e Engine, id string) error {
	s, ok := e.(*sherpa)
	if !ok {
		return nil // say, espeak-ng and the cloud say when they speak
	}
	if s.kind == Kokoro {
		if _, ok := kokoroSID(id); !ok {
			return fmt.Errorf("voice: Kokoro has no voice %q (quaver briefing voices)", id)
		}
		return nil
	}
	if _, ok := piperVoice(id); !ok {
		return fmt.Errorf("voice: no Piper voice %q (quaver briefing voices)", id)
	}
	if !exists(s.piperModel(id)) {
		return fmt.Errorf("voice: the Piper voice %s isn't downloaded (quaver briefing setup --engine piper --voice %s)", id, id)
	}
	return nil
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// run runs a command, its error including the end of what it printed.
func run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, lastLines(out.String(), 3))
	}
	return nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

// ---- sherpa-onnx: Kokoro and Piper ----

// sherpa runs a model with sherpa-onnx-offline-tts.
type sherpa struct {
	kind string // Kokoro or Piper
	dir  string // TTSDir()
}

func (s *sherpa) Name() string { return s.kind }

// Tool is the sherpa-onnx tool: the downloaded one, else one on the PATH.
func (s *sherpa) tool() string {
	p := filepath.Join(s.dir, "runtime", "bin", sherpaTool)
	if exists(p) {
		return p
	}
	if p, err := exec.LookPath(sherpaTool); err == nil {
		return p
	}
	return ""
}

const sherpaTool = "sherpa-onnx-offline-tts"

func (s *sherpa) kokoroDir() string           { return filepath.Join(s.dir, "kokoro") }
func (s *sherpa) piperDir(id string) string   { return filepath.Join(s.dir, "piper", id) }
func (s *sherpa) piperModel(id string) string { return filepath.Join(s.piperDir(id), id+".onnx") }

func (s *sherpa) Ready() error {
	if s.tool() == "" {
		return fmt.Errorf("voice: the %s voice isn't set up (quaver briefing setup)", title(s.kind))
	}
	if s.kind == Kokoro {
		if !exists(filepath.Join(s.kokoroDir(), "model.int8.onnx")) {
			return errors.New("voice: the Kokoro voice isn't set up (quaver briefing setup)")
		}
		return nil
	}
	if !exists(s.piperModel(s.DefaultVoice())) && len(s.installedPiper()) == 0 {
		return errors.New("voice: no Piper voice is set up (quaver briefing setup --engine piper)")
	}
	return nil
}

func (s *sherpa) installedPiper() []string {
	var ids []string
	for _, v := range piperVoices {
		if exists(s.piperModel(v.ID)) {
			ids = append(ids, v.ID)
		}
	}
	return ids
}

func (s *sherpa) DefaultVoice() string {
	if s.kind == Kokoro {
		return "af_heart"
	}
	if exists(s.piperModel(DefaultPiper)) {
		return DefaultPiper
	}
	if ids := s.installedPiper(); len(ids) > 0 {
		return ids[0]
	}
	return DefaultPiper
}

func (s *sherpa) Voices(context.Context) ([]Info, error) {
	var out []Info
	if s.kind == Kokoro {
		ok := s.Ready() == nil
		for _, v := range kokoroVoices {
			out = append(out, v.info(ok))
		}
		return out, nil
	}
	tool := s.tool() != ""
	for _, v := range piperVoices {
		out = append(out, v.info(tool && exists(s.piperModel(v.ID))))
	}
	return out, nil
}

func (s *sherpa) Speak(ctx context.Context, text, voice string, rate float64, wav string) error {
	tool := s.tool()
	if tool == "" {
		return s.Ready()
	}
	if voice == "" {
		voice = s.DefaultVoice()
	}
	if rate <= 0 {
		rate = 1
	}
	threads := strconv.Itoa(max(1, min(4, runtime.NumCPU())))
	scale := strconv.FormatFloat(1/rate, 'f', 3, 64)
	var args []string
	if s.kind == Kokoro {
		sid, ok := kokoroSID(voice)
		if !ok {
			return fmt.Errorf("voice: Kokoro has no voice %q", voice)
		}
		d := s.kokoroDir()
		lex := "lexicon-us-en.txt"
		if strings.HasPrefix(voice, "b") { // bf_, bm_: British
			lex = "lexicon-gb-en.txt"
		}
		args = []string{
			"--kokoro-model=" + filepath.Join(d, "model.int8.onnx"),
			"--kokoro-voices=" + filepath.Join(d, "voices.bin"),
			"--kokoro-tokens=" + filepath.Join(d, "tokens.txt"),
			"--kokoro-data-dir=" + filepath.Join(d, "espeak-ng-data"),
			"--kokoro-lexicon=" + filepath.Join(d, lex),
			"--kokoro-lang=en",
			"--kokoro-length-scale=" + scale,
			"--sid=" + strconv.Itoa(sid),
		}
	} else {
		if _, ok := piperVoice(voice); !ok {
			return fmt.Errorf("voice: no Piper voice %q", voice)
		}
		d := s.piperDir(voice)
		args = []string{
			"--vits-model=" + s.piperModel(voice),
			"--vits-tokens=" + filepath.Join(d, "tokens.txt"),
			"--vits-data-dir=" + filepath.Join(d, "espeak-ng-data"),
			"--vits-length-scale=" + scale,
		}
	}
	args = append(args, "--num-threads="+threads, "--output-filename="+wav, "--", oneParagraph(text))
	return run(ctx, tool, args...)
}

// oneParagraph is text on one line (the tool takes it as an argument).
func oneParagraph(text string) string { return strings.Join(strings.Fields(text), " ") }

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

type voiceDef struct{ ID, Name, Accent, Gender string }

// info is the voice as listed.
func (v voiceDef) info(installed bool) Info {
	return Info{ID: v.ID, Name: v.Name, Installed: installed, Accent: v.Accent, Gender: v.Gender}
}

// kokoroVoices are Kokoro v1.0's English voices, in the order of their
// speaker ids (0–27) in the model's voices.bin.
var kokoroVoices = []voiceDef{
	{"af_alloy", "Alloy (US English, female)", "en-US", "female"},
	{"af_aoede", "Aoede (US English, female)", "en-US", "female"},
	{"af_bella", "Bella (US English, female)", "en-US", "female"},
	{"af_heart", "Heart (US English, female)", "en-US", "female"},
	{"af_jessica", "Jessica (US English, female)", "en-US", "female"},
	{"af_kore", "Kore (US English, female)", "en-US", "female"},
	{"af_nicole", "Nicole (US English, female)", "en-US", "female"},
	{"af_nova", "Nova (US English, female)", "en-US", "female"},
	{"af_river", "River (US English, female)", "en-US", "female"},
	{"af_sarah", "Sarah (US English, female)", "en-US", "female"},
	{"af_sky", "Sky (US English, female)", "en-US", "female"},
	{"am_adam", "Adam (US English, male)", "en-US", "male"},
	{"am_echo", "Echo (US English, male)", "en-US", "male"},
	{"am_eric", "Eric (US English, male)", "en-US", "male"},
	{"am_fenrir", "Fenrir (US English, male)", "en-US", "male"},
	{"am_liam", "Liam (US English, male)", "en-US", "male"},
	{"am_michael", "Michael (US English, male)", "en-US", "male"},
	{"am_onyx", "Onyx (US English, male)", "en-US", "male"},
	{"am_puck", "Puck (US English, male)", "en-US", "male"},
	{"am_santa", "Santa (US English, male)", "en-US", "male"},
	{"bf_alice", "Alice (British English, female)", "en-GB", "female"},
	{"bf_emma", "Emma (British English, female)", "en-GB", "female"},
	{"bf_isabella", "Isabella (British English, female)", "en-GB", "female"},
	{"bf_lily", "Lily (British English, female)", "en-GB", "female"},
	{"bm_daniel", "Daniel (British English, male)", "en-GB", "male"},
	{"bm_fable", "Fable (British English, male)", "en-GB", "male"},
	{"bm_george", "George (British English, male)", "en-GB", "male"},
	{"bm_lewis", "Lewis (British English, male)", "en-GB", "male"},
}

func kokoroSID(id string) (int, bool) {
	for i, v := range kokoroVoices {
		if v.ID == id {
			return i, true
		}
	}
	return 0, false
}

// DefaultPiper is the Piper voice setup downloads unless told another.
const DefaultPiper = "en_US-lessac-medium"

// piperVoices are the Piper voices setup offers (sherpa-onnx's builds of
// them).
var piperVoices = []voiceDef{
	{"en_US-lessac-medium", "Lessac (US English, female)", "en-US", "female"},
	{"en_US-amy-medium", "Amy (US English, female)", "en-US", "female"},
	{"en_US-ryan-medium", "Ryan (US English, male)", "en-US", "male"},
	{"en_GB-alan-medium", "Alan (British English, male)", "en-GB", "male"},
	{"en_GB-northern_english_male-medium", "Northern English male (British English, male)", "en-GB", "male"},
	{"en_GB-jenny_dioco-medium", "Jenny (British English, female)", "en-GB", "female"},
	{"en_GB-cori-medium", "Cori (British English, female)", "en-GB", "female"},
}

func piperVoice(id string) (voiceDef, bool) {
	for _, v := range piperVoices {
		if v.ID == id {
			return v, true
		}
	}
	return voiceDef{}, false
}

// ---- macOS say ----

type sayEngine struct{}

func (*sayEngine) Name() string         { return Say }
func (*sayEngine) DefaultVoice() string { return "" } // the system's voice

func (*sayEngine) Ready() error {
	if _, err := exec.LookPath("say"); err != nil {
		return errors.New("voice: say isn't here (it's macOS's)")
	}
	return nil
}

func (e *sayEngine) Voices(ctx context.Context) ([]Info, error) {
	if err := e.Ready(); err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "say", "-v", "?").Output()
	if err != nil {
		return nil, fmt.Errorf("say -v ?: %w", err)
	}
	return parseSayVoices(string(out)), nil
}

// parseSayVoices reads say -v ?: "Name   lang_REGION   # sample", where a
// name may have spaces and a parenthesised variant ("Lee (Premium)",
// "Eddy (English (UK))"). English voices only.
func parseSayVoices(s string) []Info {
	var out []Info
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		lang := f[len(f)-1]
		if !strings.HasPrefix(lang, "en_") && !strings.HasPrefix(lang, "en-") {
			continue
		}
		name := strings.Join(f[:len(f)-1], " ")
		acc := Accent(lang)
		g := sayGender(name)
		label := name + " (" + AccentName(acc)
		if g != "" {
			label += ", " + g
		}
		out = append(out, Info{ID: name, Name: label + ")", Installed: true, Accent: acc, Gender: g})
	}
	return out
}

// sayGenders are the genders of macOS's English voices (say doesn't
// say), by name without its variant.
var sayGenders = map[string]string{
	// en-AU
	"Lee": "male", "Gordon": "male", "Karen": "female", "Catherine": "female",
	// en-GB
	"Daniel": "male", "Oliver": "male", "Arthur": "male", "Jamie": "male", "Kate": "female",
	"Serena": "female", "Stephanie": "female", "Martha": "female",
	// en-US
	"Alex": "male", "Fred": "male", "Tom": "male", "Evan": "male", "Nathan": "male", "Aaron": "male",
	"Ralph": "male", "Junior": "male", "Samantha": "female", "Ava": "female", "Allison": "female",
	"Susan": "female", "Zoe": "female", "Joelle": "female", "Noelle": "female", "Nicky": "female",
	"Kathy": "female", "Victoria": "female",
	// others
	"Moira": "female", "Fiona": "female", "Tessa": "female", "Veena": "female", "Rishi": "male",
}

func sayGender(name string) string {
	base, _, _ := strings.Cut(name, " (")
	return sayGenders[base]
}

// SayPremiumHelp says how to get macOS's better voices, e.g. the
// Australian Lee (Premium).
const SayPremiumHelp = "More macOS voices (Lee, Australian English, male, is best as Premium): System Settings → " +
	"Accessibility → Spoken Content → System voice → Manage Voices… → English (Australia) → Lee (Premium). " +
	"It's then listed here (quaver briefing voices --engine say)."

func (e *sayEngine) Speak(ctx context.Context, text, voice string, rate float64, wav string) error {
	if err := e.Ready(); err != nil {
		return err
	}
	f, err := textFile(wav, text)
	if err != nil {
		return err
	}
	defer os.Remove(f)
	args := []string{"-o", wav, "--file-format=WAVE", "--data-format=LEI16@" + strconv.Itoa(SampleRate),
		"-r", strconv.Itoa(int(175 * rate)), "-f", f}
	if voice != "" {
		args = append([]string{"-v", voice}, args...)
	}
	return run(ctx, "say", args...)
}

// textFile writes the text next to the WAV (say and espeak-ng read it
// from a file, so it's never taken for an option).
func textFile(wav, text string) (string, error) {
	p := strings.TrimSuffix(wav, filepath.Ext(wav)) + ".txt"
	return p, os.WriteFile(p, []byte(text+"\n"), 0o600)
}

// ---- espeak-ng ----

type espeakEngine struct{}

func (*espeakEngine) Name() string         { return Espeak }
func (*espeakEngine) DefaultVoice() string { return "en-us" }

func (*espeakEngine) Ready() error {
	if _, err := exec.LookPath("espeak-ng"); err != nil {
		return errors.New("voice: espeak-ng isn't installed (e.g. sudo apt install espeak-ng)")
	}
	return nil
}

func (e *espeakEngine) Voices(ctx context.Context) ([]Info, error) {
	if err := e.Ready(); err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "espeak-ng", "--voices=en").Output()
	if err != nil {
		return nil, fmt.Errorf("espeak-ng --voices: %w", err)
	}
	return parseEspeakVoices(string(out)), nil
}

// parseEspeakVoices reads espeak-ng --voices: "Pty Language Age/Gender
// VoiceName File Other", one voice a line after the header.
func parseEspeakVoices(s string) []Info {
	var out []Info
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || f[0] == "Pty" || seen[f[1]] {
			continue
		}
		seen[f[1]] = true
		g := ""
		switch {
		case strings.HasSuffix(f[2], "M"):
			g = "male"
		case strings.HasSuffix(f[2], "F"):
			g = "female"
		}
		acc := Accent(f[1])
		if f[1] == "en" || f[1] == "en-gb-x-rp" {
			acc = "en-GB"
		}
		out = append(out, Info{ID: f[1], Name: strings.ReplaceAll(f[3], "_", " "), Installed: true, Accent: acc, Gender: g})
	}
	return out
}

func (e *espeakEngine) Speak(ctx context.Context, text, voice string, rate float64, wav string) error {
	if err := e.Ready(); err != nil {
		return err
	}
	if voice == "" {
		voice = e.DefaultVoice()
	}
	f, err := textFile(wav, text)
	if err != nil {
		return err
	}
	defer os.Remove(f)
	return run(ctx, "espeak-ng", "-v", voice, "-s", strconv.Itoa(int(175*rate)), "-w", wav, "-f", f)
}
