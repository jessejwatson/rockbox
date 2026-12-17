// SPDX-License-Identifier: GPL-2.0-or-later
package voice

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// quaver briefing setup downloads the speech engine and a voice into
// TTSDir(): sherpa-onnx's command-line tool (a release build pinned
// below, the last with the espeak-ng front end built in) and the models
// sherpa-onnx publishes. Every download is checked against its SHA-256.
//
//	tts/runtime/bin/sherpa-onnx-offline-tts, tts/runtime/lib/…
//	tts/kokoro/model.int8.onnx, voices.bin, tokens.txt, lexicon-*-en.txt, espeak-ng-data/
//	tts/piper/<voice>/<voice>.onnx, tokens.txt, espeak-ng-data/

// SherpaVersion is the sherpa-onnx release the engines run with.
const SherpaVersion = "v1.13.8"

// Download is one file setup fetches.
type Download struct {
	Name   string // what it is, for progress
	URL    string
	SHA256 string
	Size   int64
}

const sherpaReleases = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"

// piperURL is where Piper voice id is downloaded from (tests replace it).
var piperURL = func(id string) string { return sherpaReleases + "tts-models/vits-piper-" + id + ".tar.bz2" }

// runtimes are the sherpa-onnx builds (shared libraries, CPU), by
// GOOS/GOARCH.
var runtimes = map[string]Download{
	"darwin/arm64": {"speech engine", sherpaReleases + SherpaVersion + "/sherpa-onnx-v1.13.8-osx-arm64-shared.tar.bz2",
		"b10e5c7e2c30ea03de9c442655d14860d9edc475c6251d58a8f5f06e913a1d56", 20314448},
	"darwin/amd64": {"speech engine", sherpaReleases + SherpaVersion + "/sherpa-onnx-v1.13.8-osx-x64-shared.tar.bz2",
		"54aad64acee9d2d596535a6080d6f22602a720af5460e1d50461b1e1b06bee40", 22846038},
	"linux/amd64": {"speech engine", sherpaReleases + SherpaVersion + "/sherpa-onnx-v1.13.8-linux-x64-shared.tar.bz2",
		"c0bdb7907d3a74bba1d55d22bf4d9fa75586cf1530614ebe88a27b9118e015c4", 28156791},
	"linux/arm64": {"speech engine", sherpaReleases + SherpaVersion + "/sherpa-onnx-v1.13.8-linux-aarch64-shared-cpu.tar.bz2",
		"4e3734f82bc1379fd91f219f5869c7e9d03b7a4f7561907d8abca4849c51a789", 28091778},
}

var kokoroModel = Download{"Kokoro voice", sherpaReleases + "tts-models/kokoro-int8-multi-lang-v1_0.tar.bz2",
	"72c347230107ef8a31098ec4d468a605244beef5f1ed00db97efa13518800653", 132353410}

var piperModels = map[string]Download{
	"en_US-lessac-medium":                {"", "", "9e3febfacf0abf4270172d2958bcec246032b7e88efc2720840cc80c93de334e", 67230653},
	"en_US-amy-medium":                   {"", "", "9a5d1fc497f85e8022b785bff5f8105203b1e33099ee6265203efc70b0cb0264", 67223746},
	"en_US-ryan-medium":                  {"", "", "c546af78b6395b4e7c4ce1ed899438b64426a362f5d4ec5fecd090ded9ad7505", 67213100},
	"en_GB-alan-medium":                  {"", "", "a48d4017da0f77668b27bed63fe6e04dd64c6397e1fadad4f460efb0ef7c9012", 67220121},
	"en_GB-northern_english_male-medium": {"", "", "2bb2c1e709f58c11f17c693b3b38f500e110e7f54f2651774ec48b8d41f12c55", 67210490},
	"en_GB-jenny_dioco-medium":           {"", "", "a0888024569bafbefc05a4b48ddf8419d8dbbf3205f4af37cf7c6f1a87cc20c5", 67225842},
	"en_GB-cori-medium":                  {"", "", "49c9a5361bbdd95d7ca9687c4de11e5908481f65e7c7c368960df79949fdac2b", 67257412},
}

func piperDownload(id string) (Download, bool) {
	d, ok := piperModels[id]
	if !ok {
		return d, false
	}
	d.Name = "Piper voice " + id
	d.URL = piperURL(id)
	return d, true
}

// Setup fetches what engine (kokoro or piper) needs to speak with voice
// ("" for its default) into dir (TTSDir()), skipping what's there.
type Setup struct {
	HTTP *http.Client
	Dir  string
	// Platform is GOOS/GOARCH ("" for this computer's).
	Platform string
	// Progress, if set, is told of each download's bytes.
	Progress func(name string, done, total int64)
	// Force downloads again what's there.
	Force bool
}

