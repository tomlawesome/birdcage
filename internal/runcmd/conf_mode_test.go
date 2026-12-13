package runcmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The conf the enrol and upgrade output writes is mounted read-only into
// OpenCanary, which runs as a non-root user inside the container. A conf
// that came out mode 0600 (an operator's umask 077) is unreadable there and
// OpenCanary dies at start. So whatever the operator's umask, the file the
// pasted script leaves must be mode 0644 by the time `docker run` is
// reached.
func TestWrittenOpenCanaryConfIsWorldReadableWhateverTheUmask(t *testing.T) {
	var script bytes.Buffer
	if err := WriteOpenCanaryRun(&script, OpenCanaryConfig{Image: "opencanary:latest", Conf: []byte("{\n  \"device.node_id\": \"office-nas\"\n}\n")}); err != nil {
		t.Fatalf("WriteOpenCanaryRun: %v", err)
	}
	for _, umask := range []string{"077", "027", "0277", "022"} {
		t.Run("umask "+umask, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			// A stand-in docker that records the conf's mode at the moment
			// the container would be started.
			stub := "#!/bin/sh\nstat -c %a opencanary.conf > docker-saw-mode\n"
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			work := filepath.Join(dir, "work")
			if err := os.Mkdir(work, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-c", "umask "+umask+"; "+script.String())
			cmd.Dir = work
			cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + dir}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("running the printed script: %v\n%s", err, out)
			}
			saw, err := os.ReadFile(filepath.Join(work, "docker-saw-mode"))
			if err != nil {
				t.Fatalf("docker run was never reached: %v", err)
			}
			if got := strings.TrimSpace(string(saw)); got != "644" {
				t.Errorf("under umask %s the conf is mode %s when docker run starts, want 644 (OpenCanary's user could not read it)", umask, got)
			}
		})
	}
}
