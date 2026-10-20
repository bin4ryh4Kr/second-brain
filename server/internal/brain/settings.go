package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/secondbrain/server/internal/ai"
)

// ErrInvalid marks a request the user can fix (the API answers 400).
var ErrInvalid = errors.New("invalid")

// Settings are the choices made in the apps. They're saved in the vault's
// .brain/ folder and override the environment (BRAIN_CHAT_MODEL …), so a
// choice made on the phone survives a server restart and shows up on every
// device.
type Settings struct {
	ChatModel   string `json:"chat_model,omitempty"`
	VisionModel string `json:"vision_model"` // "" = use the chat model if it can see
	// AgentModel writes agent notes, triage suggestions and email summaries.
	// A smaller model here keeps background work fast on a CPU-only server
	// while chat keeps the better one. "" = the chat model.
	AgentModel string `json:"agent_model"`

	Theme string `json:"theme"` // a theme id from /api/themes; "" = neon

	// Backups: a git snapshot of the vault every night at BackupHour (0-23).
	BackupOff  bool `json:"backup_off,omitempty"`
	BackupHour int  `json:"backup_hour"`

	// Notify posts agent results to an ntfy topic URL (https://ntfy.sh/xyz or
	// self-hosted), in addition to Web Push for installed web apps.
	NotifyURL string `json:"notify_url,omitempty"`
}

// DefaultSettings: nightly backups at 03:00.
func DefaultSettings() Settings { return Settings{BackupHour: 3} }

type settingsStore struct {
	mu  sync.Mutex
	cur Settings
}

func (b *Brain) settingsFile() string { return filepath.Join(b.StateDir(), "settings.json") }

// StateDir is .brain/ inside the vault: settings, index and secrets. It is
// never part of backups or sync (dot-folders are skipped everywhere).
func (b *Brain) StateDir() string { return filepath.Join(b.Vault.Root, ".brain") }

// Settings returns a copy of the current settings.
func (b *Brain) Settings() Settings {
	b.settings.mu.Lock()
	defer b.settings.mu.Unlock()
	return b.settings.cur
}

// LoadSettings applies saved choices, if any.
func (b *Brain) LoadSettings() error {
	s := b.Settings() // the environment's models, until the apps choose
	data, err := os.ReadFile(b.settingsFile())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("%s: %w", b.settingsFile(), err)
	}
	if s.ChatModel == "" {
		s.ChatModel, _, _ = b.AI.Models()
	}
	b.settings.mu.Lock()
	b.settings.cur = s
	b.settings.mu.Unlock()
	b.AI.SetModels(s.ChatModel, s.VisionModel, "")
	b.AI.SetAgentModel(s.AgentModel)
	return nil
}

// SettingsPatch changes some settings; nil fields are left alone.
type SettingsPatch struct {
	ChatModel   *string `json:"chat_model"`
	VisionModel *string `json:"vision_model"`
	AgentModel  *string `json:"agent_model"`
	Theme       *string `json:"theme"`
	BackupOff   *bool   `json:"backup_off"`
	BackupHour  *int    `json:"backup_hour"`
	NotifyURL   *string `json:"notify_url"`
}

// UpdateSettings validates a patch, applies it immediately and saves it.
// Model names are checked against what Ollama has installed.
func (b *Brain) UpdateSettings(ctx context.Context, p SettingsPatch) (Settings, error) {
	next := b.Settings()
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&next.ChatModel, p.ChatModel)
	set(&next.VisionModel, p.VisionModel)
	set(&next.AgentModel, p.AgentModel)
	set(&next.Theme, p.Theme)
	set(&next.NotifyURL, p.NotifyURL)
	if p.BackupOff != nil {
		next.BackupOff = *p.BackupOff
	}
	if p.BackupHour != nil {
		next.BackupHour = *p.BackupHour
	}

	if p.ChatModel != nil || p.VisionModel != nil || p.AgentModel != nil {
		if err := b.checkModels(ctx, next); err != nil {
			return Settings{}, err
		}
	}
	if next.Theme != "" {
		if _, ok := b.Theme(next.Theme); !ok {
			return Settings{}, fmt.Errorf("%w: unknown theme %q", ErrInvalid, next.Theme)
		}
	}
	if next.BackupHour < 0 || next.BackupHour > 23 {
		return Settings{}, fmt.Errorf("%w: backup_hour must be 0-23", ErrInvalid)
	}
	if next.NotifyURL != "" && !validNotifyURL.MatchString(next.NotifyURL) {
		return Settings{}, fmt.Errorf("%w: notify_url must be an http(s) ntfy topic URL", ErrInvalid)
	}

	data, _ := json.MarshalIndent(next, "", "  ")
	if err := os.MkdirAll(b.StateDir(), 0o755); err != nil {
		return Settings{}, err
	}
	if err := os.WriteFile(b.settingsFile(), append(data, '\n'), 0o644); err != nil {
		return Settings{}, err
	}
	b.settings.mu.Lock()
	b.settings.cur = next
	b.settings.mu.Unlock()
	b.AI.SetModels(next.ChatModel, next.VisionModel, "")
	b.AI.SetAgentModel(next.AgentModel)
	b.forgetAIStatus()
	b.Events.Publish(Event{Type: "settings", Data: next})
	return next, nil
}

var validNotifyURL = regexp.MustCompile(`^https?://[^\s/]+/[A-Za-z0-9_-]{1,64}$`)

func (b *Brain) checkModels(ctx context.Context, s Settings) error {
	models, err := b.AI.List(ctx)
	if err != nil {
		return err
	}
	need := func(name, capability, hint string) error {
		m, ok := ai.Installed(models, name)
		if !ok {
			return fmt.Errorf("%w: model %q isn't installed (ollama pull %s)", ErrInvalid, name, name)
		}
		if !m.Can(capability) {
			return fmt.Errorf("%w: %q %s", ErrInvalid, name, hint)
		}
		return nil
	}
	if err := need(s.ChatModel, "completion", "can't chat (it's an embedding model)"); err != nil {
		return err
	}
	if s.VisionModel != "" {
		if err := need(s.VisionModel, "vision", "can't read images; pick a vision model such as qwen3-vl:4b"); err != nil {
			return err
		}
	}
	if s.AgentModel != "" {
		if err := need(s.AgentModel, "completion", "can't write text (it's an embedding model)"); err != nil {
			return err
		}
	}
	return nil
}

// SetModels is the older models-only form of UpdateSettings.
func (b *Brain) SetModels(ctx context.Context, chat, vision *string) error {
	_, err := b.UpdateSettings(ctx, SettingsPatch{ChatModel: chat, VisionModel: vision})
	return err
}
