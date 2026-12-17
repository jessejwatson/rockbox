// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/podcast"
)

func tone(rate int, secs float64) PCM {
	n := int(secs * float64(rate))
	s := make([]int16, n)
	for i := range s {
		s[i] = int16(10000 * math.Sin(2*math.Pi*300*float64(i)/float64(rate)))
	}
	return PCM{Rate: rate, Samples: s}
}

func TestWAVRoundTrip(t *testing.T) {
	p := tone(22050, 0.5)
	var buf bytes.Buffer
	if err := EncodeWAV(&buf, p); err != nil {
		t.Fatal(err)
	}
	q, err := DecodeWAV(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if q.Rate != 22050 || len(q.Samples) != len(p.Samples) || q.Samples[100] != p.Samples[100] {
		t.Fatalf("rate %d, %d samples", q.Rate, len(q.Samples))
	}
}

// A stereo float WAV with an extra chunk and a streamed (0) data size, as
// some tools write, reads as mono.
func TestWAVStereoFloat(t *testing.T) {
	var b bytes.Buffer
	le := func(v any) {
		switch x := v.(type) {
		case uint16:
			b.Write([]byte{byte(x), byte(x >> 8)})
		case uint32:
			b.Write([]byte{byte(x), byte(x >> 8), byte(x >> 16), byte(x >> 24)})
		}
	}
	b.WriteString("RIFF")
	le(uint32(0))
	b.WriteString("WAVE")
	b.WriteString("LIST")
	le(uint32(3))
	b.Write([]byte{1, 2, 3, 0}) // odd size, padded
	b.WriteString("fmt ")
	le(uint32(16))
	le(uint16(3))
	le(uint16(2))
	le(uint32(16000))
	le(uint32(16000 * 8))
	le(uint16(8))
	le(uint16(32))
	b.WriteString("data")
	le(uint32(0))
	for _, v := range []float32{0.5, -0.5, 0.5, 0.5} {
		le(math.Float32bits(v))
	}
	p, err := DecodeWAV(&b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Rate != 16000 || len(p.Samples) != 2 || p.Samples[0] != 0 || p.Samples[1] != 16384 {
		t.Fatalf("%+v", p)
	}
	if _, err := DecodeWAV(strings.NewReader("RIFF\x00\x00\x00\x00WAVEdata\x00\x00\x00\x00")); err == nil {
		t.Fatal("data before fmt read")
	}
}

func TestResample(t *testing.T) {
	for _, from := range []int{16000, 22050, 44100, 48000} {
		p := Resample(tone(from, 1), SampleRate)
		if p.Rate != SampleRate || math.Abs(float64(len(p.Samples)-SampleRate)) > 2 {
			t.Fatalf("%d Hz: %d samples", from, len(p.Samples))
		}
		// the 300 Hz tone keeps its level
		var peak int16
		for _, s := range p.Samples[1000:2000] {
			peak = max(peak, s)
		}
		if peak < 9000 || peak > 10500 {
			t.Fatalf("%d Hz: peak %d", from, peak)
		}
	}
}

func TestTrimSilence(t *testing.T) {
	s := append(append(make([]int16, 24000), tone(SampleRate, 1).Samples...), make([]int16, 12000)...)
	p := TrimSilence(PCM{Rate: SampleRate, Samples: s}, 0.1)
	if want := 24000 + 2400 + 2400; math.Abs(float64(len(p.Samples)-want)) > 50 {
		t.Fatalf("%d samples, want about %d", len(p.Samples), want)
	}
	if got := TrimSilence(PCM{Rate: SampleRate, Samples: make([]int16, 100)}, 0.1); len(got.Samples) != 0 {
		t.Fatal("silence kept")
	}
}

// The chapters start where each section's audio does: the lengths before
// it, and a pause between each two.
func TestChapterTiming(t *testing.T) {
	lengths := []time.Duration{3 * time.Second, 1500 * time.Millisecond, 10 * time.Second}
	starts := ChapterStarts(lengths, Pause)
	want := []time.Duration{0, 3*time.Second + Pause, 4500*time.Millisecond + 2*Pause}
	for i := range want {
		if starts[i] != want[i] {
			t.Fatalf("starts %v, want %v", starts, want)
		}
	}
	var parts []PCM
	for _, l := range lengths {
		parts = append(parts, tone(SampleRate, l.Seconds()))
	}
	all, at := Join(parts, Pause)
	for i := range want {
		if at[i] != want[i] {
			t.Fatalf("join starts %v, want %v", at, want)
		}
	}
	if d := samplesDuration(len(all.Samples)); d != 14500*time.Millisecond+2*Pause {
		t.Fatalf("length %v", d)
	}
}

// frames walks an MP3's frames after its ID3 tag: their count, and false
// if a header is wrong.
func frames(t *testing.T, b []byte) int {
	t.Helper()
	if string(b[:3]) != "ID3" {
		t.Fatal("no ID3 tag")
	}
	size := int(b[6])<<21 | int(b[7])<<14 | int(b[8])<<7 | int(b[9])
	b = b[10+size:]
	n := 0
	for len(b) >= 4 {
		// MPEG-2 (version bits 10), layer III, no CRC: FF F3
		if b[0] != 0xFF || b[1] != 0xF3 {
			t.Fatalf("frame %d: header % x", n, b[:4])
		}
		if idx := b[2] >> 4; idx != 8 { // 64 kbit/s
			t.Fatalf("frame %d: bitrate index %d", n, idx)
		}
		if sr := (b[2] >> 2) & 3; sr != 1 { // 24 kHz
			t.Fatalf("frame %d: sample rate index %d", n, sr)
		}
		pad := int(b[2]>>1) & 1
		l := 72*Bitrate*1000/SampleRate + pad
		b = b[l:]
		n++
	}
	if len(b) != 0 {
		t.Fatalf("%d bytes left after %d frames", len(b), n)
	}
	return n
}

func TestMP3(t *testing.T) {
	p := tone(SampleRate, 2.01)
	var buf bytes.Buffer
	if err := WriteMP3(&buf, p, Tags{Title: "Daily Briefing 2026-12-17", Album: "Daily Briefing", Artist: "Quaver"}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if !bytes.Contains(b, []byte("TIT2")) || !bytes.Contains(b, []byte("Daily Briefing 2026-12-17")) {
		t.Fatal("no title in the tag")
	}
	n := frames(t, b)
	if want := (len(p.Samples) + 575) / 576; n != want {
		t.Fatalf("%d frames, want %d", n, want)
	}
	if err := WriteMP3(&buf, tone(22050, 1), Tags{}); err == nil {
		t.Fatal("encoded audio at the wrong rate")
	}
}

func TestRender(t *testing.T) {
	f := &Fake{PerWord: 0.5, Lead: 0.5, Rate: 22050}
	dir := t.TempDir()
	out := filepath.Join(dir, "b.mp3")
	var steps []int
	ep, err := Render(context.Background(), Choice{Engine: f, Voice: "default", Rate: 1}, []Section{
		{"Intro", "Good morning there"}, // 1.5 s
		{"Empty", "  "},                 // left out
		{"Weather", "Sunny"},            // 0.5 s
	}, Tags{}, dir, out, func(d, n int) { steps = append(steps, d) })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Said) != 2 || len(ep.Chapters) != 2 || ep.Chapters[1].Title != "Weather" {
		t.Fatalf("%+v %q", ep, f.Said)
	}
	// each part keeps `lead` of its silence at each end
	first := 1.5 + 2*lead
	want := time.Duration((first + Pause.Seconds()) * float64(time.Second))
	if d := ep.Chapters[1].Start - want; d < -5*time.Millisecond || d > 5*time.Millisecond {
		t.Fatalf("Weather at %v, want %v", ep.Chapters[1].Start, want)
	}
	if text := podcast.ChaptersText(ep.Chapters); !strings.HasPrefix(text, "0\tIntro\n") || !strings.Contains(text, "\tWeather\n") {
		t.Fatalf("%q", text)
	}
	if len(steps) != 3 || steps[2] != 3 {
		t.Fatalf("progress %v", steps)
	}
	b, _ := os.ReadFile(out)
	frames(t, b)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("work files left: %v", entries)
	}

	f.Err = errors.New("boom")
	if _, err := Render(context.Background(), Choice{Engine: f}, []Section{{"A", "b"}}, Tags{}, dir, out, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err %v", err)
	}
	if _, err := Render(context.Background(), Choice{Engine: &Fake{}}, []Section{{"A", ""}}, Tags{}, dir, out, nil); err == nil {
		t.Fatal("an empty briefing rendered")
	}
}

func TestChoose(t *testing.T) {
	kok := &Fake{ID: Kokoro, NotReady: errors.New("voice: the Kokoro voice isn't set up")}
	say := &Fake{ID: Say}
	esp := &Fake{ID: Espeak}
	engines := []Engine{kok, &Fake{ID: Piper}, say, esp}
	fb := Fallback(engines)
	if runtime.GOOS == "darwin" && fb != say || runtime.GOOS != "darwin" && fb != esp {
		t.Fatalf("fallback %s on %s", fb.Name(), runtime.GOOS)
	}

	ch, err := Choose(engines, Config{})
	if err != nil || ch.Engine != fb || !strings.Contains(ch.Warning, "isn't set up") || ch.Voice != "default" {
		t.Fatalf("%+v %v", ch, err)
	}
	kok.NotReady = nil
	ch, err = Choose(engines, Config{Rate: 5})
	if err != nil || ch.Engine != kok || ch.Warning != "" || ch.Rate != 2 {
		t.Fatalf("%+v %v", ch, err)
	}
	ch, err = Choose(engines, Config{Engine: "Piper", Voice: "x"})
	if err != nil || ch.Engine.Name() != Piper || ch.Voice != "x" {
		t.Fatalf("%+v %v", ch, err)
	}
	if _, err := Choose(engines, Config{Engine: "festival"}); err == nil {
		t.Fatal("an unknown engine chosen")
	}
	// the fallback can't speak either: an error
	kok.NotReady = errors.New("not set up")
	say.NotReady, esp.NotReady = errors.New("no say"), errors.New("no espeak")
	if _, err := Choose(engines, Config{}); err == nil {
		t.Fatal("chose a voice that can't speak")
	}
	// the fallback itself configured, and not there: its own error
	if _, err := Choose(engines, Config{Engine: fb.Name()}); err == nil || !strings.HasPrefix(err.Error(), "no ") {
		t.Fatalf("err %v", err)
	}
}

// The real Kokoro and Piper engines: not ready without their files; a
// voice id that isn't theirs, or a Piper voice not downloaded, falls back.
func TestSherpaReady(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir()) // no sherpa-onnx (nor say or espeak-ng) on the PATH
	engines := Engines(dir)
	kok := Find(engines, Kokoro)
	if err := kok.Ready(); err == nil || !strings.Contains(err.Error(), "quaver briefing") {
		t.Fatalf("ready without files: %v", err)
	}
	put := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o755)
	}
	put(filepath.Join(dir, "runtime", "bin", sherpaTool))
	put(filepath.Join(dir, "kokoro", "model.int8.onnx"))
	if err := kok.Ready(); err != nil {
		t.Fatal(err)
	}
	ch, err := Choose(engines, Config{Voice: "bm_george"})
	if err != nil || ch.Engine != kok || ch.Voice != "bm_george" {
		t.Fatalf("%+v %v", ch, err)
	}
	if err := voiceReady(kok, "nobody"); err == nil {
		t.Fatal("an unknown Kokoro voice is ready")
	}
	pip := Find(engines, Piper)
	if pip.Ready() == nil {
		t.Fatal("Piper ready with no voice")
	}
	put(filepath.Join(dir, "piper", "en_GB-alan-medium", "en_GB-alan-medium.onnx"))
	if err := pip.Ready(); err != nil || pip.DefaultVoice() != "en_GB-alan-medium" {
		t.Fatalf("%v %s", err, pip.DefaultVoice())
	}
	if err := voiceReady(pip, "en_US-amy-medium"); err == nil || !strings.Contains(err.Error(), "--voice en_US-amy-medium") {
		t.Fatalf("err %v", err)
	}
	vs, _ := pip.Voices(context.Background())
	installed := 0
	for _, v := range vs {
		if v.Installed {
			installed++
		}
	}
	if len(vs) != len(piperVoices) || installed != 1 {
		t.Fatalf("%+v", vs)
	}
}

