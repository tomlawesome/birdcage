package runcmd

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

// #235 (PR1-R1), written from spec-235-upgrade.md: a honeypot upgrade that
// carries a rendered conf first proves it can write opencanary.conf where it
// is pasted, before any docker command, and stops with nothing removed if not.
// Each test runs the printed script in a real shell with a stub `docker` first
// on PATH that only records its calls. Real docker is never run.

const (
	confCheckStep = "step='check opencanary.conf can be written'\n"
	pullStep      = "step='pull the current images'\n"
	confCheckTrap = "birdcage upgrade stopped at: check opencanary.conf can be written (nothing after it ran)\n"
	oldConfBody   = "{\"previous\": \"conf\"}\n"
)

var testConf = []byte("{\n  \"device.node_id\": \"office-nas\"\n}\n")

func cannotWriteMessage(dir string) string {
	return "birdcage upgrade: cannot write opencanary.conf in " + dir + ", so nothing has been removed. Go to a directory you can write to, such as your home directory, and paste the block again.\n"
}

// confVariant is one script shape that carries a conf.
type confVariant struct {
	name    string
	lure    *bool
	network bool
}

func confVariants() []confVariant {
	var out []confVariant
	for _, l := range []struct {
		n string
		p *bool
	}{{"lure on", boolPtr(true)}, {"lure off", boolPtr(false)}, {"lure unknown", nil}} {
		out = append(out, confVariant{l.n, l.p, false}, confVariant{l.n + " with network", l.p, true})
	}
	return out
}

func (v confVariant) input(withConf bool) UpgradeInput {
	in := precheckInput(v.lure)
	if v.network {
		in.HolderNetwork, in.HolderAddress = "canary-lan", "192.0.2.30"
	}
	if withConf {
		in.OpenCanaryConf = testConf
	}
	return in
}

