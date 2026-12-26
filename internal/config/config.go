// Package config reads the settings from environment variables and files.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	prefix     = "GOPURA_"
	fileSuffix = "_FILE"
)

// Config holds all settings of the portal.
type Config struct {
	// Listen is the address for the proxy.
	Listen string
	// InternalListen is the address for health checks. It must not be reachable from outside.
	InternalListen string
	LogLevel       slog.Level
}

// Load reads the settings from variables in the form "NAME=value", as os.Environ returns them.
// The error names every problem, not only the first one.
func Load(environ []string) (Config, error) {
	r := newReader(environ)
	c := Config{
		Listen:         r.address("GOPURA_LISTEN", "127.0.0.1:8080"),
		InternalListen: r.address("GOPURA_INTERNAL_LISTEN", "127.0.0.1:8081"),
		LogLevel:       r.logLevel("GOPURA_LOG_LEVEL", slog.LevelInfo),
	}
	if c.Listen == c.InternalListen && !strings.HasSuffix(c.Listen, ":0") {
		r.fail("GOPURA_LISTEN and GOPURA_INTERNAL_LISTEN must differ")
	}
	if err := r.err(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// reader looks settings up and collects the problems.
type reader struct {
	values   map[string]string
	known    []string
	problems []error
}

func newReader(environ []string) *reader {
	r := &reader{values: map[string]string{}}
	for _, variable := range environ {
		name, value, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, prefix) {
			r.values[name] = value
		}
	}
	return r
}

func (r *reader) fail(format string, args ...any) {
	r.problems = append(r.problems, fmt.Errorf(format, args...))
}

// err returns all problems, including variables that no setting asked for. They are usually typing errors.
func (r *reader) err() error {
	var unknown []error
	for name := range r.values {
		if !slices.Contains(r.known, name) {
			unknown = append(unknown, fmt.Errorf("%s: unknown setting", name))
		}
	}
	slices.SortFunc(unknown, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(append(r.problems, unknown...)...)
}

// text returns a setting from its variable, or from the file that NAME_FILE points to.
// The second result is false if there is none, or if it cannot be used.
func (r *reader) text(name string) (string, bool) {
	r.known = append(r.known, name, name+fileSuffix)
	value, direct := r.values[name]
	path, inFile := r.values[name+fileSuffix]
	switch {
	case direct && inFile:
		r.fail("%s and %s are both set, use one", name, name+fileSuffix)
		return "", false
	case inFile:
		return r.file(name+fileSuffix, path, "the file "+path)
	case direct && value == "":
		r.fail("%s: empty value", name)
		return "", false
	}
	return value, direct
}

// file reads a setting from a file. Errors contain the description, not the path.
func (r *reader) file(name, path, description string) (string, bool) {
	content, err := os.ReadFile(path) //nolint:gosec // The operator chooses the path.
	if err != nil {
		if pathError, ok := errors.AsType[*fs.PathError](err); ok {
			err = pathError.Err
		}
		r.fail("%s: cannot read %s: %w", name, description, err)
		return "", false
	}
	value := strings.TrimRight(string(content), "\r\n")
	if value == "" {
		r.fail("%s: %s is empty", name, description)
		return "", false
	}
	return value, true
}

// secret returns a required setting that is accepted from a file only.
func (r *reader) secret(name string) Secret {
	r.known = append(r.known, name, name+fileSuffix)
	if _, direct := r.values[name]; direct {
		r.fail("%s: secrets are read from files only, set %s", name, name+fileSuffix)
		return Secret{}
	}
	path, inFile := r.values[name+fileSuffix]
	if !inFile {
		r.fail("%s: not set", name+fileSuffix)
		return Secret{}
	}
	// The path stays out of errors: somebody may have put the secret itself there.
	value, _ := r.file(name+fileSuffix, path, "the file it points to")
	return newSecret(value)
}

func (r *reader) address(name, fallback string) string {
	value, ok := r.text(name)
	if !ok {
		return fallback
	}
	_, port, err := net.SplitHostPort(value)
	if err == nil {
		_, err = strconv.ParseUint(port, 10, 16)
	}
	if err != nil {
		r.fail("%s: %q is not an address like 127.0.0.1:8080 or :8080", name, value)
	}
	return value
}

func (r *reader) logLevel(name string, fallback slog.Level) slog.Level {
	value, ok := r.text(name)
	if !ok {
		return fallback
	}
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	level, ok := levels[value]
	if !ok {
		r.fail("%s: %q is none of debug, info, warn, error", name, value)
	}
	return level
}