func TestParseVoices(t *testing.T) {
	say := parseSayVoices(`Albert              en_US    # Hello! My name is Albert.
Amélie              fr_CA    # Bonjour! Je m’appelle Amélie.
Eddy (English (UK)) en_GB    # Hello! My name is Eddy.
Karen               en_AU    # Hello! My name is Karen.
Lee (Premium)       en_AU    # Hello! My name is Lee.
`)
	if len(say) != 4 || say[1].ID != "Eddy (English (UK))" || say[1].Accent != "en-GB" ||
		say[2].Name != "Karen (Australian English, female)" || say[2].Accent != "en-AU" {
		t.Fatalf("%+v", say)
	}
	// Lee (DB-T13): the Australian man, by his name and locale
	if lee := say[3]; lee.ID != "Lee (Premium)" || lee.Accent != "en-AU" || lee.Gender != "male" ||
		lee.Name != "Lee (Premium) (Australian English, male)" {
		t.Fatalf("%+v", lee)
	}
	esp := parseEspeakVoices(`Pty Language       Age/Gender VoiceName          File                 Other Languages
 2  en-gb           --/M      English_(Great_Britain) gmw/en               (en 2)
 2  en-us           --/M      English_(America)  gmw/en-US            (en 3)
 2  en-us           --/M      duplicate          gmw/en-US
`)
	if len(esp) != 2 || esp[0].ID != "en-gb" || esp[0].Name != "English (Great Britain)" ||
		esp[0].Accent != "en-GB" || esp[0].Gender != "male" || esp[1].Accent != "en-US" {
		t.Fatalf("%+v", esp)
	}
}