// todayScript is what the script was before #235 for v's input with a conf:
// the same script with no conf, its start-opencanary run swapped for the one
// that writes the conf. It uses no new code.
func todayScript(t *testing.T, v confVariant) string {
	t.Helper()
	noConf := upgradeScriptFor(t, v.input(false))
	var plain, withConf bytes.Buffer
	if err := WriteOpenCanaryRun(&plain, OpenCanaryConfig{Image: "opencanary:latest"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteOpenCanaryRun(&withConf, OpenCanaryConfig{Image: "opencanary:latest", Conf: testConf}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(noConf, plain.String()); n != 1 {
		t.Fatalf("the no-conf script has %d opencanary runs, want 1", n)
	}
	return strings.Replace(noConf, plain.String(), withConf.String(), 1)
}

// scriptHeader is the two lines every upgrade script starts with.
func scriptHeader(t *testing.T, script string) string {
	t.Helper()
	i := strings.Index(script, "step=")
	if i < 0 {
		t.Fatal("no step in the script")
	}
	return script[:i]
}

// confShells are the shells to run in: sh, dash, and BusyBox ash if present.
func confShells(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, sh := range []string{"sh", "dash"} {
		if p, err := exec.LookPath(sh); err == nil {
			out[sh] = []string{p}
		}
	}
	if p, err := exec.LookPath("busybox"); err == nil {
		if exec.Command(p, "ash", "-c", "exit 0").Run() == nil {
			out["busybox ash"] = []string{p, "ash"}
		}
	}
	if len(out) == 0 {
		t.Skip("no POSIX shell on PATH")
	}
	return out
}

const confStubDocker = `#!/bin/sh
printf 'args:%s\n' "$*" >> "$LOG"
case "$*" in
  *"--rm -i"*) cat >/dev/null ;;
  "network inspect "*)
    if [ -n "$INSPECT_FAIL" ]; then echo "Error: network not found" >&2; exit 1; fi ;;
  "inspect "*)
    if [ -n "$LURE_RUNNING" ]; then echo true; fi ;;
esac
exit 0
`

type confRun struct {
	stdout, stderr string
	code           int
	calls          []string
}

// runConf feeds script to the shell on stdin (the way a paste arrives) in work,
// after `umask <umask>` when given. stubs adds executables first on PATH.
func runConf(t *testing.T, shell []string, script, work, umask string, stubs map[string]string, env ...string) confRun {
	t.Helper()
	bin := t.TempDir()
	all := map[string]string{"docker": confStubDocker}
	for k, v := range stubs {
		all[k] = v
	}
	for name, body := range all {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	logPath := filepath.Join(t.TempDir(), "log")
	// Made here so the script's umask does not decide whether stubs can log.
	if err := os.WriteFile(logPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if umask != "" {
		script = "umask " + umask + "\n" + script
	}
	cmd := exec.Command(shell[0], shell[1:]...)
	cmd.Dir = work
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append([]string{"PATH=" + bin + ":/usr/bin:/bin", "LOG=" + logPath, "HOME=" + work}, env...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running the shell: %v", err)
	}
	var calls []string
	if b, err := os.ReadFile(logPath); err == nil && len(b) > 0 {
		calls = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
	return confRun{so.String(), se.String(), code, calls}
}

func workDir(t *testing.T, parts ...string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(append([]string{base}, parts...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// assertRefused: exit 1, the one message and the trap line on stderr and
// nothing else (no shell error), no docker command of any kind, no "done".
func assertRefused(t *testing.T, r confRun, dir string) {
	t.Helper()
	if r.code != 1 {
		t.Errorf("exit code %d, want 1\nstderr:\n%s", r.code, r.stderr)
	}
	if want := cannotWriteMessage(dir) + confCheckTrap; r.stderr != want {
		t.Errorf("stderr\nwant:\n%q\ngot:\n%q", want, r.stderr)
	}
	if len(r.calls) != 0 {
		t.Errorf("docker ran before the check stopped the script:\n%s", strings.Join(r.calls, "\n"))
	}
	if strings.Contains(r.stdout, "birdcage upgrade: done") {
		t.Errorf("the script ran to completion:\n%s", r.stdout)
	}
}

func confScript(t *testing.T) string {
	t.Helper()
	return upgradeScriptFor(t, confVariant{"lure on", boolPtr(true), false}.input(true))
}

func mustWrite(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 1 and 3 (static): with a conf the check is the first step, ahead of every
// docker command; the rest of the script is exactly today's.
func TestUpgradeWithConfChecksTheConfFirst(t *testing.T) {
	for _, v := range confVariants() {
		t.Run(v.name, func(t *testing.T) {
			got := upgradeScriptFor(t, v.input(true))
			today := todayScript(t, v)
			hdr := scriptHeader(t, today)
			if !strings.HasPrefix(got, hdr+confCheckStep) {
				t.Fatalf("the first step is not the conf check; script starts:\n%.400s", got)
			}
			if n := strings.Count(got, "check opencanary.conf can be written"); n != 1 {
				t.Errorf("%d check steps, want 1", n)
			}
			i := strings.Index(got, pullStep)
			if i < 0 {
				t.Fatal("no pull step")
			}
			block := got[len(hdr):i]
			if strings.Contains(block, "docker") {
				t.Errorf("the check block runs docker:\n%s", block)
			}
			if !strings.Contains(block, "chmod 644") || !strings.Contains(block, ">>") {
				t.Errorf("the check block neither appends nothing to nor chmods the file:\n%s", block)
			}
			// Spec 6: from the pull step on, byte for byte what it was.
			if rest, wantRest := got[i:], today[len(hdr):]; rest != wantRest {
				t.Errorf("the script after the new step changed\nwant:\n%s\ngot:\n%s", wantRest, rest)
			}
		})
	}
}

// 5: no conf, and scanners, print what they printed.
func TestUpgradeWithoutConfAndScannersHaveNoConfCheck(t *testing.T) {
	for _, v := range confVariants() {
		t.Run("honeypot "+v.name, func(t *testing.T) {
			got := upgradeScriptFor(t, v.input(false))
			if !strings.HasPrefix(got, scriptHeader(t, got)+pullStep) {
				t.Errorf("the no-conf script does not start with the pull step:\n%.300s", got)
			}
			if strings.Contains(got, "opencanary.conf") {
				t.Errorf("the no-conf script mentions opencanary.conf:\n%s", got)
			}
		})
	}
	scanner := upgradeScriptFor(t, UpgradeInput{Kind: agentkind.Scanner, UpgradeToken: testUpgradeToken, AgentImage: "nightjar:latest", OpenCanaryConf: testConf})
	if strings.Contains(scanner, "opencanary.conf") || !strings.HasPrefix(scanner, scriptHeader(t, scanner)+"step='pull the current image'\n") {
		t.Errorf("the scanner script changed:\n%s", scanner)
	}
}

// 2, 7: the directory cannot be written.
func TestUpgradeConfCheckStopsInAnUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	script := confScript(t)
	for name, shell := range confShells(t) {
		t.Run(name, func(t *testing.T) {
			dir := workDir(t)
			if err := os.Chmod(dir, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			assertRefused(t, runConf(t, shell, script, dir, "", nil), dir)
			if _, err := os.Stat(filepath.Join(dir, "opencanary.conf")); err == nil {
				t.Errorf("a conf appeared in the unwritable directory")
			}
		})
	}
}

// 2: a file that cannot be written (not the directory).
func TestUpgradeConfCheckStopsOnAFileThatCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	script := confScript(t)
	for name, shell := range confShells(t) {
		t.Run(name, func(t *testing.T) {
			dir := workDir(t)
			path := filepath.Join(dir, "opencanary.conf")
			mustWrite(t, path, oldConfBody, 0o444)
			assertRefused(t, runConf(t, shell, script, dir, "", nil), dir)
			if got := mustRead(t, path); got != oldConfBody {
				t.Errorf("the file changed: %q", got)
			}
		})
	}
}

// 2, 7: a directory where the file belongs (Docker makes one for a missing
// mount source). Runs as root too, and with a space in the directory name.
func TestUpgradeConfCheckStopsOnADirectoryInTheFilesPlace(t *testing.T) {
	script := confScript(t)
	for name, shell := range confShells(t) {
		for _, parts := range [][]string{{"plain"}, {"my canary dir"}} {
			t.Run(name+"/"+parts[0], func(t *testing.T) {
				dir := workDir(t, parts...)
				if err := os.Mkdir(filepath.Join(dir, "opencanary.conf"), 0o755); err != nil {
					t.Fatal(err)
				}
				assertRefused(t, runConf(t, shell, script, dir, "", nil), dir)
				if fi, err := os.Stat(filepath.Join(dir, "opencanary.conf")); err != nil || !fi.IsDir() {
					t.Errorf("the directory in the file's place was touched: %v", err)
				}
			})
		}
	}
}

// 2: a file we can write but not chmod (it belongs to somebody else). That
// cannot be set up here, so a chmod stub that fails stands in for it.
func TestUpgradeConfCheckStopsWhenChmodFails(t *testing.T) {
	script := confScript(t)
	stubs := map[string]string{"chmod": "#!/bin/sh\nprintf 'chmod:%s\\n' \"$*\" >> \"$LOG\"\nexit 1\n"}
	for name, shell := range confShells(t) {
		t.Run(name, func(t *testing.T) {
			dir := workDir(t, "a dir with spaces")
			path := filepath.Join(dir, "opencanary.conf")
			mustWrite(t, path, oldConfBody, 0o644)
			r := runConf(t, shell, script, dir, "", stubs)
			// The chmod stub logs beside docker: split its records off.
			var chmods, dockers []string
			for _, c := range r.calls {
				if strings.HasPrefix(c, "chmod:") {
					chmods = append(chmods, c)
				} else {
					dockers = append(dockers, c)
				}
			}
			if len(chmods) != 1 || chmods[0] != "chmod:644 opencanary.conf" {
				t.Errorf("want the check's one chmod 644 opencanary.conf, got %q", chmods)
			}
			r.calls = dockers
			assertRefused(t, r, dir)
			if got := mustRead(t, path); got != oldConfBody {
				t.Errorf("the file changed: %q", got)
			}
		})
	}
}

// 4: an existing writable file keeps its content through the check, also when
// a later check stops the script.
func TestUpgradeConfCheckKeepsAnExistingFilesContent(t *testing.T) {
	cases := []struct {
		name    string
		v       confVariant
		env     []string
		stopped string
	}{
		{"holder network missing", confVariant{"", boolPtr(true), true}, []string{"INSPECT_FAIL=1"}, "check the holder network"},
		{"untracked lure running", confVariant{"", nil, false}, []string{"LURE_RUNNING=1"}, "check for an untracked smb lure"},
	}
	for _, tc := range cases {
		script := upgradeScriptFor(t, tc.v.input(true))
		for name, shell := range confShells(t) {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				dir := workDir(t)
				path := filepath.Join(dir, "opencanary.conf")
				mustWrite(t, path, oldConfBody, 0o644)
				r := runConf(t, shell, script, dir, "", nil, tc.env...)
				if r.code == 0 || !strings.Contains(r.stderr, "birdcage upgrade stopped at: "+tc.stopped) {
					t.Fatalf("the script did not stop at %q (code %d):\n%s", tc.stopped, r.code, r.stderr)
				}
				if got := mustRead(t, path); got != oldConfBody {
					t.Errorf("the file changed: %q", got)
				}
				for _, c := range r.calls {
					if strings.HasPrefix(c, "args:rm ") {
						t.Errorf("a removal ran: %q", c)
					}
				}
			})
		}
	}
}

// 7, 6: where the file can be written the script runs through as before, under
// any umask, fresh directory or an existing file, in every shell: the same
// output and the same docker calls as the script before the change.
func TestUpgradeConfCheckPassesInAnOrdinaryDirectory(t *testing.T) {
	for _, v := range confVariants() {
		script := upgradeScriptFor(t, v.input(true))
		today := todayScript(t, v)
		for name, shell := range confShells(t) {
			for _, umask := range []string{"", "022", "077", "0277"} {
				for _, existing := range []bool{false, true} {
					label := v.name + "/" + name + "/umask " + umask
					if existing {
						label += "/existing file"
					}
					t.Run(label, func(t *testing.T) {
						run := func(s string) (confRun, string) {
							dir := workDir(t, "dir with space")
							if existing {
								mustWrite(t, filepath.Join(dir, "opencanary.conf"), oldConfBody, 0o644)
							}
							r := runConf(t, shell, s, dir, umask, nil)
							return r, dir
						}
						got, dir := run(script)
						if got.code != 0 || !strings.Contains(got.stdout, "birdcage upgrade: done") {
							t.Fatalf("the script did not finish (code %d)\nstdout:\n%s\nstderr:\n%s", got.code, got.stdout, got.stderr)
						}
						want, wantDir := run(today)
						gotCalls := strings.ReplaceAll(strings.Join(got.calls, "\n"), dir, "<dir>")
						wantCalls := strings.ReplaceAll(strings.Join(want.calls, "\n"), wantDir, "<dir>")
						if got.stdout != want.stdout || got.stderr != want.stderr || gotCalls != wantCalls {
							t.Errorf("not what the script did before\nwant: %q %q\n%s\ngot:  %q %q\n%s", want.stdout, want.stderr, wantCalls, got.stdout, got.stderr, gotCalls)
						}
						path := filepath.Join(dir, "opencanary.conf")
						if body := mustRead(t, path); body != string(testConf) {
							t.Errorf("the conf written is %q", body)
						}
						if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o644 {
							t.Errorf("conf mode %v (%v), want 644", fi.Mode().Perm(), err)
						}
						if len(got.calls) == 0 || !strings.HasPrefix(got.calls[0], "args:pull ") {
							t.Errorf("the first docker call is not a pull: %q", got.calls)
						}
					})
				}
			}
		}
	}
}

// 8: the documentation says it, next to the network pre-check paragraph.
func TestEnrolmentDocsDescribeTheConfCheck(t *testing.T) {
	body, err := readDoc("enrolment.md")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.ReplaceAll(strings.Join(strings.Fields(body), " "), "`", "")
	const anchor = "If the canary has a recorded network, the block first checks"
	i := strings.Index(flat, anchor)
	if i < 0 {
		t.Fatalf("docs/enrolment.md lost the sentence %q", anchor)
	}
	window := strings.ToLower(flat[max(0, i-700):min(len(flat), i+900)])
	for _, phrase := range []string{
		"can write opencanary.conf",
		"pasted",
		"nothing removed",
	} {
		if !strings.Contains(window, phrase) {
			t.Errorf("docs/enrolment.md near the pre-check lacks %q", phrase)
		}
	}
}

// The operator's shell may have noclobber on (`set -C`); the block's group
// inherits it. The whole block must still run to its end, with the conf
// written in full, with or without a conf already there, and the operator's
// own shell must still have noclobber on afterwards.
func TestUpgradeBlockRunsUnderNoclobber(t *testing.T) {
	shells := confShells(t)
	if p, err := exec.LookPath("bash"); err == nil {
		shells["bash"] = []string{p}
	}
	script := "set -C\n" + confScript(t) +
		"\ncase $- in *C*) echo noclobber-still-on ;; *) echo noclobber-off ;; esac\n"
	for name, shell := range shells {
		for _, existing := range []bool{false, true} {
			label := name + "/fresh"
			if existing {
				label = name + "/existing file"
			}
			t.Run(label, func(t *testing.T) {
				dir := workDir(t)
				path := filepath.Join(dir, "opencanary.conf")
				if existing {
					mustWrite(t, path, oldConfBody, 0o644)
				}
				r := runConf(t, shell, script, dir, "", nil)
				if !strings.Contains(r.stdout, "birdcage upgrade: done") || r.code != 0 {
					t.Errorf("the block did not run to its end (code %d)\nstdout:\n%s\nstderr:\n%s", r.code, r.stdout, r.stderr)
				}
				if !strings.Contains(r.stdout, "noclobber-still-on") {
					t.Errorf("the operator's shell lost noclobber:\n%s", r.stdout)
				}
				if got := mustRead(t, path); got != string(testConf) {
					t.Errorf("conf written is %q, want %q", got, testConf)
				}
			})
		}
	}
}
