// Command brain is the second-brain server and its terminal client.
//
// Server:
//
//	brain serve    run the API, web app, agents and indexer
//	brain reindex  rebuild the search index from the vault
//	brain tls      make the HTTPS certificate (brain tls --dir /etc/brain/tls name-or-ip …)
//
// Client (talks to a running server; set BRAIN_SERVER / BRAIN_TOKEN):
//
//	brain tui                 interactive terminal app
//	brain capture "text"      add a note to inbox/ (or pipe text on stdin)
//	brain ask "question"      chat with your notes
//	brain search "query"
//	brain agents              list agents
//	brain run <agent>         run an agent now
//	brain models              list models; brain models chat|vision <name> to switch
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/api"
	"github.com/secondbrain/server/internal/audio"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/client"
	"github.com/secondbrain/server/internal/index"
	"github.com/secondbrain/server/internal/push"
	"github.com/secondbrain/server/internal/tlsutil"
	"github.com/secondbrain/server/internal/tui"
	"github.com/secondbrain/server/internal/vault"
	"github.com/secondbrain/server/internal/webui"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "serve", "reindex":
		server(cmd, args)
	case "tui", "capture", "ask", "search", "agents", "run", "models":
		clientCmd(cmd, args)
	case "tls":
		tlsCmd(args)
	case "version", "--version":
		fmt.Println("brain", api.Version)
	default:
		usage()
	}
}

