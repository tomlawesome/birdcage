package snmp

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The node id comes from opencanary.conf when it can be used. Any other
// file gives the default and a warning, never a refusal to start.
func TestNewReadsTheNodeID(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		conf     string
		want     string
		wantWarn bool
	}{
		"usable":       {`{"device.node_id": "office-nas", "ftp.enabled": true}`, "office-nas", false},
		"not JSON":     {`device.node_id = office-nas`, DefaultNodeID, true},
		"no node id":   {`{"ftp.enabled": true}`, DefaultNodeID, true},
		"empty":        {`{"device.node_id": ""}`, DefaultNodeID, true},
		"not a string": {`{"device.node_id": 7}`, DefaultNodeID, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "opencanary.conf")
			if err := os.WriteFile(path, []byte(tc.conf), 0o600); err != nil {
				t.Fatal(err)
			}
			d, warning := New(Config{ConfPath: path}, (&collector{}).submit, quietLogger())
			if d.nodeID != tc.want {
				t.Errorf("node id = %q, want %q", d.nodeID, tc.want)
			}
			if (warning != "") != tc.wantWarn {
				t.Errorf("warning = %q, want one: %v", warning, tc.wantWarn)
			}
		})
	}
}

// #235: the heartbeat sends the port the socket really bound and whether
// the listener is up now, so both follow Open and the end of Run.
func TestPortAndRunningFollowTheSocket(t *testing.T) {
	t.Parallel()

	d, _ := New(Config{
		ListenAddr: "127.0.0.1:0",
		ConfPath:   filepath.Join(t.TempDir(), "absent.conf"),
	}, (&collector{}).submit, quietLogger())
	if d.Port() != 0 || d.Running() {
		t.Fatalf("before Open: port %d, running %v; want 0, false", d.Port(), d.Running())
	}

	if err := d.Open(); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if want := d.conn.LocalAddr().(*net.UDPAddr).Port; d.Port() != want || want == 0 {
		t.Errorf("Port() = %d, want the bound port %d", d.Port(), want)
	}
	if !d.Running() {
		t.Error("Running() = false after Open")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not stop")
	}
	if d.Running() {
		t.Error("Running() = true after Run returned")
	}
}

// A port that is already taken leaves the listener off, and says so.
func TestOpenOnATakenPortIsNotRunning(t *testing.T) {
	t.Parallel()

	taken, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()

	d, _ := New(Config{
		ListenAddr: taken.LocalAddr().String(),
		ConfPath:   filepath.Join(t.TempDir(), "absent.conf"),
	}, (&collector{}).submit, quietLogger())
	if err := d.Open(); err == nil {
		t.Fatal("Open on a taken port succeeded")
	}
	if d.Port() != 0 || d.Running() {
		t.Errorf("port %d, running %v after a failed Open; want 0, false", d.Port(), d.Running())
	}
}
