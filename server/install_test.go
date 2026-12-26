//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installer runs install.sh with stand-ins for docker and the like. FAIL is a word in the
// command that goes wrong.
type installer struct {
	t       *testing.T
	dir, in string
}

func newInstaller(t *testing.T) installer {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	x := installer{t, filepath.Join(t.TempDir(), "netspline"), t.TempDir()}
	for name, sh := range map[string]string{
		"docker": `echo "docker $*" >> "$LOG"
[ -n "$FAIL" ] && case "$*" in *"$FAIL"*) exit 1;; esac
case "$*" in
  ps*) echo abc;;
  *"burrow version") echo v1.2.3-0123456789012345678901234567890123456789;;
  *"burrow backup"*) echo db > "$NETSPLINE_DIR/state/$(basename "$5")";;
esac`,
		"curl": `[ -n "$REAL" ] && real=../deploy/compose.yaml
while [ $# -gt 1 ]; do [ "$1" = -o ] && echo "image: \${NETSPLINE_TAG:-latest}" > "$2" && [ -n "$real" ] && cp $real "$2"; shift; done`,
		"cp": `[ -n "$FAIL" ] && case "cp $*" in *"$FAIL"*) echo half > "$2"; exit 1;; esac
exec /bin/cp "$@"`,
		"chown": "", "sleep": "", "id": `[ "$1" = -un ] && echo root || echo 0`,
	} {
		x.write(filepath.Join(x.in, name), "#!/bin/bash\n"+sh+"\n")
		_ = os.Chmod(filepath.Join(x.in, name), 0o755)
	}
	x.write(filepath.Join(x.dir, ".env"), "PORT=47823\nBURROW_TAG=v1.2.3\n") // from 0.1.4
	x.write(filepath.Join(x.dir, "state/burrow.db"), "today")
	_ = os.MkdirAll(filepath.Join(x.dir, "backups"), 0o755)
	return x
}

func (x installer) write(p, s string) {
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		x.t.Fatal(err)
	}
}

func (x installer) run(fail string, args ...string) (out, docker string, ok bool) {
	x.t.Helper()
	log := filepath.Join(x.in, "log")
	_ = os.Remove(log)
	c := exec.Command("bash", append([]string{"../install.sh"}, args...)...)
	c.Env = append(os.Environ(), "PATH="+x.in+":"+os.Getenv("PATH"), "NETSPLINE_DIR="+x.dir, "LOG="+log, "FAIL="+fail)
	b, err := c.CombinedOutput()
	d, _ := os.ReadFile(log)
	return string(b), string(d), err == nil
}

func TestInstallerStopsWhenAStepFails(t *testing.T) {
	x := newInstaller(t)
	if out, d, ok := x.run("", "update", "v1.3.0"); !ok || !strings.Contains(d, "compose up") || !strings.Contains(readFile(t, filepath.Join(x.dir, ".env")), "NETSPLINE_TAG=v1.3.0") {
		t.Fatalf("an update that works: %s", out)
	}
	if env := readFile(t, filepath.Join(x.dir, ".env")); strings.Contains(env, "BURROW_TAG") {
		t.Fatalf("two versions: %s", env)
	}
	if out, d, ok := x.run("burrow backup", "update", "v1.4.0"); ok || strings.Contains(d, "compose pull") {
		t.Fatalf("updated without the backup: %s", out)
	}
	if out, d, ok := x.run("compose pull", "update", "v9.9.9"); ok || strings.Contains(d, "compose up") || strings.Contains(readFile(t, filepath.Join(x.dir, ".env")), "v9.9.9") {
		t.Fatalf("there is no such version, and it says: %s", out)
	}
	if out, _, ok := x.run("compose pull", "install", t.TempDir()); ok || strings.Contains(out, "Netspline is running") {
		t.Fatalf("installed without an image: %s", out)
	}
}

