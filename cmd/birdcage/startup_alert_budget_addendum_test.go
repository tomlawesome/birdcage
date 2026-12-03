package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Issue #49 slice 3b addendum, B35 to B38 (cmd/birdcage side).
//
// Pinned: diskBytesFromStatfs(blocks, frsize, bsize uint64) int64 (B38; the
// name is the test writer's, the addendum names none).

func budgetCfgLog(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// B35: the disk WARN line prints the error itself, never "(<nil>)".
func TestB35_TheDiskWarnLinePrintsTheError(t *testing.T) {
	stubDisk(t, 0, errors.New("statfs failed"))
	var buf bytes.Buffer
	env := map[string]string{envDBPath: filepath.Join(t.TempDir(), "birdcage.db")}
	if _, err := loadStartupConfig(startupEnv(t, env), budgetCfgLog(&buf), discardLog(), discardLog(), discardLog()); err != nil {
		t.Fatalf("loadStartupConfig: %v", err)
	}
	var warn string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=WARN") {
			warn = l
		}
	}
	if warn == "" {
		t.Fatalf("no WARN line; log:\n%s", buf.String())
	}
	if strings.Contains(warn, "<nil>") {
		t.Errorf("the WARN line prints (<nil>): %s", warn)
	}
	if !strings.Contains(warn, "statfs failed") {
		t.Errorf("the WARN line does not carry the error: %s", warn)
	}
}

// B36: when the budget in force is 0 the start-up line says it is off and why.
func TestB36_AZeroBudgetIsLoggedAsOffWithItsReason(t *testing.T) {
	for _, c := range []struct {
		name   string
		env    map[string]string
		reason string
	}{
		{"set to 0", map[string]string{envAlertsMaxBytes: "0"}, "set to 0"},
		{"no default on Postgres", map[string]string{envDatabaseURL: "postgres://birdcage@db.example.invalid/birdcage"}, "no default on Postgres"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubDisk(t, 100*gb, nil)
			var buf bytes.Buffer
			env := map[string]string{envDBPath: filepath.Join(t.TempDir(), "birdcage.db")}
			for k, v := range c.env {
				env[k] = v
			}
			cfg, err := loadStartupConfig(startupEnv(t, env), budgetCfgLog(&buf), discardLog(), discardLog(), discardLog())
			if err != nil {
				t.Fatalf("loadStartupConfig: %v", err)
			}
			if cfg.alertsMaxBytes != 0 {
				t.Fatalf("budget = %d, want 0", cfg.alertsMaxBytes)
			}
			found := false
			for _, l := range strings.Split(buf.String(), "\n") {
				if strings.Contains(l, envAlertsMaxBytes) && strings.Contains(strings.ToLower(l), "off") && strings.Contains(l, c.reason) {
					found = true
				}
			}
			if !found {
				t.Errorf("no start-up line names %s, says the budget is off and gives %q; log:\n%s", envAlertsMaxBytes, c.reason, buf.String())
			}
		})
	}
}

// B36: the startupConfig comment lists the source "none".
func TestB36_TheStartupConfigCommentListsTheSourceNone(t *testing.T) {
	src, err := os.ReadFile("startup.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)((?://[^\n]*\n\s*)+)alertsMaxBytes\s+int64`).FindSubmatch(src)
	if m == nil {
		t.Fatal("cannot find the comment above startupConfig.alertsMaxBytes")
	}
	if !strings.Contains(string(m[1]), `"none"`) {
		t.Errorf("the comment above alertsMaxBytes does not list the source \"none\":\n%s", m[1])
	}
}

// B37: docs/configuration.md says what Postgres does with removed rows' space
// and what the new index costs, in one paragraph.
func TestB37_TheConfigurationDocExplainsPostgresSpaceAndTheIndexCost(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	var para string
	for _, p := range strings.Split(string(doc), "\n\n") {
		if strings.Contains(p, "VACUUM FULL") {
			para = p
		}
	}
	if para == "" {
		t.Fatal("no paragraph mentions VACUUM FULL")
	}
	for _, want := range []string{"Postgres", "vacuum", "shrink", "40 bytes", "index"} {
		if !strings.Contains(strings.ToLower(para), strings.ToLower(want)) {
			t.Errorf("the paragraph does not mention %q:\n%s", want, para)
		}
	}
}

// B38: on Linux the disk size is f_blocks x f_frsize, falling back to f_bsize
// when f_frsize is 0.
func TestB38_DiskSizeIsBlocksTimesFragmentSizeFallingBackToBlockSize(t *testing.T) {
	for _, c := range []struct {
		name                 string
		blocks, frsize, bsiz uint64
		want                 int64
	}{
		{"fragment size differs", 1000, 4096, 512, 4096000},
		{"fragment size 0 falls back", 1000, 0, 4096, 4096000},
		{"equal", 7, 4096, 4096, 28672},
		{"no blocks", 0, 4096, 512, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := diskBytesFromStatfs(c.blocks, c.frsize, c.bsiz); got != c.want {
				t.Errorf("diskBytesFromStatfs(%d, %d, %d) = %d, want %d", c.blocks, c.frsize, c.bsiz, got, c.want)
			}
		})
	}
}
