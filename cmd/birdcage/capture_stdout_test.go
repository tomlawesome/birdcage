package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestCaptureStdoutTakesOutputLargerThanAPipe checks that captureStdout
// returns exactly what fn wrote even when that is far more than a pipe
// holds (issue #265). A helper that reads the pipe only after fn returns
// blocks the writer forever once the pipe is full.
//
// The capture runs in a goroutine and the test fails after a bounded wait
// instead of hanging the whole suite. When the bug is present the writer
// goroutine (and the capture goroutine around it) stay blocked and are
// left behind after the failure; that is acceptable for a failing test.
func TestCaptureStdoutTakesOutputLargerThanAPipe(t *testing.T) {
	const total = 256 * 1024
	sizes := []int{1, 7, 100, 4096, 8191, 8192, 65535, 65536, 3, 12345}

	// Build the expected text with distinguishable content so a dropped or
	// reordered chunk is caught, not just a wrong length.
	var want strings.Builder
	for i := 0; want.Len() < total; i++ {
		n := sizes[i%len(sizes)]
		if rest := total - want.Len(); n > rest {
			n = rest
		}
		chunk := make([]byte, n)
		for j := range chunk {
			chunk[j] = byte('a' + (i+j)%26)
		}
		want.Write(chunk)
	}
	expected := want.String()

	write := func() error {
		s := expected
		for i := 0; len(s) > 0; i++ {
			n := sizes[i%len(sizes)]
			if n > len(s) {
				n = len(s)
			}
			if _, err := os.Stdout.WriteString(s[:n]); err != nil {
				return err
			}
			s = s[n:]
		}
		return nil
	}

	type result struct {
		out string
		err error
	}
	realStdout := os.Stdout
	done := make(chan result, 1)
	go func() {
		out, err := captureStdout(t, write)
		done <- result{out, err}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("function under capture returned error: %v", res.err)
		}
		if len(res.out) != len(expected) {
			t.Fatalf("captured %d bytes, want %d", len(res.out), len(expected))
		}
		if res.out != expected {
			t.Fatalf("captured text differs from what was written")
		}
	case <-time.After(10 * time.Second):
		// The helper never restored os.Stdout; do it so later output works.
		os.Stdout = realStdout
		t.Fatalf("captureStdout did not return within 10s for %d bytes of output: "+
			"the writer is blocked on a full pipe because nothing reads it while fn runs", len(expected))
	}
}