func server(cmd string, args []string) {
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	home, _ := os.UserHomeDir()
	vaultDir := fl.String("vault", env("BRAIN_VAULT", filepath.Join(home, "Brain")), "path to the Markdown vault")
	// Localhost by default; bind 0.0.0.0 or your Tailscale IP for other devices.
	addr := fl.String("addr", env("BRAIN_ADDR", "127.0.0.1:7777"), "listen address")
	ollama := fl.String("ollama", env("OLLAMA_URL", "http://127.0.0.1:11434"), "Ollama base URL")
	chatModel := fl.String("chat-model", env("BRAIN_CHAT_MODEL", "qwen3:4b-instruct"), "Ollama chat model")
	embedModel := fl.String("embed-model", env("BRAIN_EMBED_MODEL", "nomic-embed-text"), "Ollama embedding model (changing it re-embeds every note)")
	visionModel := fl.String("vision-model", env("BRAIN_VISION_MODEL", ""), "Ollama model for images (default: the chat model, if it can see)")
	whisperBin := fl.String("whisper", env("BRAIN_WHISPER", "whisper-cli"), "whisper.cpp CLI for transcribing audio")
	whisperModel := fl.String("whisper-model", env("BRAIN_WHISPER_MODEL", ""), "whisper.cpp ggml model file; empty turns transcription off")
	whisperLang := fl.String("whisper-lang", env("BRAIN_WHISPER_LANG", "auto"), "spoken language: auto, en, nl, de …")
	numCtx := fl.Int("num-ctx", envInt("BRAIN_NUM_CTX", 8192), "model context window (use 4096 on CPU-only servers)")
	noAgents := fl.Bool("no-agents", env("BRAIN_NO_AGENTS", "") != "", "don't run scheduled agents")
	tlsDir := fl.String("tls-dir", env("BRAIN_TLS_DIR", ""), "directory with server.crt/server.key (from `brain tls`); enables HTTPS")
	tlsAddr := fl.String("tls-addr", env("BRAIN_TLS_ADDR", "0.0.0.0:7443"), "HTTPS listen address (when --tls-dir is set)")
	publicURL := fl.String("public-url", env("BRAIN_PUBLIC_URL", ""), "how devices reach the web app, for links in notifications")
	fl.Parse(args)

	v, err := vault.Open(*vaultDir)
	if err != nil {
		log.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(v.Root, ".brain", "index.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer ix.Close()
	aiClient := ai.New(*ollama, *chatModel, *embedModel)
	aiClient.NumCtx = *numCtx
	aiClient.SetModels("", *visionModel, "")
	b := brain.New(v, ix, aiClient)
	b.Audio = audio.New(*whisperBin, *whisperModel, env("BRAIN_FFMPEG", "ffmpeg"), *whisperLang)
	b.PDFTool = env("BRAIN_PDFTOTEXT", "pdftotext")
	// Models picked in the apps (saved in .brain/settings.json) win over flags.
	if err := b.LoadSettings(); err != nil {
		log.Printf("settings: %v", err)
	}

	if cmd == "reindex" {
		changed, removed, err := ix.Sync(v)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("reindexed: %d changed, %d removed", len(changed), removed)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := agents.Seed(b); err != nil {
		log.Printf("seed: %v", err)
	}
	if err := agents.SeedUpgrades(b); err != nil {
		log.Printf("seed: %v", err)
	}
	pushSvc, err := push.Open(b.StateDir())
	if err != nil {
		log.Printf("push notifications off: %v", err)
	}
	b.Notify = func(title, body, path string) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		m := push.Message{Title: title, Body: body, Path: path}
		if pushSvc != nil {
			pushSvc.Send(ctx, m)
		}
		if topic := b.Settings().NotifyURL; topic != "" {
			click := ""
			if *publicURL != "" && path != "" {
				click = strings.TrimRight(*publicURL, "/") + "/#/note/" + url.PathEscape(path)
			}
			if err := push.Ntfy(ctx, topic, m, click); err != nil {
				log.Printf("ntfy: %v", err)
			}
		}
	}
	b.Start(ctx)
	st := b.AIStatus(ctx)
	if !st.OK {
		log.Printf("warning: %s — search falls back to keywords and agents will fail until fixed", st.Error)
	}
	log.Printf("models: chat %s, vision %s, embed %s", st.ChatModel, orNone(st.VisionModel), st.EmbedModel)
	if st.AudioError != "" {
		log.Printf("note: %s", st.AudioError)
	}
	runner := agents.NewRunner(b)
	if !*noAgents {
		runner.Start(ctx)
	}

	token := os.Getenv("BRAIN_TOKEN")
	if token == "" {
		if !strings.HasPrefix(*addr, "127.0.0.1") && !strings.HasPrefix(*addr, "localhost") {
			log.Fatal("refusing to listen on a non-local address without BRAIN_TOKEN set")
		}
		log.Print("note: BRAIN_TOKEN not set; API is unauthenticated (localhost only)")
	}
	apiSrv := &api.Server{B: b, Agents: runner, Token: token, Push: pushSvc, Web: webui.Handler()}
	if *tlsDir != "" {
		apiSrv.CACert = filepath.Join(*tlsDir, tlsutil.CACert)
	}
	handler := apiSrv.Handler()
	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second, // request bodies are small; chat streams are writes
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	servers := []*http.Server{srv}
	if *tlsDir != "" {
		tlsSrv := &http.Server{Addr: *tlsAddr, Handler: handler, ReadHeaderTimeout: srv.ReadHeaderTimeout,
			ReadTimeout: srv.ReadTimeout, IdleTimeout: srv.IdleTimeout, MaxHeaderBytes: srv.MaxHeaderBytes}
		servers = append(servers, tlsSrv)
		go func() {
			log.Printf("HTTPS on https://%s (certificate in %s)", *tlsAddr, *tlsDir)
			err := tlsSrv.ListenAndServeTLS(filepath.Join(*tlsDir, tlsutil.ServerCert), filepath.Join(*tlsDir, tlsutil.ServerKey))
			if err != nil && err != http.ErrServerClosed {
				log.Printf("HTTPS: %v", err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, s := range servers {
			s.Shutdown(shutdown)
		}
	}()
	log.Printf("brain %s: vault %s, listening on http://%s", api.Version, v.Root, *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// tlsCmd makes (or renews) the private CA and server certificate.
func tlsCmd(args []string) {
	fl := flag.NewFlagSet("tls", flag.ExitOnError)
	dir := fl.String("dir", env("BRAIN_TLS_DIR", "/etc/brain/tls"), "where to write ca.crt, server.crt and server.key")
	fl.Parse(args)
	names := fl.Args()
	if len(names) == 0 {
		fmt.Fprintln(os.Stderr, "usage: brain tls [--dir DIR] <name-or-ip> …   e.g. brain tls agentserver.netbird.cloud 100.102.37.152")
		os.Exit(2)
	}
	if err := tlsutil.Init(*dir, names); err != nil {
		log.Fatal(err)
	}
	fp, _ := tlsutil.Fingerprint(filepath.Join(*dir, tlsutil.CACert))
	fmt.Printf("✓ certificate for %s in %s\n  CA fingerprint (SHA-256): %s\n", strings.Join(names, ", "), *dir, fp)
}

func clientCmd(cmd string, args []string) {
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	serverURL := fl.String("server", env("BRAIN_SERVER", "http://127.0.0.1:7777"), "brain server URL")
	token := fl.String("token", os.Getenv("BRAIN_TOKEN"), "API token")
	fl.Parse(args)
	c := client.New(*serverURL, *token)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	text := strings.Join(fl.Args(), " ")

	var err error
	switch cmd {
	case "tui":
		err = tui.Run(c)
	case "capture":
		if text == "" {
			data, _ := io.ReadAll(os.Stdin)
			text = string(data)
		}
		var n *vault.Note
		if n, err = c.Capture(ctx, text); err == nil {
			fmt.Println("captured →", n.Path)
		}
	case "ask":
		err = c.Chat(ctx, []ai.Message{{Role: "user", Content: text}}, func(e client.ChatEvent) {
			fmt.Print(e.Delta)
			if e.Done {
				fmt.Println()
				for _, s := range e.Sources {
					fmt.Printf("  · %s (%s)\n", s.Title, s.Path)
				}
			}
		})
	case "search":
		hits, e := c.Search(ctx, text)
		err = e
		for _, h := range hits {
			fmt.Printf("%s\n  %s\n  %s\n\n", h.Title, h.Path, h.Snippet)
		}
	case "agents":
		list, e := c.Agents(ctx)
		err = e
		for _, a := range list {
			state := "on"
			if !a.Enabled {
				state = "off"
			}
			if a.Error != "" {
				state = "ERROR: " + a.Error
			}
			fmt.Printf("%-24s %-9s every %-7s last %-10s %s\n", a.Name, a.Kind, a.EveryText, client.Ago(a.LastRun), state)
		}
	case "run":
		if err = c.RunAgent(ctx, text); err == nil {
			fmt.Println("started", text, "— results will appear in the vault; check `brain agents`")
		}
	case "models":
		err = modelsCmd(ctx, c, fl.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// modelsCmd: "brain models" lists; "brain models chat <name>" or
// "brain models vision <name|auto>" switches.
func modelsCmd(ctx context.Context, c *client.Client, args []string) error {
	if len(args) == 2 {
		name := args[1]
		switch args[0] {
		case "chat":
			if _, err := c.SetModels(ctx, &name, nil); err != nil {
				return err
			}
		case "vision":
			if name == "auto" {
				name = ""
			}
			if _, err := c.SetModels(ctx, nil, &name); err != nil {
				return err
			}
		default:
			return fmt.Errorf("usage: brain models [chat|vision <model>]")
		}
	} else if len(args) != 0 {
		return fmt.Errorf("usage: brain models [chat|vision <model>]")
	}
	m, err := c.Models(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("chat    %s\nvision  %s\nembed   %s\n\n", m.ChatModel, orNone(m.VisionActive), m.EmbedModel)
	for _, x := range m.Models {
		fmt.Printf("%-32s %6.1f GB  %s\n", x.Name, float64(x.Size)/1e9, strings.Join(x.Capabilities, ", "))
	}
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: brain <command> [flags]

server:  serve | reindex          (--vault, --addr, --ollama, --chat-model, --embed-model)
        (--vision-model, --whisper, --whisper-model, --whisper-lang, --num-ctx, --no-agents)
        (--tls-dir, --tls-addr, --public-url)
         tls [--dir DIR] <name-or-ip> …   make the HTTPS certificate
client:  tui | capture | ask | search | agents | run | models   (--server, --token)

env: BRAIN_VAULT BRAIN_ADDR BRAIN_TOKEN OLLAMA_URL BRAIN_CHAT_MODEL BRAIN_VISION_MODEL
     BRAIN_EMBED_MODEL BRAIN_NUM_CTX BRAIN_WHISPER BRAIN_WHISPER_MODEL BRAIN_WHISPER_LANG
     BRAIN_FFMPEG BRAIN_PDFTOTEXT BRAIN_NO_AGENTS BRAIN_TLS_DIR BRAIN_TLS_ADDR
     BRAIN_PUBLIC_URL BRAIN_SERVER
`)
	os.Exit(2)
}
