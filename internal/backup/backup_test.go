package backup_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/aafeher/gopura/internal/backup"
)

func newKey(t *testing.T) (private, public string) {
	t.Helper()
	private, public, err := backup.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return private, public
}

func encrypt(t *testing.T, content string, public ...string) []byte {
	t.Helper()
	var archive bytes.Buffer
	if err := backup.Encrypt(&archive, strings.NewReader(content), public...); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func open(key string, archive []byte) (string, error) {
	var content bytes.Buffer
	err := backup.Decrypt(&content, bytes.NewReader(append([]byte(key+"\n"), archive...)))
	return content.String(), err
}

func TestOnlyTheRightKeyOpens(t *testing.T) {
	private, public := newKey(t)
	other, _ := newKey(t)
	archive := encrypt(t, "the content", public)

	if bytes.Contains(archive, []byte("the content")) {
		t.Error("the archive shows its content")
	}
	if _, err := open(other, archive); !errors.Is(err, backup.ErrWrongKey) {
		t.Errorf("another key: error = %v, want ErrWrongKey", err)
	}
	if _, err := open(public, archive); err == nil {
		t.Error("the public key opens the archive")
	}
	// A key that was copied from a file of Windows, or with a space.
	for _, key := range []string{private, private + "\r", " " + private + " "} {
		content, err := open(key, archive)
		if err != nil || content != "the content" {
			t.Errorf("content = %q, error = %v", content, err)
		}
	}
}

func TestEachOfSeveralKeysOpens(t *testing.T) {
	first, firstPublic := newKey(t)
	second, secondPublic := newKey(t)
	other, _ := newKey(t)
	archive := encrypt(t, "the content", firstPublic, secondPublic)
	if _, err := open(other, archive); !errors.Is(err, backup.ErrWrongKey) {
		t.Errorf("another key: error = %v, want ErrWrongKey", err)
	}
	for _, key := range []string{first, second} {
		if content, err := open(key, archive); err != nil || content != "the content" {
			t.Errorf("content = %q, error = %v", content, err)
		}
	}
	if err := backup.Encrypt(&bytes.Buffer{}, strings.NewReader("x")); err == nil {
		t.Error("encrypted for nobody")
	}
}

func TestADamagedArchiveIsNoticed(t *testing.T) {
	private, public := newKey(t)
	// More than one block of the format.
	archive := encrypt(t, strings.Repeat("0123456789", 20_000), public)
	changed := bytes.Clone(archive)
	changed[len(changed)/2] ^= 1
	tests := map[string][]byte{
		"changed":          changed,
		"cut off":          archive[:len(archive)-20],
		"cut at a block":   archive[:len(archive)-(200_000-3*65536)-16],
		"with an addition": append(bytes.Clone(archive), 'x'),
		"something else":   []byte("a text"),
		"empty":            nil,
	}
	for name, damaged := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := open(private, damaged); err == nil {
				t.Error("nobody noticed")
			}
		})
	}
}

func TestAWrongKeyIsNotRepeated(t *testing.T) {
	private, _ := newKey(t)
	err := backup.Encrypt(&bytes.Buffer{}, strings.NewReader("x"), private)
	if err == nil || strings.Contains(err.Error(), private[10:30]) {
		t.Errorf("error = %v, want one without the key", err)
	}
	_, err = open(private[:len(private)-1], []byte("x"))
	if err == nil || strings.Contains(err.Error(), private[25:40]) {
		t.Errorf("error = %v, want one without the key", err)
	}
	for _, input := range []string{"", "no end of a line", strings.Repeat("x", 5000) + "\n"} {
		if err := backup.Decrypt(&bytes.Buffer{}, strings.NewReader(input)); err == nil {
			t.Error("a missing key is accepted")
		}
	}
}
