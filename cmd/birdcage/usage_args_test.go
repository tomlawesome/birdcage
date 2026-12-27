package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Issue #248: `birdcage --help` must print usage and exit 0; an unknown
// argument must print an error and exit non-zero before any start-up.
// These tests run the real built binary, point its listen addresses at
// free loopback ports, and check the exit code, the output and that
// nothing was ever listening.

var (
	usageBinOnce sync.Once
	usageBinPath string
	usageBinErr  error
)

// removeUsageBinary deletes the folder usageBinary built into, if it built
// one. TestMain calls it once every test has finished: the binary is about
// 33 MB and nothing else removes it.
func removeUsageBinary() {
	if usageBinPath != "" {
		_ = os.RemoveAll(filepath.Dir(usageBinPath))
	}
}

// usageBinary builds cmd/birdcage once per test run.
func usageBinary(t *testing.T) string {
	t.Helper()
	usageBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "birdcage-usage-bin")
		if err != nil {
			usageBinErr = err
			return
		}
		usageBinPath = filepath.Join(dir, "birdcage")
		// -buildvcs=false: the CI checkout has no usable VCS state, and go build
		// refuses to stamp the binary there ("error obtaining VCS status").
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", usageBinPath, ".") //nolint:gosec // test fixture, fixed go build arguments
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			usageBinErr = errors.New("go build: " + err.Error() + "\n" + string(out))
		}
	})
	if usageBinErr != nil {
		t.Fatalf("building the birdcage binary: %v", usageBinErr)
	}
	return usageBinPath
}

// usageFreeAddr returns a loopback address nothing listens on (the
// port is released before returning).
func usageFreeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving a port: %v", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatalf("releasing the port: %v", err)
	}
	return addr
}

func usageAccepting(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close() // probe connection only; close error is irrelevant
	return true
}

type runResult struct {
	stdout, stderr string
	exitCode       int
	listened       bool // something accepted on a configured address while running
	dbCreated      bool // the database file exists afterwards
	timedOut       bool
}

// runBirdcage runs the binary with args and listen addresses aimed at
// free loopback ports. It stops early (killing the process) if a
// configured port starts accepting, i.e. the server started.
func runBirdcage(t *testing.T, args ...string) runResult {
	t.Helper()
	bin := usageBinary(t)
	httpAddr, ingestAddr, enrolAddr := usageFreeAddr(t), usageFreeAddr(t), usageFreeAddr(t)
	tmp := t.TempDir()
	caDir := filepath.Join(tmp, "ca")
	if err := os.Mkdir(caDir, 0o700); err != nil {
		t.Fatal(err)
	}

	keyFile := filepath.Join(tmp, "auth.key")
	if err := os.WriteFile(keyFile, bytes.Repeat([]byte("k"), 32), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // test fixture, runs the binary this test just built
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(),
		envHTTPAddr+"="+httpAddr,
		envIngestAddr+"="+ingestAddr,
		envEnrolAddr+"="+enrolAddr,
		envCADir+"="+caDir,
		"BIRDCAGE_AUTH_KEY_FILE="+keyFile,
		envDBPath+"="+filepath.Join(tmp, "birdcage.db"),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting %v: %v", args, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	res := runResult{}
	var waitErr error
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case waitErr = <-done:
			break loop
		case <-tick.C:
			for _, a := range []string{httpAddr, ingestAddr, enrolAddr} {
				if usageAccepting(a) {
					res.listened = true
				}
			}
			if res.listened {
				cancel()
				waitErr = <-done
				break loop
			}
		}
	}
	res.timedOut = ctx.Err() == context.DeadlineExceeded
	res.stdout, res.stderr = stdout.String(), stderr.String()
	_, statErr := os.Stat(filepath.Join(tmp, "birdcage.db"))
	res.dbCreated = statErr == nil
	var ee *exec.ExitError
	switch {
	case waitErr == nil:
		res.exitCode = 0
	case errors.As(waitErr, &ee):
		res.exitCode = ee.ExitCode() // -1 when killed by the harness
	default:
		t.Fatalf("running %v: %v", args, waitErr)
	}
	// Nothing may be listening afterwards either.
	for _, a := range []string{httpAddr, ingestAddr, enrolAddr} {
		if usageAccepting(a) {
			res.listened = true
		}
	}
	return res
}

func TestHelpPrintsUsageAndExitsZero(t *testing.T) {
	for _, flag := range []string{"--help", "-h", "help"} {
		t.Run(flag, func(t *testing.T) {
			r := runBirdcage(t, flag)
			if r.listened {
				t.Errorf("birdcage %s started a listener; want usage only", flag)
			}
			if r.timedOut {
				t.Fatalf("birdcage %s did not return within 20s (it started the server?)\nstderr: %s", flag, r.stderr)
			}
			if r.exitCode != 0 {
				t.Errorf("birdcage %s exit code = %d, want 0\nstderr: %s", flag, r.exitCode, r.stderr)
			}
			if r.stderr != "" {
				t.Errorf("birdcage %s wrote to stderr, want it empty: %q", flag, r.stderr)
			}
			if !strings.Contains(r.stdout, "Usage: birdcage [command]\n") {
				t.Errorf("birdcage %s stdout lacks the line %q:\n%q", flag, "Usage: birdcage [command]", r.stdout)
			}
			for _, name := range []string{"version", "agent", "settings"} {
				if !strings.Contains(r.stdout, name) {
					t.Errorf("birdcage %s stdout does not name the %q command:\n%q", flag, name, r.stdout)
				}
			}
		})
	}
}

func TestUnknownArgumentExitsNonZeroBeforeStartup(t *testing.T) {
	for _, arg := range []string{"--no-such-flag", "bogus"} {
		t.Run(arg, func(t *testing.T) {
			r := runBirdcage(t, arg)
			if r.listened {
				t.Errorf("birdcage %s started a listener; want refusal before start-up", arg)
			}
			if r.timedOut {
				t.Fatalf("birdcage %s did not return within 20s (it started the server?)", arg)
			}
			if r.exitCode == 0 {
				t.Errorf("birdcage %s exit code = 0, want non-zero", arg)
			}
			if strings.TrimSpace(r.stderr) == "" {
				t.Errorf("birdcage %s wrote nothing to stderr, want an error", arg)
			}
			if !strings.Contains(r.stderr, arg) {
				t.Errorf("birdcage %s stderr does not name the argument: %q", arg, r.stderr)
			}
		})
	}
}
