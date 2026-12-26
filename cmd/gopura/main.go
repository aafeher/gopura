// Command gopura is the portal.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/aafeher/gopura/internal/config"
)

const usage = `Usage: gopura COMMAND

Commands:
  serve     Run the portal
  version   Print the version
  help      Print this text
`

const (
	exitFailure = 1
	// A wrong command line, as is common on Unix.
	exitUsage = 2
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal the default applies again: a second one ends the program at once.
	context.AfterFunc(ctx, stop)
	os.Exit(run(ctx, os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

// run executes one command and returns the exit code.
func run(ctx context.Context, args, environ []string, stdout, stderr io.Writer) int {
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
	case "serve":
		return runServe(ctx, environ, stdout, stderr)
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

func runServe(ctx context.Context, environ []string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(environ)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gopura: the settings are wrong:\n%v\n", err)
		return exitFailure
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	if err := serve(ctx, cfg, logger); err != nil {
		logger.Error("ended with an error", "error", err)
		return exitFailure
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
