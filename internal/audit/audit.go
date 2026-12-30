// Package audit checks the chain over the log and signs how far it is.
package audit

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aafeher/gopura/internal/secret"
)

// ErrBroken means that the log is no longer what was written. The text says where.
var ErrBroken = errors.New("the log was changed")

func broken(position int64, reason string) error {
	return fmt.Errorf("%w: %s at position %d", ErrBroken, reason, position)
}

// Entry is an entry of the log as it is in the database. Before and After are the JSON as PostgreSQL writes it.
type Entry struct {
	Sequence      int64
	At            time.Time
	ActorID       *string
	Action        string
	ObjectType    string
	ObjectID      string
	Before, After []byte
	CreatedAt     time.Time
}

// content is what the link covers. The database has the same form in audit_content, but whoever owns the database can change that
// function. So the text comes from the entry that the portal reads and shows.
func (e Entry) content() []byte {
	var text []byte
	field := func(value []byte) {
		if value == nil {
			text = append(text, "-\n"...)
			return
		}
		text = fmt.Appendf(text, "%d:%s\n", len(value), value)
	}
	number := func(value int64) { field(strconv.AppendInt(nil, value, 10)) }
	number(e.Sequence)
	number(e.At.UnixMicro())
	if e.ActorID == nil {
		field(nil)
	} else {
		field([]byte(*e.ActorID))
	}
	field([]byte(e.Action))
	field([]byte(e.ObjectType))
	field([]byte(e.ObjectID))
	field(e.Before)
	field(e.After)
	number(e.CreatedAt.UnixMicro())
	return text
}

// Link is an entry of the log with its place in the chain.
type Link struct {
	Position           int64
	Entry              Entry
	PreviousHash, Hash []byte
}

// End is a place in the chain: the last link, with everything before it. The zero value is the beginning.
type End struct {
	Position int64
	Hash     []byte
}

// Follow checks that the link comes next, and returns the new end.
func (e End) Follow(link Link) (End, error) {
	previous := e.Hash
	if e.Position == 0 {
		previous = make([]byte, sha256.Size)
	}
	hash := sha256.Sum256(append(bytes.Clone(previous), link.Entry.content()...))
	switch {
	case link.Position != e.Position+1:
		return End{}, broken(e.Position+1, "there is no entry")
	case !bytes.Equal(link.PreviousHash, previous):
		return End{}, broken(link.Position, "the entry does not follow the one before it")
	case !bytes.Equal(link.Hash, hash[:]):
		return End{}, broken(link.Position, "the entry is not what it was")
	}
	return End{Position: link.Position, Hash: link.Hash}, nil
}

// Checkpoint is an end that was signed.
type Checkpoint struct {
	End
	At        time.Time
	KeyID     string
	Signature []byte
}

// Matches checks that the checkpoint is about this end.
func (c Checkpoint) Matches(end End) error {
	if c.Position != end.Position || !bytes.Equal(c.Hash, end.Hash) {
		return broken(c.Position, "the entry is not the one that was signed")
	}
	return nil
}

// The parts of the text are fixed or cannot contain a line end, so it has only one meaning.
func (c Checkpoint) text() []byte {
	return fmt.Appendf(nil, "gopura log checkpoint 1\n%d\n%s\n%s\n", c.Position, hex.EncodeToString(c.Hash), c.At.UTC().Format(time.RFC3339))
}

// Signer signs with Ed25519.
type Signer struct {
	key ed25519.PrivateKey
	id  string
}

// NewSigner derives the key from the one of the installation, so that there is only one secret to keep.
func NewSigner(installationKey string) (*Signer, error) {
	seed, err := secret.Derive(installationKey, "gopura/audit/checkpoint/ed25519/1", ed25519.SeedSize)
	if err != nil {
		return nil, fmt.Errorf("derive the key that signs the log: %w", err)
	}
	s := &Signer{key: ed25519.NewKeyFromSeed(seed)}
	s.id = keyID(s.public())
	return s, nil
}

// keyID is short enough for a line, and says which key it was.
func keyID(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:8])
}

// ParsePublicKey reads what PublicKey has written.
func ParsePublicKey(text string) (ed25519.PublicKey, error) {
	key, err := hex.DecodeString(text)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("a public key has %d hexadecimal digits", 2*ed25519.PublicKeySize)
	}
	return key, nil
}

func (s *Signer) public() ed25519.PublicKey {
	return s.key.Public().(ed25519.PublicKey) //nolint:forcetypeassert // The library promises it.
}

// PublicKey is what somebody else needs to check a checkpoint, in hexadecimal digits.
func (s *Signer) PublicKey() string { return hex.EncodeToString(s.public()) }

// Sign makes a checkpoint.
func (s *Signer) Sign(end End, now time.Time) Checkpoint {
	c := Checkpoint{End: end, At: now.UTC().Truncate(time.Second), KeyID: s.id}
	c.Signature = ed25519.Sign(s.key, c.text())
	return c
}

// Check looks at the signature. It is right if it comes from this key, or from one of the earlier ones that the caller knows. Own
// is false if it comes from another key, and then nobody can say whether it is right.
func (s *Signer) Check(c Checkpoint, earlier ...ed25519.PublicKey) (own bool, err error) {
	for _, key := range append([]ed25519.PublicKey{s.public()}, earlier...) {
		if keyID(key) != c.KeyID {
			continue
		}
		if !ed25519.Verify(key, c.text(), c.Signature) {
			return true, broken(c.Position, "the signature is wrong")
		}
		return true, nil
	}
	return false, nil
}
