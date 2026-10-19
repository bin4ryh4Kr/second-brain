package brain

import (
	"testing"

	"github.com/secondbrain/server/internal/ai"
)

func TestKeepImagesKeepsOnlyLatestPhoto(t *testing.T) {
	in := []ai.Message{
		{Role: "user", Content: "first photo", Images: []string{"a"}},
		{Role: "assistant", Content: "a bike"},
		{Role: "user", Content: "second photo", Images: []string{"b", "c"}},
		{Role: "assistant", Content: "two cats"},
		{Role: "user", Content: "what colour is the left cat?"},
	}
	out := keepImages(in)
	if len(out[0].Images) != 0 || len(out[2].Images) != 2 || len(out[4].Images) != 0 {
		t.Fatalf("want images only on the latest photo message, got %+v", out)
	}
	if len(in[0].Images) != 1 {
		t.Fatal("caller's history was modified")
	}
	if got := keepImages([]ai.Message{{Role: "user", Content: "hi"}}); len(got) != 1 || got[0].Images != nil {
		t.Fatalf("text-only chat: %+v", got)
	}
}