func TestConfigOf(t *testing.T) {
	var vc briefing.VoiceConfig
	c, err := ConfigOf(vc)
	if err != nil || c.EngineName() != Kokoro || c.Speed() != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	vc.Settings = briefing.Settings{"other": "kept"}
	if err := SetConfig(&vc, Config{Engine: Piper, Voice: "en_GB-alan-medium", Rate: 1.2}); err != nil {
		t.Fatal(err)
	}
	if vc.ID != "en_GB-alan-medium" || vc.Settings["other"] != "kept" || vc.Settings["engine"] != Piper {
		t.Fatalf("%+v", vc)
	}
	c, err = ConfigOf(vc)
	if err != nil || c.Engine != Piper || c.Voice != "en_GB-alan-medium" || c.Rate != 1.2 {
		t.Fatalf("%+v %v", c, err)
	}
	vc.Settings["rate"] = "fast"
	if _, err := ConfigOf(vc); err == nil {
		t.Fatal("a bad rate read")
	}
}

func TestCover(t *testing.T) {
	b := Cover()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != CoverSize || img.Bounds().Dy() != CoverSize {
		t.Fatalf("%v", img.Bounds())
	}
	if !bytes.Equal(b, Cover()) {
		t.Fatal("the cover isn't the same each time")
	}
}

