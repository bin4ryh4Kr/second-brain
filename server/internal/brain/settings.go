package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/secondbrain/server/internal/ai"
)

// ErrInvalid marks a request the user can fix (the API answers 400).
var ErrInvalid = errors.New("invalid")

// ModelSettings are the models chosen in the apps. They're saved in the
// vault's .brain/ folder and override BRAIN_CHAT_MODEL / BRAIN_VISION_MODEL,
// so a choice made on the phone survives a server restart.
type ModelSettings struct {
	ChatModel   string `json:"chat_model,omitempty"`
	VisionModel string `json:"vision_model"` // "" = use the chat model if it can see
}

func (b *Brain) settingsFile() string { return filepath.Join(b.Vault.Root, ".brain", "settings.json") }

// LoadSettings applies saved model choices, if any.
func (b *Brain) LoadSettings() error {
	data, err := os.ReadFile(b.settingsFile())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var s ModelSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("%s: %w", b.settingsFile(), err)
	}
	b.AI.SetModels(s.ChatModel, s.VisionModel, "")
	return nil
}

// SetModels validates the choice against what Ollama has installed, applies
// it immediately and saves it. A nil argument leaves that model unchanged.
func (b *Brain) SetModels(ctx context.Context, chat, vision *string) error {
	cur, curVision, _ := b.AI.Models()
	next := ModelSettings{ChatModel: cur, VisionModel: curVision}
	if chat != nil {
		next.ChatModel = *chat
	}
	if vision != nil {
		next.VisionModel = *vision
	}
	models, err := b.AI.List(ctx)
	if err != nil {
		return err
	}
	if m, ok := ai.Installed(models, next.ChatModel); !ok {
		return fmt.Errorf("%w: model %q isn't installed (ollama pull %s)", ErrInvalid, next.ChatModel, next.ChatModel)
	} else if !m.Can("completion") {
		return fmt.Errorf("%w: %q can't chat (it's an embedding model)", ErrInvalid, next.ChatModel)
	}
	if next.VisionModel != "" {
		if m, ok := ai.Installed(models, next.VisionModel); !ok {
			return fmt.Errorf("%w: model %q isn't installed (ollama pull %s)", ErrInvalid, next.VisionModel, next.VisionModel)
		} else if !m.Can("vision") {
			return fmt.Errorf("%w: %q can't read images; pick a vision model such as qwen3-vl:4b", ErrInvalid, next.VisionModel)
		}
	}
	data, _ := json.MarshalIndent(next, "", "  ")
	if err := os.MkdirAll(filepath.Dir(b.settingsFile()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(b.settingsFile(), append(data, '\n'), 0o644); err != nil {
		return err
	}
	b.AI.SetModels(next.ChatModel, next.VisionModel, "")
	b.forgetAIStatus()
	b.Events.Publish(Event{Type: "settings", Data: next})
	return nil
}
