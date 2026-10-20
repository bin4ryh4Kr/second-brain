package brain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/secondbrain/server/internal/vault"
)

// Backups are git commits of the vault, made on the server every night.
// Every note's history is kept, so a deleted or overwritten note can be
// restored from any earlier night. If the vault repo has a remote named
// "origin", each snapshot is pushed there too (an off-site copy).

// Snapshot is one backup.
type Snapshot struct {
	Commit  string `json:"commit"`
	At      int64  `json:"at"`
	Message string `json:"message"`
}

// BackupStatus is shown in Settings.
type BackupStatus struct {
	Enabled bool       `json:"enabled"`
	Hour    int        `json:"hour"`
	Error   string     `json:"error,omitempty"`
	Remote  string     `json:"remote,omitempty"`
	Last    *Snapshot  `json:"last,omitempty"`
	Recent  []Snapshot `json:"recent"`
}

var gitMu sync.Mutex // one git command at a time in the vault

const gitignore = `# Written by Second Brain: the index and settings (including secrets) are
# rebuilt or kept on the server, never in backups.
.brain/
.trash/
.obsidian/workspace*
.tmp-*
`

func (b *Brain) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		"-c", "user.name=Second Brain", "-c", "user.email=brain@localhost",
		"-c", "core.quotepath=off", "-c", "safe.directory=" + b.Vault.Root,
	}, args...)...)
	cmd.Dir = b.Vault.Root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("git isn't installed on the server (sudo apt install git)")
	}
	if err != nil {
		return stdout.String(), fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (b *Brain) ensureRepo(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(b.Vault.Root, ".git")); err == nil {
		return nil
	}
	if _, err := b.git(ctx, "init", "-q", "-b", "main"); err != nil {
		return err
	}
	ignore := filepath.Join(b.Vault.Root, ".gitignore")
	if _, err := os.Stat(ignore); os.IsNotExist(err) {
		return os.WriteFile(ignore, []byte(gitignore), 0o644)
	}
	return nil
}

// Backup commits every change in the vault. It returns nil, nil when there
// was nothing new to save.
func (b *Brain) Backup(ctx context.Context, message string) (*Snapshot, error) {
	gitMu.Lock()
	defer gitMu.Unlock()
	if err := b.ensureRepo(ctx); err != nil {
		return nil, err
	}
	if _, err := b.git(ctx, "add", "-A"); err != nil {
		return nil, err
	}
	if _, err := b.git(ctx, "diff", "--cached", "--quiet"); err == nil {
		return nil, nil // nothing staged
	}
	if _, err := b.git(ctx, "commit", "-q", "--no-verify", "-m", message); err != nil {
		return nil, err
	}
	snaps, err := b.snapshots(ctx, "", 1)
	if err != nil || len(snaps) == 0 {
		return nil, err
	}
	if remote, _ := b.git(ctx, "remote"); strings.Contains(remote, "origin") {
		if _, err := b.git(ctx, "push", "-q", "origin", "HEAD"); err != nil {
			log.Printf("backup: push to origin: %v", err)
		}
	}
	return &snaps[0], nil
}

func (b *Brain) snapshots(ctx context.Context, file string, limit int) ([]Snapshot, error) {
	args := []string{"log", "--format=%H%x1f%ct%x1f%s", "-n", strconv.Itoa(limit)}
	if file != "" {
		args = append(args, "--follow", "--", file)
	}
	out, err := b.git(ctx, args...)
	if err != nil {
		if strings.Contains(err.Error(), "does not have any commits") {
			return []Snapshot{}, nil
		}
		return nil, err
	}
	snaps := []Snapshot{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) != 3 {
			continue
		}
		at, _ := strconv.ParseInt(f[1], 10, 64)
		snaps = append(snaps, Snapshot{Commit: f[0], At: at, Message: f[2]})
	}
	return snaps, nil
}

// History lists the snapshots in which a note changed, newest first.
func (b *Brain) History(ctx context.Context, p string) ([]Snapshot, error) {
	if _, err := b.Vault.Read(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err // rejects bad paths before they reach git
	}
	gitMu.Lock()
	defer gitMu.Unlock()
	if _, err := os.Stat(filepath.Join(b.Vault.Root, ".git")); err != nil {
		return []Snapshot{}, nil
	}
	return b.snapshots(ctx, p, 60)
}

func hexCommit(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// Version returns a note as it was in a snapshot.
func (b *Brain) Version(ctx context.Context, p, commit string) (*vault.Note, error) {
	if !hexCommit(commit) {
		return nil, fmt.Errorf("%w: bad snapshot id", ErrInvalid)
	}
	if _, err := b.Vault.Read(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	gitMu.Lock()
	out, err := b.git(ctx, "show", commit+":"+p)
	gitMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("%w: %s isn't in that snapshot", os.ErrNotExist, p)
	}
	return vault.Parse(p, []byte(out), time.Now()), nil
}

// Restore puts a note back as it was in a snapshot. The current version is
// in the snapshot history too, so a restore can itself be undone.
func (b *Brain) Restore(ctx context.Context, p, commit string) (*vault.Note, error) {
	old, err := b.Version(ctx, p, commit)
	if err != nil {
		return nil, err
	}
	if _, err := b.Backup(ctx, "Before restoring "+p); err != nil {
		log.Printf("backup before restore: %v", err)
	}
	return old, b.Save(old)
}

// BackupInfo reports the backup schedule and recent snapshots.
func (b *Brain) BackupInfo(ctx context.Context) BackupStatus {
	s := b.Settings()
	st := BackupStatus{Enabled: !s.BackupOff, Hour: s.BackupHour, Recent: []Snapshot{}}
	gitMu.Lock()
	defer gitMu.Unlock()
	if _, err := exec.LookPath("git"); err != nil {
		st.Error = "git isn't installed on the server (sudo apt install git)"
		return st
	}
	if _, err := os.Stat(filepath.Join(b.Vault.Root, ".git")); err != nil {
		return st
	}
	if snaps, err := b.snapshots(ctx, "", 10); err == nil {
		st.Recent = snaps
		if len(snaps) > 0 {
			st.Last = &snaps[0]
		}
	} else {
		st.Error = err.Error()
	}
	if out, err := b.git(ctx, "remote", "get-url", "origin"); err == nil {
		st.Remote = redactURL(strings.TrimSpace(out))
	}
	return st
}

// redactURL hides a password in https://user:pass@host remotes.
func redactURL(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		if j := strings.Index(u[i+3:], "@"); j >= 0 {
			return u[:i+3] + "…@" + u[i+3+j+1:]
		}
	}
	return u
}

// backupLoop makes the nightly snapshot at the chosen hour.
func (b *Brain) backupLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	lastDay := ""
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s := b.Settings()
			day := now.Format("2006-01-02")
			if s.BackupOff || now.Hour() != s.BackupHour || day == lastDay {
				continue
			}
			lastDay = day
			snap, err := b.Backup(ctx, "Nightly snapshot "+day)
			switch {
			case err != nil:
				log.Printf("backup: %v", err)
				b.notify("Backup failed", err.Error(), "")
			case snap != nil:
				log.Printf("backup: snapshot %s", snap.Commit[:8])
				b.Events.Publish(Event{Type: "backup", Data: snap})
			}
		}
	}
}