// serve serves the testdata archives, counting requests.
func serve(t *testing.T) (*httptest.Server, map[string]int) {
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		http.ServeFile(w, r, filepath.Join("testdata", filepath.Base(r.URL.Path)))
	}))
	t.Cleanup(srv.Close)
	return srv, hits
}

func fixture(t *testing.T, srv *httptest.Server, name string) Download {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return Download{Name: name, URL: srv.URL + "/" + name, SHA256: hex.EncodeToString(h[:]), Size: int64(len(b))}
}

func TestSetup(t *testing.T) {
	srv, hits := serve(t)
	oldR, oldK, oldP := runtimes, kokoroModel, piperURL
	t.Cleanup(func() { runtimes, kokoroModel, piperURL = oldR, oldK, oldP })
	runtimes = map[string]Download{"plan/9": fixture(t, srv, "runtime.tar.bz2")}
	kokoroModel = fixture(t, srv, "kokoro.tar.bz2")
	piperURL = func(id string) string { return srv.URL + "/kokoro.tar.bz2" }

	dir := t.TempDir()
	var progress int64
	s := &Setup{HTTP: srv.Client(), Dir: dir, Platform: "plan/9", Progress: func(_ string, done, _ int64) { progress = done }}
	if err := s.Run(context.Background(), Kokoro, ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"runtime/bin/" + sherpaTool, "runtime/lib/libonnxruntime.so.1", "kokoro/model.int8.onnx",
		"kokoro/lexicon-gb-en.txt", "kokoro/espeak-ng-data/en_dict"} {
		if !exists(filepath.Join(dir, p)) {
			t.Fatalf("%s missing", p)
		}
	}
	for _, p := range []string{"runtime/bin/sherpa-onnx-offline", "runtime/include", "kokoro/dict", "kokoro/lexicon-zh.txt"} {
		if exists(filepath.Join(dir, p)) {
			t.Fatalf("%s extracted", p)
		}
	}
	if l, err := os.Readlink(filepath.Join(dir, "runtime/lib/libonnxruntime.so")); err != nil || l != "libonnxruntime.so.1" {
		t.Fatalf("link %q %v", l, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "runtime/bin", sherpaTool)); fi.Mode()&0o100 == 0 {
		t.Fatal("the tool isn't executable")
	}
	if progress == 0 {
		t.Fatal("no progress")
	}
	if err := Find(Engines(dir), Kokoro).Ready(); err != nil {
		t.Fatal(err)
	}
	// again: nothing downloaded; --force: all of it
	if err := s.Run(context.Background(), Kokoro, "af_sky"); err != nil || hits["/runtime.tar.bz2"] != 1 || hits["/kokoro.tar.bz2"] != 1 {
		t.Fatalf("%v %v", err, hits)
	}
	s.Force = true
	if err := s.Run(context.Background(), Kokoro, ""); err != nil || hits["/runtime.tar.bz2"] != 2 {
		t.Fatalf("%v %v", err, hits)
	}
	s.Force = false
	if err := s.Run(context.Background(), Kokoro, "nobody"); err == nil {
		t.Fatal("set up an unknown voice")
	}
	if err := s.Run(context.Background(), Say, ""); err == nil {
		t.Fatal("set up say")
	}

	// a download that isn't the file expected leaves what was there
	piperModels["en_GB-alan-medium"] = Download{SHA256: "00"}
	defer func() { piperModels["en_GB-alan-medium"] = oldPiperAlan }()
	if err := s.Run(context.Background(), Piper, "en_GB-alan-medium"); err == nil || !strings.Contains(err.Error(), "isn't the one expected") {
		t.Fatalf("err %v", err)
	}
	if exists(filepath.Join(dir, "piper", "en_GB-alan-medium")) {
		t.Fatal("a bad download extracted")
	}
	// no build for the platform
	s.Platform, s.Force = "plan/10", true
	if err := s.Run(context.Background(), Kokoro, ""); err == nil || !strings.Contains(err.Error(), "no speech engine build for plan/10") {
		t.Fatalf("err %v", err)
	}
	if !exists(filepath.Join(dir, "runtime/bin", sherpaTool)) {
		t.Fatal("a failed setup removed the engine")
	}
}

