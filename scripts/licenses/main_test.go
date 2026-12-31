package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPartWithoutALicenseStopsTheBuild(t *testing.T) {
	err := write(&bytes.Buffer{}, []part{{name: "good", text: "MIT"}, {name: "bad", text: " \n"}, {name: "worse"}})
	if err == nil || !strings.Contains(err.Error(), "bad, worse") {
		t.Errorf("error = %v, want one that names both", err)
	}
}

func TestEveryPartIsThereOnce(t *testing.T) {
	var out bytes.Buffer
	one := part{name: "one", version: "1", source: "https://one.example", text: "text of one\n"}
	if err := write(&out, []part{{name: "two", version: "2", text: "text of two"}, one, one, {name: "one", version: "2", text: "newer"}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "text of one"); got != 1 {
		t.Errorf("one is there %d times:\n%s", got, &out)
	}
	a, b, c := strings.Index(out.String(), "text of one"), strings.Index(out.String(), "newer"), strings.Index(out.String(), "text of two")
	if a < 0 || a > b || b > c || !strings.Contains(out.String(), "https://one.example") {
		t.Errorf("wrong order or something is missing:\n%s", &out)
	}
}

func TestAllTextsOfAFolder(t *testing.T) {
	folder := t.TempDir()
	for name, text := range map[string]string{
		"LICENSE": "license", "NOTICE.txt": "notice", "notice.go": "code", "LICENSES/BSD.txt": "further", "README.md": "readme",
	} {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := licenseIn(folder)
	if err != nil || got != "license\n\nfurther\n\nnotice" {
		t.Errorf("licenseIn = %q, %v", got, err)
	}
}
