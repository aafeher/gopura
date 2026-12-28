package secret

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

var (
	key   = strings.Repeat("ab", 32)
	place = Place{Table: "session", Row: "ab", Column: "tokens"}
)

func box(t *testing.T, key string) *Box {
	t.Helper()
	b, err := NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAWrongInstallationKeyIsRefused(t *testing.T) {
	for _, key := range []string{"", "secret", key[1:], key[2:], strings.Repeat("g", 64)} {
		if _, err := NewBox(key); err == nil {
			t.Errorf("NewBox(%q) = nil, want an error", key)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("error = %v, want it without the key", err)
		}
	}
}

func TestAValueIsReadOnlyInItsPlaceAndWithItsKey(t *testing.T) {
	b := box(t, key)
	sealed := b.Seal([]byte("hunter2"), place)
	for name, other := range map[string]Place{
		"table":    {Table: "setting", Row: "ab", Column: "tokens"},
		"row":      {Table: "session", Row: "ac", Column: "tokens"},
		"column":   {Table: "session", Row: "ab", Column: "other"},
		"boundary": {Table: "sessiona", Row: "b", Column: "tokens"},
	} {
		if value, err := b.Open(sealed, other); !errors.Is(err, ErrUnreadable) || value != nil {
			t.Errorf("another %s: %q, %v, want ErrUnreadable", name, value, err)
		}
	}
	if _, err := box(t, strings.Repeat("cd", 32)).Open(sealed, place); !errors.Is(err, ErrUnreadable) {
		t.Errorf("another key: %v, want ErrUnreadable", err)
	}
	if value, err := b.Open(sealed, place); err != nil || string(value) != "hunter2" {
		t.Errorf("Open() = %q, %v", value, err)
	}
}

func TestEveryChangeIsNoticed(t *testing.T) {
	b := box(t, key)
	sealed := b.Seal([]byte("hunter2"), place)
	for i := range sealed {
		changed := bytes.Clone(sealed)
		changed[i] ^= 1
		if _, err := b.Open(changed, place); !errors.Is(err, ErrUnreadable) {
			t.Errorf("byte %d changed: %v, want ErrUnreadable", i, err)
		}
		if _, err := b.Open(sealed[:i], place); !errors.Is(err, ErrUnreadable) {
			t.Errorf("only %d bytes: %v, want ErrUnreadable", i, err)
		}
	}
}

func TestTheSameValueLooksDifferentEveryTime(t *testing.T) {
	b := box(t, key)
	first, second := b.Seal([]byte("hunter2"), place), b.Seal([]byte("hunter2"), place)
	if bytes.Equal(first, second) {
		t.Error("two encrypted values are the same")
	}
	if bytes.Contains(first, []byte("hunter2")) {
		t.Error("the value is readable")
	}
}

// Another derivation would make every stored value unreadable.
func TestAValueOfAnEarlierReleaseStaysReadable(t *testing.T) {
	sealed, err := hex.DecodeString(earlier)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := box(t, key).Open(sealed, place); err != nil || string(value) != "hunter2" {
		t.Errorf("Open() = %q, %v", value, err)
	}
}

func TestPurposesGiveDifferentKeys(t *testing.T) {
	first, err := Derive(key, "one", 32)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Derive(key, "two", 32)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first, second) {
		t.Error("two purposes have the same key")
	}
}

// earlier is "hunter2", encrypted when this package was written.
const earlier = "01b20d82e4d26f252a9877f1e7a4957c3fddfddb054c82333a11439ffe7bc8fe8b176598dead2e6dd6316e7f"
