package main

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agent/queue"
)

func fmtBoolPtr(b *bool) string {
	if b == nil {
		return "nil"
	}
	return strconv.FormatBool(*b)
}

// TestSNMPUpOffIsNilBindFailureIsFalse (#235, audit PF3-F1): nil means SNMP
// is turned off, and only that -- the server then drops the snmp self-test
// target. A failed bind is SNMP configured but not answering, which must be
// false so the self-test fails visibly instead of silently skipping SNMP.
func TestSNMPUpOffIsNilBindFailureIsFalse(t *testing.T) {
	t.Run("turned off", func(t *testing.T) {
		t.Setenv(envSNMP, "0")
		in, _ := newTestIntake(t, queue.Config{})
		detector, inv := newSNMPRoad(in, discardLogger())
		if got := snmpUp(inv, detector); got != nil {
			t.Errorf("snmpUp with %s=0 = %s, want nil", envSNMP, fmtBoolPtr(got))
		}
	})
	t.Run("bind failed", func(t *testing.T) {
		// Unparseable rather than privileged: see
		// TestNewSNMPRoadBindFailureIsHandled for why.
		t.Setenv(envSNMPListen, "127.0.0.1:not-a-port")
		in, _ := newTestIntake(t, queue.Config{})
		detector, inv := newSNMPRoad(in, discardLogger())
		if got := snmpUp(inv, detector); got == nil || *got {
			t.Errorf("snmpUp after a failed bind = %s, want false", fmtBoolPtr(got))
		}
	})
}

// TestSNMPUpTrueWhileRunningFalseAfterStop (#235, audit PF3-F1): snmp_up
// follows the detector, not the start-up result. While it runs it is
// true; once the detector has stopped the listener no longer answers, and
// a value fixed at start-up would keep claiming true.
func TestSNMPUpTrueWhileRunningFalseAfterStop(t *testing.T) {
	t.Setenv(envSNMPListen, "127.0.0.1:0")
	in, _ := newTestIntake(t, queue.Config{})
	detector, inv := newSNMPRoad(in, discardLogger())
	if detector == nil {
		t.Fatal("expected a non-nil detector when the bind succeeds")
	}

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		runSNMPRoad(runCtx, detector, discardLogger())
		close(done)
	}()

	if got := snmpUp(inv, detector); got == nil || !*got {
		t.Errorf("snmpUp while running = %s, want true", fmtBoolPtr(got))
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runSNMPRoad did not return after its context was cancelled")
	}
	if got := snmpUp(inv, detector); got == nil || *got {
		t.Errorf("snmpUp after the detector stopped = %s, want false", fmtBoolPtr(got))
	}
}

// TestSNMPDetectorReportsTheBoundPort (#235, audit PF3-F1): the heartbeat's
// snmp_port must be the port really bound, not the configured one -- with
// ":0" the configured port is 0, and the kernel picks the real one. The
// port is proved real by trying to bind it again, which must fail.
func TestSNMPDetectorReportsTheBoundPort(t *testing.T) {
	t.Setenv(envSNMPListen, "127.0.0.1:0")
	in, _ := newTestIntake(t, queue.Config{})
	detector, _ := newSNMPRoad(in, discardLogger())
	if detector == nil {
		t.Fatal("expected a non-nil detector when the bind succeeds")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runSNMPRoad(runCtx, detector, discardLogger()) // closes the socket on return
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	port := detector.Port()
	if port <= 0 || port > 65535 {
		t.Fatalf("detector.Port() = %d, want the real bound port", port)
	}
	if conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}); err == nil {
		_ = conn.Close()
		t.Errorf("port %d is free; detector.Port() does not name the socket it bound", port)
	}

	got := snmpPort(detector)
	if got == nil || *got != port {
		t.Errorf("snmpPort(detector) = %v, want %d", got, port)
	}
}

// TestSNMPPortUnknownWithoutADetector (#235): with SNMP off or its bind
// failed there is no port to report, so the heartbeat leaves snmp_port out
// rather than sending 0.
func TestSNMPPortUnknownWithoutADetector(t *testing.T) {
	if got := snmpPort(nil); got != nil {
		t.Errorf("snmpPort(nil) = %d, want nil", *got)
	}
}