func TestRestoreKeepsTheDatabaseThereIs(t *testing.T) {
	x := newInstaller(t)
	db := filepath.Join(x.dir, "state/burrow.db")
	old := filepath.Join(x.dir, "backups/old.db")
	x.write(old, "last week")
	x.write(db+"-wal", "the last minutes")

	// the copy of today's can't be made
	if out, _, ok := x.run("before-restore", "restore", old); ok || strings.Contains(out, "now uses the backup") || readFile(t, db) != "today" || readFile(t, db+"-wal") != "the last minutes" {
		t.Fatalf("today's is gone: %s", out)
	}
	// the backup can't be read
	out, d, ok := x.run("old.db", "restore", old)
	if ok || strings.Contains(out, "now uses the backup") || readFile(t, db) != "today" || readFile(t, db+"-wal") != "the last minutes" || !strings.Contains(d, "compose start") {
		t.Fatalf("after a restore that failed: %s", out)
	}
	if out, d, ok = x.run("", "restore", old); !ok || readFile(t, db) != "last week" || readFile(t, db+".before-restore-wal") != "the last minutes" || !strings.Contains(d, "compose start") {
		t.Fatalf("a restore: %s", out)
	}
	if _, err := os.Stat(db + "-wal"); err == nil {
		t.Fatal("the old one's log would be read into the new one")
	}
	if out, _, ok = x.run("", "restore", db+".before-restore"); !ok || readFile(t, db) != "today" || readFile(t, db+".before-restore-2") != "last week" {
		t.Fatalf("going back again: %s", out)
	}
}

// Someone who changed compose.yaml keeps theirs, and that one reads the version from the old name.
func TestUpdateWithAComposeFileOfOnesOwn(t *testing.T) {
	x := newInstaller(t)
	x.write(filepath.Join(x.dir, "compose.yaml"), "services:\n  burrow:\n    image: x:${BURROW_TAG:-latest}\n    mem_limit: 1g\n")
	if out, _, ok := x.run("", "update"); !ok || !strings.Contains(readFile(t, filepath.Join(x.dir, ".env")), "BURROW_TAG=v1.2.3") {
		t.Fatalf("the version it was set to is gone: %s", out)
	}
	if out, _, ok := x.run("", "update", "v1.3.0"); !ok || !strings.Contains(readFile(t, filepath.Join(x.dir, ".env")), "\nBURROW_TAG=v1.3.0") {
		t.Fatalf("the file doesn't get the version: %s", out)
	}
}

// A state folder that began with netspline.db gets the backup there.
func TestRestoreIntoTheDatabaseInUse(t *testing.T) {
	x := newInstaller(t)
	_ = os.Remove(filepath.Join(x.dir, "state/burrow.db"))
	db, old := filepath.Join(x.dir, "state/netspline.db"), filepath.Join(x.in, "old.db")
	x.write(db, "today")
	x.write(old, "last week")
	if out, _, ok := x.run("", "restore", old); !ok || readFile(t, db) != "last week" {
		t.Fatal(out)
	}
	if _, err := os.Stat(filepath.Join(x.dir, "state/burrow.db")); err == nil {
		t.Fatal("two databases")
	}
}

// An install from 0.1.4 that gets an address and then goes back: the older version reads only
// BURROW_ settings, and the service has to stay the one in a compose.override.yaml.
func TestOlderInstallCanGoBackWithItsAddress(t *testing.T) {
	x := newInstaller(t)
	t.Setenv("REAL", "1")
	_ = os.RemoveAll(filepath.Join(x.dir, "compose.yaml"))
	if out, _, ok := x.run("", "update"); !ok {
		t.Fatal(out)
	}
	if out, _, ok := x.run("", "address", "https://nas.test"); !ok || !strings.Contains(readFile(t, filepath.Join(x.dir, ".env")), "ADDRESS=https://nas.test") {
		t.Fatal(out)
	}
	c := readFile(t, filepath.Join(x.dir, "compose.yaml"))
	for _, want := range []string{"\n  burrow:\n", "container_name: burrow\n", "\n      BURROW_SERVE_CONNECT: ${ADDRESS:-}", "\n      BURROW_TRUSTED_PROXIES: ", "${NETSPLINE_TAG:-latest}"} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in\n%s", want, c)
		}
	}
}