// Run sets up engine with voice.
func (s *Setup) Run(ctx context.Context, engine, voice string) error {
	sh := &sherpa{kind: engine, dir: s.Dir}
	switch engine {
	case Kokoro:
		if voice != "" {
			if _, ok := kokoroSID(voice); !ok {
				return fmt.Errorf("Kokoro has no voice %q (quaver briefing voices)", voice)
			}
		}
	case Piper:
		if voice == "" {
			voice = DefaultPiper
		}
		if _, ok := piperDownload(voice); !ok {
			return fmt.Errorf("no Piper voice %q (quaver briefing voices)", voice)
		}
	default:
		return fmt.Errorf("%s needs no setup", engine)
	}

	if s.Force || !exists(filepath.Join(s.Dir, "runtime", "bin", sherpaTool)) {
		plat := s.Platform
		if plat == "" {
			plat = runtime.GOOS + "/" + runtime.GOARCH
		}
		d, ok := runtimes[plat]
		if !ok {
			return fmt.Errorf("there's no speech engine build for %s: install sherpa-onnx (%s, with %s) yourself, or use the %s voice",
				plat, SherpaVersion, sherpaTool, Fallback(Engines(s.Dir)).Name())
		}
		if err := s.fetch(ctx, d, filepath.Join(s.Dir, "runtime"), keepRuntime); err != nil {
			return err
		}
	}
	if engine == Kokoro {
		if s.Force || sh.Ready() != nil {
			return s.fetch(ctx, kokoroModel, sh.kokoroDir(), keepKokoro)
		}
		return nil
	}
	if s.Force || !exists(sh.piperModel(voice)) {
		d, _ := piperDownload(voice)
		return s.fetch(ctx, d, sh.piperDir(voice), keepAll)
	}
	return nil
}

// keep says which of an archive's files (its top folder removed) to
// extract, and where.
type keepFunc func(name string) (string, bool)

// keepRuntime: the tool and the shared libraries it loads ($ORIGIN/../lib,
// @loader_path/../lib).
func keepRuntime(name string) (string, bool) {
	if name == "bin/"+sherpaTool || strings.HasPrefix(name, "lib/") {
		return name, true
	}
	return "", false
}

// keepKokoro: the model and its English front end (not the Chinese one).
func keepKokoro(name string) (string, bool) {
	switch {
	case strings.HasPrefix(name, "espeak-ng-data/"):
		return name, true
	case strings.Contains(name, "/"):
		return "", false // dict/ (Chinese)
	case name == "model.int8.onnx", name == "voices.bin", name == "tokens.txt",
		name == "lexicon-us-en.txt", name == "lexicon-gb-en.txt", name == "LICENSE":
		return name, true
	}
	return "", false
}

func keepAll(name string) (string, bool) { return name, true }

// fetch downloads d, checks it and extracts it into dest: into a folder
// beside it first, which then replaces dest, so a failed or interrupted
// setup leaves what was there.
func (s *Setup) fetch(ctx context.Context, d Download, dest string, keep keepFunc) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := s.download(ctx, d, tmp); err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	staging := dest + ".new"
	os.RemoveAll(staging)
	defer os.RemoveAll(staging)
	if err := untarBz2(tmp, staging, keep); err != nil {
		return fmt.Errorf("%s: %w", d.Name, err)
	}
	old := dest + ".old"
	os.RemoveAll(old)
	if exists(dest) {
		if err := os.Rename(dest, old); err != nil {
			return err
		}
	}
	if err := os.Rename(staging, dest); err != nil {
		os.Rename(old, dest)
		return err
	}
	return os.RemoveAll(old)
}

func (s *Setup) download(ctx context.Context, d Download, w io.Writer) error {
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL, nil)
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("downloading the %s: %w", d.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading the %s: %s", d.Name, resp.Status)
	}
	h := sha256.New()
	var r io.Reader = resp.Body
	if s.Progress != nil {
		r = &progressReader{r: r, name: d.Name, total: d.Size, fn: s.Progress}
	}
	if _, err := io.Copy(io.MultiWriter(w, h), r); err != nil {
		return fmt.Errorf("downloading the %s: %w", d.Name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != d.SHA256 {
		return fmt.Errorf("downloading the %s: the file isn't the one expected (SHA-256 %s)", d.Name, got)
	}
	return nil
}

type progressReader struct {
	r           io.Reader
	name        string
	done, total int64
	fn          func(string, int64, int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	p.fn(p.name, p.done, p.total)
	return n, err
}

// untarBz2 extracts a .tar.bz2's files that keep wants into dir, the
// archive's top folder removed. Links and paths outside dir are refused.
func untarBz2(r io.Reader, dir string, keep keepFunc) error {
	tr := tar.NewReader(bzip2.NewReader(r))
	n := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unsafe path in the archive: %s", h.Name)
		}
		if i := strings.Index(name, "/"); i >= 0 {
			name = name[i+1:] // the top folder
		} else {
			continue
		}
		rel, ok := keep(name)
		if !ok {
			continue
		}
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("unsafe path in the archive: %s", h.Name)
		}
		p := filepath.Join(dir, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			n++
		case tar.TypeSymlink:
			// the libraries' version links (libonnxruntime.dylib →
			// libonnxruntime.1.x.dylib): kept if they stay in the folder
			target := path.Join(path.Dir(rel), h.Linkname)
			if !filepath.IsLocal(target) {
				return fmt.Errorf("unsafe link in the archive: %s", h.Name)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			os.Remove(p)
			if err := os.Symlink(h.Linkname, p); err != nil {
				return err
			}
		}
	}
	if n == 0 {
		return errors.New("the archive had none of the files expected")
	}
	return nil
}
