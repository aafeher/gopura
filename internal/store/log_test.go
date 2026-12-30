package store

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/store/generated"
	"github.com/aafeher/gopura/internal/store/storetest"
)

func signs(audit.Checkpoint) error { return nil }

func TestTheLogIsAChain(t *testing.T) {
	db, s, someone, _, _ := held(t)
	end, err := s.CheckLog(t.Context(), signs, nil)
	if want := list(t, db, "select count(*)::text from audit_event"); err != nil || strconv.FormatInt(end.Position, 10) != want || end.Position < 5 {
		t.Fatalf("CheckLog() = %+v, %v, want %s entries", end, err, want)
	}
	// What was not saved leaves a gap in the sequence, but none in the chain.
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := addEvent(t.Context(), s.queries.WithTx(tx), event{at: begin, action: "x", objectType: "x", objectID: someone}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Two at the same moment do not wait for each other before they end.
	var both [2]pgx.Tx
	for i := range both {
		if both[i], err = s.pool.Begin(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := addEvent(t.Context(), s.queries.WithTx(both[i]), event{at: begin, action: "x", objectType: "x", objectID: someone}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range []pgx.Tx{both[1], both[0]} {
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	next, err := s.CheckLog(t.Context(), signs, nil)
	if err != nil || next.Position != end.Position+2 {
		t.Errorf("CheckLog() = %+v, %v", next, err)
	}
}

// The database and the portal write the same text for everything that an entry can hold.
func TestBothWriteTheSameContent(t *testing.T) {
	db, s, someone, _, _ := held(t)
	for _, values := range []string{
		`'2027-03-04 05:06:07.891234+02', null, 'x', 'x', $1, null, null`,
		`'1969-12-31 23:59:59.999999Z', $1, 'árvíztűrő', E'line\nend', $1, 'null', '{"b": 1.50, "a": [true, null, "ő\\n\\u00e9"], "big": 12345678901234567890}'`,
		`now(), $1, '1:x', '-', $1, '{}', '[]'`,
	} {
		if _, err := s.pool.Exec(t.Context(), "insert into audit_event (at, actor_id, action, object_type, object_id, before, after) values ("+values+")", someone); err != nil {
			t.Fatal(err)
		}
	}
	change(t, db, "set timezone = 'Asia/Tokyo'")
	if _, err := s.CheckLog(t.Context(), signs, nil); err != nil {
		t.Error(err)
	}
}

func TestAChangedLogIsNoticed(t *testing.T) {
	const newChain = `update audit_link l set previous_hash = p.hash, hash = sha256(p.hash || convert_to(audit_content(e), 'UTF8'))
		from audit_link p, audit_event e where p.position = l.position - 1 and e.sequence = l.sequence and l.position = `
	for name, statements := range map[string][]string{
		"an entry was changed":      {"update audit_event set action = 'x' where sequence = (select sequence from audit_link where position = 2)"},
		"another person did it":     {"update audit_event set actor_id = null where sequence = (select max(sequence) from audit_event where actor_id is not null)"},
		"the time was changed":      {"update audit_event set at = at + interval '1 second' where sequence = (select sequence from audit_link where position = 3)"},
		"an entry is missing":       {"delete from audit_link where position = 2", "delete from audit_event e where not exists (select from audit_link l where l.sequence = e.sequence)"},
		"the last ones are missing": {"alter table audit_checkpoint drop constraint audit_checkpoint_position_fkey", "delete from audit_link where position > 3", "delete from audit_event e where not exists (select from audit_link l where l.sequence = e.sequence)"},
		"one was added":             {"alter table audit_event disable trigger audit_event_link", "insert into audit_event (at, action, object_type, object_id) values (now(), 'x', 'x', uuidv7())"},
		"the database lies about what the link covers": {
			"alter function audit_content(audit_event) rename to audit_content_before",
			`create function audit_content(e audit_event) returns text language sql stable as $$
				select audit_content_before(row(e.sequence, e.at, e.actor_id, 'request.added', e.object_type, e.object_id, e.before, e.after, e.created_at)::audit_event) $$`,
			"update audit_event set action = 'x' where sequence = (select max(sequence) from audit_event where action = 'request.added')",
		},
		"there is a new chain": {"update audit_event set action = 'x' where sequence = (select sequence from audit_link where position = 2)", newChain + "2", newChain + "3", newChain + "4", newChain + "5"},
	} {
		t.Run(name, func(t *testing.T) {
			db, s, _, _, _ := held(t)
			end, err := s.CheckLog(t.Context(), signs, nil)
			if err != nil {
				t.Fatal(err)
			}
			signer, err := audit.NewSigner(strings.Repeat("5e", 32))
			if err != nil {
				t.Fatal(err)
			}
			for range 2 { // It can be repeated.
				if err := s.AddCheckpoint(t.Context(), signer.Sign(end, begin)); err != nil {
					t.Fatal(err)
				}
			}
			var last audit.Checkpoint
			ends := 0
			if _, err := s.CheckLog(t.Context(), func(c audit.Checkpoint) error { last = c; return nil }, func(audit.End) error { ends++; return nil }); err != nil {
				t.Fatal(err)
			}
			if own, err := signer.Check(last); !own || err != nil || last.Matches(end) != nil || int64(ends) != end.Position {
				t.Errorf("last checkpoint = %+v, %t, %v, and %d ends", last, own, err, ends)
			}
			for _, statement := range statements {
				change(t, db, statement)
			}
			if _, err := s.CheckLog(t.Context(), signs, nil); !errors.Is(err, audit.ErrBroken) {
				t.Errorf("CheckLog() = %v, want ErrBroken", err)
			}
		})
	}
	_, s, _, _, _ := held(t)
	end, _ := s.CheckLog(t.Context(), signs, nil)
	if err := s.queries.AddCheckpoint(t.Context(), generated.AddCheckpointParams{Position: end.Position, Hash: end.Hash, At: begin, KeyID: "x", Signature: make([]byte, 64)}); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("the signature is wrong")
	if _, err := s.CheckLog(t.Context(), func(audit.Checkpoint) error { return refused }, nil); !errors.Is(err, refused) {
		t.Errorf("a wrong signature: %v", err)
	}
}

func TestThePortalCannotWriteTheChain(t *testing.T) {
	db, _, _, _, _ := held(t)
	app := storetest.Connect(t, db.App)
	for _, statement := range []string{
		"update audit_link set position = position", "delete from audit_link",
		"insert into audit_link (position, sequence, previous_hash, hash) values (99, 1, sha256(''), sha256(''))",
		"update audit_checkpoint set key_id = 'x'", "delete from audit_checkpoint",
		"select add_audit_link(e) from audit_event e limit 1", "alter table audit_event disable trigger audit_event_link",
	} {
		if _, err := app.Exec(t.Context(), statement); err == nil {
			t.Errorf("the portal may do: %s", statement)
		}
	}
}