var oldPiperAlan = piperModels["en_GB-alan-medium"]

func TestUntarRefusesEscapes(t *testing.T) {
	for _, name := range []string{"evil.tar.bz2", "evil-link.tar.bz2"} {
		f, err := os.Open(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		err = untarBz2(f, filepath.Join(dir, "x"), keepAll)
		f.Close()
		if err == nil || !strings.Contains(err.Error(), "unsafe") {
			t.Fatalf("%s: %v", name, err)
		}
		if exists(filepath.Join(dir, "escape")) {
			t.Fatalf("%s: wrote outside", name)
		}
	}
}

// The real engines, with QUAVER_TEST_TTS=1, when this computer has them:
// espeak-ng or say, and Kokoro and Piper if QUAVER_TEST_TTS_DIR points at a
// set-up tts folder.
func TestRealEngines(t *testing.T) {
	if os.Getenv("QUAVER_TEST_TTS") == "" {
		t.Skip("QUAVER_TEST_TTS=1 to try the real engines")
	}
	ran := 0
	engines := Engines(os.Getenv("QUAVER_TEST_TTS_DIR"))
	for _, e := range engines {
		if e.Ready() != nil || (os.Getenv("QUAVER_TEST_TTS_DIR") == "" && (e.Name() == Kokoro || e.Name() == Piper)) {
			continue
		}
		ran++
		wav := filepath.Join(t.TempDir(), "s.wav")
		if err := e.Speak(context.Background(), "-5 degrees, and a test.", e.DefaultVoice(), 1.2, wav); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		p, err := ReadWAV(wav)
		if err != nil || p.Duration() < 0.5 {
			t.Fatalf("%s: %v, %.2f s", e.Name(), err, p.Duration())
		}
		t.Logf("%s: %.2f s at %d Hz", e.Name(), p.Duration(), p.Rate)
	}
	if ran == 0 {
		t.Skip("no speech engine here")
	}
}

// The TUI's hooks: the configured voice (no fallback) and its choices.
func TestHooks(t *testing.T) {
	kok := &Fake{ID: Kokoro}
	esp := &Fake{ID: Espeak, NotReady: errors.New("espeak-ng isn't installed")}
	engines := []Engine{kok, esp}
	sp, err := NewSpeaker(engines, briefing.VoiceConfig{})
	if err != nil || sp.Choice.Engine != kok || sp.Choice.Voice != "default" {
		t.Fatalf("%+v %v", sp, err)
	}
	sp.Dir = t.TempDir()
	p, d, err := sp.Speak(context.Background(), "one two three four", "")
	if err != nil || d != time.Second || !exists(p) {
		t.Fatalf("%s %v %v", p, d, err)
	}
	if _, err := NewSpeaker(engines, briefing.VoiceConfig{Settings: briefing.Settings{"engine": Espeak}}); err == nil {
		t.Fatal("a voice that can't speak")
	}
	cs, err := Choices(context.Background(), engines, briefing.VoiceConfig{})
	// every engine's voices, the configured one's first, with its engine
	if err != nil || len(cs) != 2 || cs[0].ID != "default" || cs[0].Engine != Kokoro || cs[1].Engine != Espeak || cs[0].Cloud != "" {
		t.Fatalf("%+v %v", cs, err)
	}
	if briefing.NewVoice == nil || briefing.Voices == nil {
		t.Fatal("hooks not set")
	}
}

// DB-T13, with QUAVER_TEST_TTS_DIR: each British man that's set up speaks
// a briefing of three sections, each a chapter that starts where its
// section's speech does; and a cloud voice not set up here falls back to
// Kokoro's George.
func TestRealBritishMen(t *testing.T) {
	dir := os.Getenv("QUAVER_TEST_TTS_DIR")
	if os.Getenv("QUAVER_TEST_TTS") == "" || dir == "" {
		t.Skip("QUAVER_TEST_TTS=1 QUAVER_TEST_TTS_DIR=<a set-up tts folder> to try them")
	}
	engines := Engines(dir)
	sections := []Section{
		{"Weather", "Good morning. Expect a top of twenty-four degrees in Newcastle, with a thirty percent chance of rain."},
		{"Calendar", "Your first meeting is at nine."},
		{"News", "The library will open later on weekends, from next month."},
	}
	ran := 0
	for _, v := range append(append([]voiceDef{}, kokoroVoices...), piperVoices...) {
		if v.Accent != "en-GB" || v.Gender != "male" {
			continue
		}
		e := Find(engines, Kokoro)
		if !strings.HasPrefix(v.ID, "bm_") {
			e = Find(engines, Piper)
		}
		if e.Ready() != nil || voiceReady(e, v.ID) != nil {
			t.Logf("%s: not set up", v.ID)
			continue
		}
		ran++
		tmp := t.TempDir()
		start := time.Now()
		ep, err := Render(context.Background(), Choice{Engine: e, Voice: v.ID, Rate: 1}, sections, Tags{}, tmp, filepath.Join(tmp, "b.mp3"), nil)
		if err != nil || len(ep.Chapters) != 3 {
			t.Fatalf("%s: %+v %v", v.ID, ep, err)
		}
		// each section alone, to see where the next chapter should start
		var lens []time.Duration
		for _, s := range sections {
			wav := filepath.Join(tmp, "s.wav")
			if err := e.Speak(context.Background(), s.Text, v.ID, 1, wav); err != nil {
				t.Fatal(err)
			}
			p, _ := ReadWAV(wav)
			p = TrimSilence(Resample(p, SampleRate), lead)
			lens = append(lens, samplesDuration(len(p.Samples)))
		}
		want := ChapterStarts(lens, Pause)
		tol := 50 * time.Millisecond
		if e.Name() == Piper {
			tol = 500 * time.Millisecond // VITS's lengths vary from one run to the next
		}
		for i, c := range ep.Chapters {
			if d := c.Start - want[i]; d < -tol || d > tol {
				t.Errorf("%s: chapter %d at %v, its speech at %v", v.ID, i, c.Start, want[i])
			}
		}
		t.Logf("%s: %v spoken, chapters at %v, %v to make", v.ID, ep.Duration.Round(10*time.Millisecond),
			[]time.Duration{ep.Chapters[0].Start, ep.Chapters[1].Start.Round(10 * time.Millisecond), ep.Chapters[2].Start.Round(10 * time.Millisecond)},
			time.Since(start).Round(100*time.Millisecond))
	}
	if ran == 0 {
		t.Skip("no British man set up")
	}
	ch, err := Choose(engines, Config{Engine: Azure, Voice: "en-AU-WilliamNeural"})
	if err != nil || ch.Engine.Name() != Kokoro || ch.Voice != "bm_george" || !strings.Contains(ch.Warning, "agreed") {
		t.Fatalf("%+v %v", ch, err)
	}
}
