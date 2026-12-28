// Package secret derives keys from the key of the installation, and encrypts what the database must not know.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

// Derive makes a key for one purpose. The same purpose always gives the same key, another one tells nothing about it.
func Derive(installationKey, purpose string, length int) ([]byte, error) {
	seed, err := hex.DecodeString(installationKey)
	if err != nil || len(seed) != 32 {
		return nil, errors.New("the key of the installation is not 64 hexadecimal digits")
	}
	return hkdf.Key(sha256.New, seed, nil, purpose, length)
}

// The form of an encrypted value: this byte, the ID of the key, the nonce, the encrypted content with its tag.
const (
	format = 1
	idSize = 8
)

// ErrUnreadable means that a value was changed, belongs elsewhere, or was encrypted with another key.
var ErrUnreadable = errors.New("the encrypted value cannot be read")

// Place says where a value is stored. It can be read only there, so that nobody can swap two values in the database.
type Place struct {
	Table, Row, Column string
}

// Box encrypts with AES-256-GCM.
type Box struct {
	aead   cipher.AEAD
	header []byte
}

// NewBox derives the key for the database from the key of the installation.
func NewBox(installationKey string) (*Box, error) {
	key, err := Derive(installationKey, "gopura/secret/aes-256-gcm/1", 32)
	if err != nil {
		return nil, err
	}
	// Derived too, so that it says nothing about the key itself.
	id, err := Derive(installationKey, "gopura/secret/aes-256-gcm/1/id", idSize)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("prepare the encryption: %w", err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("prepare the encryption: %w", err)
	}
	return &Box{aead: aead, header: append([]byte{format}, id...)}, nil
}

// Seal encrypts a value for its place.
func (b *Box) Seal(value []byte, place Place) []byte {
	sealed := append([]byte{}, b.header...)
	return b.aead.Seal(sealed, nil, value, b.bound(place)) //nolint:gosec // It makes the nonce itself and wants none.
}

// Open decrypts a value from its place.
func (b *Box) Open(sealed []byte, place Place) ([]byte, error) {
	size := len(b.header)
	if len(sealed) < size || string(sealed[:size]) != string(b.header) {
		return nil, ErrUnreadable
	}
	value, err := b.aead.Open(nil, nil, sealed[size:], b.bound(place))
	if err != nil {
		return nil, ErrUnreadable
	}
	return value, nil
}

// bound is what the tag protects besides the value. The lengths keep "a"+"bc" and "ab"+"c" apart.
func (b *Box) bound(place Place) []byte {
	bound := append([]byte{}, b.header...)
	for _, part := range []string{place.Table, place.Row, place.Column} {
		bound = binary.BigEndian.AppendUint64(bound, uint64(len(part)))
		bound = append(bound, part...)
	}
	return bound
}
