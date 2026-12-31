// The licenses program writes the licenses of everything that the portal contains into the built interface, so that the
// program carries them. "mise run build:web" runs it after the bundler. It stops if a text is missing.
//
// The arguments are the folder web/ and the package to build.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// part is something of somebody else that the portal contains.
type part struct {
	name, version, source, text string
}

// ours has its license at the beginning.
const ours = "github.com/aafeher/gopura"

const intro = `Gopura is open source software under the Apache License 2.0:
https://github.com/aafeher/gopura

It contains the software and the fonts below. Thanks to everybody who made them.
`

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: licenses <web folder> <package>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func run(web, program string) error {
	list := filepath.Join(web, "dist/app/licenses.json")
	bundled, err := bundledParts(list)
	if err != nil {
		return err
	}
	direct, err := directParts(web)
	if err != nil {
		return err
	}
	modules, err := goParts(program)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := write(&out, slices.Concat(bundled, direct, modules)); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(web, "dist/app/licenses.txt"), out.Bytes(), 0o644); err != nil { //nolint:gosec // Everybody may read it.
		return err
	}
	return os.Remove(list) //nolint:gosec // The path is ours.
}

// write writes every part once, in the order of the names. A part without a text is an error.
func write(w io.Writer, parts []part) error {
	slices.SortFunc(parts, func(a, b part) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.version, b.version))
	})
	parts = slices.CompactFunc(parts, func(a, b part) bool { return a.name == b.name && a.version == b.version })
	var missing []string
	fmt.Fprint(w, intro) //nolint:errcheck // Into memory.
	for _, p := range parts {
		if strings.TrimSpace(p.text) == "" {
			missing = append(missing, p.name)
			continue
		}
		//nolint:errcheck // The same.
		fmt.Fprintf(w, "\n%s\n%s %s\n%s\n\n%s\n", strings.Repeat("=", 80), p.name, p.version, p.source, strings.TrimSpace(p.text))
	}
	if missing != nil {
		return fmt.Errorf("no license text for %s", strings.Join(missing, ", "))
	}
	return nil
}

func npm(name, version, text string) part {
	return part{name, version, "https://www.npmjs.com/package/" + name + "/v/" + version, text}
}

// bundledParts reads what the bundler has written about the code in the interface.
func bundledParts(list string) ([]part, error) {
	content, err := os.ReadFile(list) //nolint:gosec // The path is ours.
	if err != nil {
		return nil, fmt.Errorf("read the list of the bundler: %w", err)
	}
	var packages []struct{ Name, Version, Text string }
	if err := json.Unmarshal(content, &packages); err != nil {
		return nil, fmt.Errorf("read the list of the bundler: %w", err)
	}
	if len(packages) == 0 {
		return nil, errors.New("the list of the bundler is empty")
	}
	var parts []part
	for _, p := range packages {
		parts = append(parts, npm(p.Name, p.Version, p.Text))
	}
	return parts, nil
}

// directParts returns the packages that the interface names itself. The bundler knows only code, not styles, fonts and
// icons.
func directParts(web string) ([]part, error) {
	var own struct{ Dependencies map[string]string }
	if err := readJSON(filepath.Join(web, "package.json"), &own); err != nil {
		return nil, err
	}
	var parts []part
	for name, version := range own.Dependencies {
		text, err := licenseIn(filepath.Join(web, "node_modules", name))
		if err != nil {
			return nil, err
		}
		if name == "@iconify-json/lucide" {
			// This package names its license, but does not contain it.
			content, err := os.ReadFile(filepath.Join(web, "../keycloak/theme/gopura/login/resources/css/icons-LICENSE.txt")) //nolint:gosec // The path is ours.
			if err != nil {
				return nil, err
			}
			text = string(content)
		}
		parts = append(parts, npm(name, version, text))
	}
	return parts, nil
}

func readJSON(path string, into any) error {
	content, err := os.ReadFile(path) //nolint:gosec // The path is ours.
	if err != nil {
		return err
	}
	return json.Unmarshal(content, into)
}

// goParts returns the modules whose code gets into the program, and Go itself.
func goParts(program string) ([]part, error) {
	list := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}", program) //nolint:gosec,noctx // The argument is ours, and it ends by itself.
	list.Stderr = os.Stderr
	out, err := list.Output()
	if err != nil {
		return nil, fmt.Errorf("list the modules: %w", err)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output() //nolint:noctx // The same.
	if err != nil {
		return nil, fmt.Errorf("find Go: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	slices.Sort(lines)
	version := strings.TrimPrefix(runtime.Version(), "go")
	parts := []part{{name: "Go", version: version, source: "https://go.dev/dl/"}}
	if parts[0].text, err = licenseIn(strings.TrimSpace(string(root))); err != nil {
		return nil, err
	}
	for _, line := range slices.Compact(lines) {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[0] == ours {
			continue
		}
		text, err := licenseIn(fields[2])
		if err != nil {
			return nil, err
		}
		parts = append(parts, part{fields[0], fields[1], "https://pkg.go.dev/" + fields[0] + "@" + fields[1], text})
	}
	return parts, nil
}

// The names of the files that a copy has to contain. "LICENSES" is a folder with further ones.
var licenseName = regexp.MustCompile(`(?i)^(licen[cs]es?|notice|copying|patents)(\.(md|txt))?$`)

// licenseIn returns the texts in a folder, one after the other.
func licenseIn(folder string) (string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", err
	}
	var texts []string
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		switch {
		case !licenseName.MatchString(entry.Name()):
		case entry.IsDir():
			files, err := os.ReadDir(path)
			if err != nil {
				return "", err
			}
			for _, file := range files {
				content, err := os.ReadFile(filepath.Join(path, file.Name())) //nolint:gosec // A package that we build in.
				if err != nil {
					return "", err
				}
				texts = append(texts, strings.TrimSpace(string(content)))
			}
		default:
			content, err := os.ReadFile(path) //nolint:gosec // The same.
			if err != nil {
				return "", err
			}
			texts = append(texts, strings.TrimSpace(string(content)))
		}
	}
	return strings.Join(texts, "\n\n"), nil
}
