package api_test

import (
	"os"
	"testing"

	"github.com/secondbrain/server/internal/web"
)

// The fake feeds and pages are served from 127.0.0.1, which the server
// otherwise refuses to fetch.
func TestMain(m *testing.M) {
	web.AllowLoopback = true
	os.Exit(m.Run())
}
