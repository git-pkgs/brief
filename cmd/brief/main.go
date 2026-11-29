package main

import (
	"os"
	"runtime/debug"

	"github.com/git-pkgs/brief/internal/cli"
)

func main() {
	// Disable GC for the duration of this short-lived CLI process.
	// Detection typically completes in under 100ms and allocates modestly,
	// so skipping collection avoids ~10% overhead. The enrich subcommand
	// may allocate more due to network I/O, but still finishes quickly.
	debug.SetGCPercent(-1)

	os.Exit(cli.Run(os.Args[1:]))
}
