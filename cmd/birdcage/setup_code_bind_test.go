package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Issue #235 (finding A-R1): the one-time setup code must reach the log only
// once every listener has bound. These tests run the real binary (the
// start-up sequence is inline in main, so the smallest boundary that reaches
// listener binding is the process itself) with one listen address taken by
// another socket, or all free, and read the combined output. The code must
// be released only after the dashboard, ingest and enrolment listeners have
// bound; the old order printed it before any of them did.

// lockedBuffer is a bytes.Buffer safe to read while the child process writes.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startupCommand is the binary, not yet started, with the given dashboard,
// ingest and enrolment addresses and a data directory of its own (dir), which
// will hold the database (birdcage.db) and the CA (ca/).
func startupCommand(ctx context.Context, t *testing.T, httpAddr, ingestAddr, enrolAddr string) (cmd *exec.Cmd, dir string) {
	t.Helper()
	bin := usageBinary(t)
	tmp := t.TempDir()
	caDir := filepath.Join(tmp, "ca")
	if err := os.Mkdir(caDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(tmp, "auth.key")
	if err := os.WriteFile(keyFile, bytes.Repeat([]byte("k"), 32), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(ctx, bin) //nolint:gosec // test fixture, runs the binary this test just built
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(),
		envHTTPAddr+"="+httpAddr,
		envIngestAddr+"="+ingestAddr,
		envEnrolAddr+"="+enrolAddr,
		envCADir+"="+caDir,
		"BIRDCAGE_AUTH_KEY_FILE="+keyFile,
		envDBPath+"="+filepath.Join(tmp, "birdcage.db"),
	)
	return cmd, tmp
}

// runStartup starts the binary with the given dashboard, ingest and
// enrolment addresses and returns its combined output. When wantServing, it
// waits until the setup-code line is logged, then stops the process;
// otherwise it waits for exit (exited is false if it was still running at
// the 20 second limit).
func runStartup(t *testing.T, httpAddr, ingestAddr, enrolAddr string, wantServing bool) (output string, exited bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd, _ := startupCommand(ctx, t, httpAddr, ingestAddr, enrolAddr)
	var out lockedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting birdcage: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // it is killed or fails on purpose; the output is what counts
		close(done)
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return out.String(), ctx.Err() == nil
		case <-tick.C:
			if wantServing && authSetupCodeLine.MatchString(out.String()) {
				cancel()
				<-done
				return out.String(), false
			}
		}
	}
}

// Each case takes one of the three listen addresses; the other two are free.
// On the old order the code line is printed before any bind, so every case
// would fail on the final assertion.
func TestNoSetupCodeLoggedWhenListenerCannotBind(t *testing.T) {
	for _, busy := range []string{"dashboard", "ingest", "enrolment"} {
		t.Run(busy, func(t *testing.T) {
			occupier, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("occupying the %s address: %v", busy, err)
			}
			defer func() { _ = occupier.Close() }()

			addrs := map[string]string{
				"dashboard": usageFreeAddr(t), "ingest": usageFreeAddr(t), "enrolment": usageFreeAddr(t),
			}
			addrs[busy] = occupier.Addr().String()

			output, exited := runStartup(t, addrs["dashboard"], addrs["ingest"], addrs["enrolment"], false)
			if !exited {
				t.Fatalf("birdcage kept running although the %s address was taken; output:\n%s", busy, output)
			}
			if authSetupCodeLine.MatchString(output) {
				t.Errorf("setup code was logged although the %s listener could not bind; output:\n%s", busy, output)
			}
		})
	}
}

func TestSetupCodeLoggedWhenEveryListenerBinds(t *testing.T) {
	output, _ := runStartup(t, usageFreeAddr(t), usageFreeAddr(t), usageFreeAddr(t), true)
	if got := authSetupCodeLine.FindAllString(output, -1); len(got) != 1 {
		t.Errorf("setup code lines after a normal start = %d, want 1; output:\n%s", len(got), output)
	}
}
