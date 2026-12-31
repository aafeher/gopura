// Package backup encrypts and decrypts the archives that backup.sh and restore.sh make and read. The files have the
// format of age, so its own program opens them too.
package backup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
)

// ErrWrongKey means that the archive was encrypted for another key.
var ErrWrongKey = errors.New("this key does not open the archive")

// NewKey makes a key pair that also withstands quantum computers. The private key is short enough to be written down.
func NewKey() (private, public string, err error) {
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", "", fmt.Errorf("make a key: %w", err)
	}
	return identity.String(), identity.Recipient().String(), nil
}

// Encrypt writes what it reads so that only the private keys of these public ones open it, each on its own.
func Encrypt(w io.Writer, r io.Reader, public ...string) error {
	recipients := make([]age.Recipient, len(public))
	for i, key := range public {
		recipient, err := age.ParseHybridRecipient(strings.TrimSpace(key))
		if err != nil {
			// The error of the library can contain the key. Somebody may have mixed up the two.
			return errors.New("this is not a public key for backups")
		}
		recipients[i] = recipient
	}
	encrypted, err := age.Encrypt(w, recipients...)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	if _, err := io.Copy(encrypted, r); err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	// Without the end the archive counts as cut off.
	if err := encrypted.Close(); err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	return nil
}

// maxKey is more than a line with a private key can have.
const maxKey = 1024

// Decrypt reads the private key, the end of the line and the archive, and writes the content. If it fails, what it has
// written so far is worth nothing.
func Decrypt(w io.Writer, r io.Reader) error {
	in := bufio.NewReaderSize(r, maxKey)
	line, err := in.ReadSlice('\n')
	if err != nil {
		return errors.New("the first line must be the private key")
	}
	identity, err := age.ParseHybridIdentity(strings.TrimSpace(string(line)))
	if err != nil {
		return errors.New("this is not a private key for backups, which begins with AGE-SECRET-KEY-PQ-1")
	}
	content, err := age.Decrypt(in, identity)
	var noMatch *age.NoIdentityMatchError
	if errors.As(err, &noMatch) {
		return ErrWrongKey
	}
	if err != nil {
		return fmt.Errorf("this is not an archive, or it is damaged: %w", err)
	}
	if _, err := io.Copy(w, content); err != nil {
		return fmt.Errorf("the archive is damaged or cut off: %w", err)
	}
	return nil
}
