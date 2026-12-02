package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func owner(t *testing.T, p string) string {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	st := fi.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", st.Uid, st.Gid)
}

// A dangling symlink fails a following chown with ENOENT; chown -Rh changes the link itself.
func TestChownTreeDoesNotFollowSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := chownTree(dir, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
}

func TestChownTreeReportsFailureAndKeepsGoing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may chown anything")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := chownTree(dir, appID, appID); err == nil {
		t.Fatal("an unprivileged chown to another uid reported success")
	}
	if err := chownTree(filepath.Join(dir, "missing"), os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("a missing data dir reported success")
	}
}

func TestBecomeAppRefusesWhenTheDropFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can drop")
	}
	if err := becomeApp(t.TempDir(), false); err == nil {
		t.Fatal("an unprivileged process reported a successful drop to the app uid")
	}
}

func TestDropRootSkipsOutsideTheImage(t *testing.T) {
	if err := dropRoot([]string{"kyrecovery", "help"}); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != os.Geteuid() {
		t.Fatal("ids changed")
	}
}

// Runs only as root (e.g. in a container): a child process drops for real, so the test
// binary itself keeps root.
func TestBecomeAppAsRoot(t *testing.T) {
	if dir := os.Getenv("KYRECOVERY_TEST_BECOME_APP"); dir != "" {
		if err := becomeApp(dir, true); err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		w := os.WriteFile(filepath.Join(dir, "written"), nil, 0o600)
		r := os.WriteFile(filepath.Join(filepath.Dir(dir), "root-only"), nil, 0o600)
		g, _ := syscall.Getgroups()
		fmt.Printf("ids %d:%d groups %v write %v rootwrite %v\n", os.Geteuid(), os.Getegid(), g, w == nil, r == nil)
		os.Exit(0)
	}
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	base := t.TempDir()
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(base), 0o755); err != nil {
		t.Fatal(err)
	}
	data, outside := filepath.Join(base, "data"), filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(data, "sub"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(data, "sub", "f"), filepath.Join(outside, "target")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(f, 1234, 1234); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(data, "link")); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestBecomeAppAsRoot$")
	cmd.Env = append(os.Environ(), "KYRECOVERY_TEST_BECOME_APP="+data)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ids 10001:10001 groups [] write true rootwrite false") {
		t.Fatalf("child did not become the app user:\n%s", out)
	}
	for _, p := range []string{data, filepath.Join(data, "sub"), filepath.Join(data, "sub", "f"), filepath.Join(data, "link")} {
		if got := owner(t, p); got != "10001:10001" {
			t.Errorf("%s owned by %s, want 10001:10001", p, got)
		}
	}
	if got := owner(t, filepath.Join(outside, "target")); got != "1234:1234" {
		t.Errorf("chown followed the symlink: target owned by %s", got)
	}
}
