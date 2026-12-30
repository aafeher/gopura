package audit

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 4, 9, 0, 0, 5, time.FixedZone("", 3600))

// chain is what the database writes for these entries.
func chain(contents ...string) []Link {
	links, previous := make([]Link, len(contents)), make([]byte, 32)
	for i, content := range contents {
		entry := Entry{Sequence: int64(i + 1), Action: content}
		hash := sha256.Sum256(append(slices.Clone(previous), entry.content()...))
		links[i] = Link{Position: int64(i + 1), Entry: entry, PreviousHash: previous, Hash: hash[:]}
		previous = hash[:]
	}
	return links
}

func follow(links []Link) (end End, err error) {
	for _, link := range links {
		if end, err = end.Follow(link); err != nil {
			return end, err
		}
	}
	return end, nil
}

func TestEveryChangeBreaksTheChain(t *testing.T) {
	whole := chain("a", "b", "c")
	if end, err := follow(whole); err != nil || end.Position != 3 {
		t.Fatalf("follow() = %+v, %v", end, err)
	}
	changed, renewed, other := chain("a", "b", "c"), chain("a", "b", "c"), chain("a", "x", "c")
	changed[1].Entry.Action = "x"
	renewed[1] = other[1]
	shifted := chain("a", "c")
	shifted[1].Position = 3
	for name, links := range map[string][]Link{
		"an entry was changed":                        changed,
		"an entry was changed together with its link": renewed,
		"an entry is missing":                         {whole[0], whole[2]},
		"an entry is missing and nothing shows it":    shifted,
		"the first is missing":                        whole[1:],
		"two were swapped":                            {whole[1], whole[0], whole[2]},
	} {
		if _, err := follow(links); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: %v, want ErrBroken", name, err)
		}
	}
}

// Whatever moves from one column to the next must not give the same text.
func TestTheContentHasOneMeaning(t *testing.T) {
	texts := map[string]string{}
	for name, entry := range map[string]Entry{
		"nothing":        {},
		"null":           {After: []byte("null")},
		"before":         {Before: []byte("{}")},
		"after":          {After: []byte("{}")},
		"moved":          {Action: "a", ObjectType: "bc"},
		"moved the rest": {Action: "ab", ObjectType: "c"},
		"line ends":      {Action: "a\n1:b"},
		"nobody":         {ActorID: new("")},
		"later":          {At: time.Time{}.Add(time.Microsecond)},
		"added later":    {CreatedAt: time.Time{}.Add(time.Microsecond)},
	} {
		text := string(entry.content())
		if other, ok := texts[text]; ok {
			t.Errorf("%s and %s are both %q", name, other, text)
		}
		texts[text] = name
	}
}

func TestOnlyTheKeyOfTheInstallationSigns(t *testing.T) {
	sign := func(digits string) *Signer {
		s, err := NewSigner(strings.Repeat(digits, 32))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	own, other := sign("5e"), sign("5f")
	end, _ := follow(chain("a", "b"))
	c := own.Sign(end, now)
	if is, err := own.Check(c); !is || err != nil {
		t.Errorf("Check() = %t, %v", is, err)
	}
	if is, err := other.Check(c); is || err != nil {
		t.Errorf("with another key: %t, %v", is, err)
	}
	public, err := ParsePublicKey(own.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if is, err := other.Check(c, public); !is || err != nil {
		t.Errorf("with the earlier key: %t, %v", is, err)
	}
	forged := c
	forged.Signature = make([]byte, 64)
	if is, err := other.Check(forged, public); !is || !errors.Is(err, ErrBroken) {
		t.Errorf("a forged one of the earlier key: %t, %v", is, err)
	}
	for _, wrong := range []string{"", "x", own.PublicKey()[2:]} {
		if _, err := ParsePublicKey(wrong); err == nil {
			t.Errorf("%q is a public key", wrong)
		}
	}
	// The database gives the time back in another zone.
	moved := c
	moved.At = c.At.In(time.FixedZone("", -3600))
	if _, err := own.Check(moved); err != nil {
		t.Errorf("in another zone: %v", err)
	}
	for name, change := range map[string]func(*Checkpoint){
		"position":  func(c *Checkpoint) { c.Position = 1 },
		"hash":      func(c *Checkpoint) { c.Hash = make([]byte, 32) },
		"time":      func(c *Checkpoint) { c.At = c.At.Add(time.Second) },
		"signature": func(c *Checkpoint) { c.Signature = make([]byte, 64) },
		"signer":    func(c *Checkpoint) { c.Signature = other.Sign(end, now).Signature },
	} {
		wrong := c
		change(&wrong)
		if _, err := own.Check(wrong); !errors.Is(err, ErrBroken) {
			t.Errorf("another %s: %v, want ErrBroken", name, err)
		}
	}
	if err := c.Matches(end); err != nil {
		t.Error(err)
	}
	if err := c.Matches(End{Position: 2, Hash: make([]byte, 32)}); !errors.Is(err, ErrBroken) {
		t.Errorf("another end: %v, want ErrBroken", err)
	}
	if _, err := NewSigner("short"); err == nil {
		t.Error("a wrong key signs")
	}
}
