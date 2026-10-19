// Package audio transcribes recordings on the server with whisper.cpp, so
// voice memos from any device become searchable text without a cloud service.
package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Transcriber runs whisper.cpp's CLI. ffmpeg first converts whatever the
// phone or Mac recorded (m4a, ogg, mp3…) to the 16 kHz mono WAV whisper wants.
// A nil *Transcriber is valid and reports that audio isn't set up.
type Transcriber struct {
	Whisper string // whisper-cli binary (name on PATH or absolute path)
	Model   string // ggml model file, e.g. /srv/brain/models/ggml-base.bin
	FFmpeg  string // ffmpeg binary
	Lang    string // "auto" or a language code such as "en"

	mu sync.Mutex // whisper uses every core; run one transcription at a time
}

func New(whisper, model, ffmpeg, lang string) *Transcriber {
	if whisper == "" {
		whisper = "whisper-cli"
	}
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if lang == "" {
		lang = "auto"
	}
	return &Transcriber{Whisper: whisper, Model: model, FFmpeg: ffmpeg, Lang: lang}
}

// Check reports what's missing for transcription to work, or nil.
func (t *Transcriber) Check() error {
	if t == nil || t.Model == "" {
		return errors.New("audio transcription is off: set BRAIN_WHISPER_MODEL (install.sh --with-whisper does this)")
	}
	if _, err := os.Stat(t.Model); err != nil {
		return fmt.Errorf("whisper model not found at %s", t.Model)
	}
	if _, err := exec.LookPath(t.Whisper); err != nil {
		return fmt.Errorf("%s not found: install whisper.cpp", t.Whisper)
	}
	if _, err := exec.LookPath(t.FFmpeg); err != nil {
		return fmt.Errorf("%s not found: install ffmpeg", t.FFmpeg)
	}
	return nil
}

// Transcribe returns the spoken text in the audio file at path.
func (t *Transcriber) Transcribe(ctx context.Context, path string) (string, error) {
	if err := t.Check(); err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	dir, err := os.MkdirTemp("", "brain-audio-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "in.wav")
	if out, err := exec.CommandContext(ctx, t.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", path, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wav).CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg couldn't read the recording: %s", firstLine(out, err))
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, t.Whisper, "-m", t.Model, "-f", wav, "-l", t.Lang, "-nt", "-np")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("whisper failed: %s", firstLine(stderr.Bytes(), err))
	}
	return Clean(stdout.String()), nil
}

// whisper marks silence and noise with tags such as [BLANK_AUDIO] or (music).
var noiseTag = regexp.MustCompile(`\[[A-Z_ ]+\]|\((?i:music|silence|applause|laughter|noise)\)`)

// Clean joins whisper's line-per-segment output into paragraphs and drops
// non-speech markers.
func Clean(s string) string {
	s = noiseTag.ReplaceAllString(s, "")
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, " ")
}

func firstLine(out []byte, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); line != "" {
		return line
	}
	return err.Error()
}
