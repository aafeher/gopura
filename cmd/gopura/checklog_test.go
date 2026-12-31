package main

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/store/storetest"
)

func TestTheWholeLogIsChecked(t *testing.T) {
	db, environ := installed(t)
	owner := storetest.Connect(t, db.Owner)
	check := func(args ...string) (code int, said string) {
		var stdout, stderr bytes.Buffer
		code = run(t.Context(), append([]string{"check-log"}, args...), environ, nil, &stdout, &stderr)
		return code, stdout.String() + stderr.String()
	}
	execute := func(statement string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(t.Context(), statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(when string, want int, says string, args ...string) {
		t.Helper()
		if code, said := check(args...); code != want || !strings.Contains(said, says) {
			t.Errorf("%s: %d, %s", when, code, said)
		}
	}
	execute("insert into audit_event (at, action, object_type, object_id) values (now(), 'x', 'x', uuidv7())")
	expect("a new installation", 0, "Nothing in it is signed.")
	var hash []byte
	if err := owner.QueryRow(t.Context(), "select hash from audit_link").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	kept := hex.EncodeToString(hash)
	expect("a line that was kept", 0, "The log is intact. Number of entries: 1", "--kept", "1:"+kept)
	expect("another line that was kept", 1, "not the one that was kept at position 1", "--kept", "1:"+strings.Repeat("0", 64))
	expect("a line about more than there is", 1, "it ends at position 1", "--kept", "2:"+kept)

	// The key was replaced.
	earlier, err := audit.NewSigner(strings.Repeat("5e", 32))
	if err != nil {
		t.Fatal(err)
	}
	c := earlier.Sign(audit.End{Position: 1, Hash: hash}, time.Now())
	execute("insert into audit_checkpoint (position, hash, at, key_id, signature) values ($1, $2, $3, $4, $5)", c.Position, c.Hash, c.At, c.KeyID, c.Signature)
	expect("a signature of an unknown key", 1, "1 signatures come from another key")
	expect("a signature of the earlier key", 0, "Signed up to position 1", "--earlier-key", earlier.PublicKey())
	expect("a signature of any key", 0, "The log is intact", "--any-key")

	execute("update audit_event set action = 'y'")
	expect("after a change", 1, "the entry is not what it was at position 1")

	for _, args := range [][]string{{"x"}, {"--x"}, {"--kept", "1"}, {"--kept", "0:" + kept}, {"--earlier-key", "x"}} {
		expect(strings.Join(args, " "), 2, "gopura: ", args...)
	}
	var stderr bytes.Buffer
	if code := run(t.Context(), []string{"check-log"}, nil, nil, &stderr, &stderr); code != 1 || !strings.Contains(stderr.String(), "GOPURA_KEY") {
		t.Errorf("without settings: %d, %s", code, stderr.String())
	}
}
