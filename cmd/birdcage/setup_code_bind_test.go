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
// listener binding is the process itself) with the dashboard address either
// taken by another socket or free, and read the combined output.
//
// Seam the code needs: ReleaseCodes must run after the dashboard, ingest and
// enrolment listeners are bound, not before serveAll starts them.

// runStartup starts the binary with httpAddr as the dashboard address and
// returns its combined output. When wantServing, it waits until the dashboard
// logs the setup-code line, then stops the process; otherwise it waits for exit.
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

func runStartup(t *testing.T, httpAddr string, wantServing bool) (output string, exited bool) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin) //nolint:gosec // test fixture, runs the binary this test just built
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(),
		envHTTPAddr+"="+httpAddr,
		envIngestAddr+"="+usageFreeAddr(t),
		envEnrolAddr+"="+usageFreeAddr(t),
		envCADir+"="+caDir,
		"BIRDCAGE_AUTH_KEY_FILE="+keyFile,
		envDBPath+"="+filepath.Join(tmp, "birdcage.db"),
	)
	var out lockedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting birdcage: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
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

func TestNoSetupCodeLoggedWhenListenerCannotBind(t *testing.T) {
	occupier, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupying the dashboard address: %v", err)
	}
	defer occupier.Close()

	output, exited := runStartup(t, occupier.Addr().String(), false)
	if !exited {
		t.Fatalf("birdcage kept running although the dashboard address was taken; output:\n%s", output)
	}
	if authSetupCodeLine.MatchString(output) {
		t.Errorf("setup code was logged although a listener could not bind; output:\n%s", output)
	}
}

func TestSetupCodeLoggedWhenEveryListenerBinds(t *testing.T) {
	output, _ := runStartup(t, usageFreeAddr(t), true)
	if got := authSetupCodeLine.FindAllString(output, -1); len(got) != 1 {
		t.Errorf("setup code lines after a normal start = %d, want 1; output:\n%s", len(got), output)
	}
}
