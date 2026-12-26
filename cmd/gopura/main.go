// Command gopura is the portal.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
)

const usage = `Usage: gopura COMMAND

Commands:
  version   Print the version
  help      Print this text
`

// Exit code for a wrong command line, as is common on Unix.
const exitUsage = 2

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one command and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	command, rest := args[0], args[1:]
	if len(rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "gopura: %q takes no arguments\n", command)
		return exitUsage
	}
	switch command {
	case "version":
		_, _ = fmt.Fprintf(stdout, "gopura %s %s\n", version(), runtime.Version())
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)
	default:
		_, _ = fmt.Fprintf(stderr, "gopura: unknown command %q\n\n%s", command, usage)
		return exitUsage
	}
	return 0
}

// version returns what Go recorded at build time: the release tag, or a version made of time and commit.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(unknown)"
	}
	return info.Main.Version
}
