package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Busnes-app/kyrecovery-server/cmd/kyrecovery/app"
)

// The release build compiles this file alone (Dockerfile, docs/VERIFYING-RELEASES.md), so
// the privilege drop lives here, not in a sibling file.

func main() {
	if err := dropRoot(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "kyrecovery:", err)
		os.Exit(1)
	}
	app.Run(os.Args)
}

// The image's layout: the binary, its data volume and the uid:gid that owns the data.
const (
	imageBinary  = "/app/kyrecovery"
	imageDataDir = "/app/data"
	appID        = 10001
)

// dropRoot is the image's entrypoint (it has no shell). Started as root, it gives /app/data
// (a bind mount may belong to the host user) to 10001:10001, then becomes 10001 for good, so
// no subcommand ever runs as root. Unprivileged starts (--user, runAsNonRoot) and runs
// outside the image skip it. The health check, run every interval, skips the chown walk.
func dropRoot(args []string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	if exe, _ := os.Executable(); exe != imageBinary {
		return nil
	}
	return becomeApp(imageDataDir, len(args) < 2 || args[1] != "healthcheck")
}

func becomeApp(dataDir string, chown bool) error {
	if chown {
		if err := chownTree(dataDir, appID, appID); err != nil {
			fmt.Fprintln(os.Stderr, "data dir not chownable; continuing:", err)
		}
	}
	// Go applies each of these to every thread. Groups and gid first: after Setuid there is
	// no privilege left to change them.
	if err := syscall.Setgroups([]int{}); err != nil {
		return fmt.Errorf("dropping groups: %w", err)
	}
	if err := syscall.Setgid(appID); err != nil {
		return fmt.Errorf("setgid %d: %w", appID, err)
	}
	if err := syscall.Setuid(appID); err != nil {
		return fmt.Errorf("setuid %d: %w", appID, err)
	}
	if os.Getuid() != appID || os.Geteuid() != appID || os.Getgid() != appID || os.Getegid() != appID {
		return fmt.Errorf("refusing to run: still uid %d gid %d after dropping root", os.Geteuid(), os.Getegid())
	}
	return nil
}

// chownTree is `chown -Rh uid:gid root`: it changes symlinks themselves, never follows
// them, and keeps going past errors, returning the first.
func chownTree(root string, uid, gid int) error {
	var first error
	filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			err = os.Lchown(p, uid, gid)
		}
		if err != nil && first == nil {
			first = err
		}
		return nil
	})
	return first
}
