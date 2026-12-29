package store

import (
	"crypto/sha256"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/store/storetest"
)

const idle = 30 * time.Minute

var (
	begin = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	jane  = Person{KeycloakUserID: "engine-jane", Username: "jane", Email: "jane@example.org", DisplayName: "Jane Doe"}
)

func opened(t *testing.T, db storetest.Database) *Store {
	t.Helper()
	s, err := Open(t.Context(), db.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func hash(id string) TokenHash { return sha256.Sum256([]byte(id)) }

func start(t *testing.T, s *Store, id, engineSession string, person Person) {
	t.Helper()
	err := s.StartSession(t.Context(), person, NewSession{
		Hash: hash(id), KeycloakSessionID: engineSession, TokensEncrypted: []byte("sealed " + id),
		SignedInAt: begin.Add(-time.Minute), ExpiresAt: begin.Add(10 * time.Hour),
	}, begin)
	if err != nil {
		t.Fatal(err)
	}
}

func isOpen(t *testing.T, s *Store, id string, now time.Time) bool {
	t.Helper()
	_, err := s.OpenSession(t.Context(), hash(id), now, idle)
	if err != nil && !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	return err == nil
}

func TestASessionEnds(t *testing.T) {
	s := opened(t, migrated(t))
	start(t, s, "one", "engine-1", jane)
	if isOpen(t, s, "another", begin) {
		t.Error("an unknown ID opens a session")
	}
	if isOpen(t, s, "one", begin.Add(idle)) {
		t.Error("open after the idle time")
	}
	if !isOpen(t, s, "one", begin.Add(idle-time.Second)) {
		t.Error("closed before the idle time")
	}

	// Used all the time, it still ends.
	end := begin.Add(10 * time.Hour)
	if _, err := s.TouchSession(t.Context(), hash("one"), end.Add(-time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if !isOpen(t, s, "one", end.Add(-time.Second)) {
		t.Error("closed although it was just used")
	}
	if isOpen(t, s, "one", end) {
		t.Error("open after its whole lifetime")
	}
}

func TestAnOlderRequestDoesNotShortenASession(t *testing.T) {
	s := opened(t, migrated(t))
	start(t, s, "one", "engine-1", jane)
	for _, minutes := range []time.Duration{20, 10} {
		if _, err := s.TouchSession(t.Context(), hash("one"), begin.Add(minutes*time.Minute), 0); err != nil {
			t.Fatal(err)
		}
	}
	if !isOpen(t, s, "one", begin.Add(49*time.Minute)) {
		t.Error("the later use is forgotten")
	}
}

func TestAnEndedSessionIsOverAndKeepsNoTokens(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "one", "engine-1", jane)
	start(t, s, "two", "engine-2", jane)
	start(t, s, "three", "engine-2", jane)
	for range 2 {
		if err := s.EndSession(t.Context(), hash("one"), begin.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if isOpen(t, s, "one", begin.Add(time.Minute)) {
		t.Error("the ended session is open")
	}
	if !isOpen(t, s, "two", begin.Add(time.Minute)) || !isOpen(t, s, "three", begin.Add(time.Minute)) {
		t.Error("another session ended too")
	}
	if touched, err := s.TouchSession(t.Context(), hash("one"), begin.Add(2*time.Minute), 0); err != nil || touched {
		t.Errorf("TouchSession() of an ended session = %v, %v", touched, err)
	}
	if err := s.SaveTokens(t.Context(), hash("one"), []byte("late")); err != nil {
		t.Fatal(err)
	}
	if isOpen(t, s, "one", begin.Add(2*time.Minute)) {
		t.Error("a late request opened the ended session again")
	}
	if err := s.EndSessionsOfEngine(t.Context(), "engine-2", begin.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if isOpen(t, s, "two", begin.Add(time.Minute)) || isOpen(t, s, "three", begin.Add(time.Minute)) {
		t.Error("the sign-in engine ended its session, and ours is still open")
	}
	var left int
	if err := storetest.Connect(t, db.App).QueryRow(t.Context(),
		"select count(*) from session where tokens_encrypted is not null or ended_at is distinct from $1", begin.Add(time.Minute)).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d ended sessions keep tokens or have another end", left)
	}
}

func TestAPersonIsAddedOnceAndFollowsTheEngine(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "one", "engine-1", jane)
	first, err := s.OpenSession(t.Context(), hash("one"), begin, idle)
	if err != nil {
		t.Fatal(err)
	}
	if first.DisplayName != "Jane Doe" || string(first.TokensEncrypted) != "sealed one" ||
		!first.SignedInAt.Equal(begin.Add(-time.Minute)) || !first.LastSeenAt.Equal(begin) || !first.ExpiresAt.Equal(begin.Add(10*time.Hour)) {
		t.Errorf("session = %+v", first)
	}

	married := jane
	married.Username, married.Email, married.DisplayName, married.GivenName, married.FamilyName = "jane.roe", "", "Jane Roe", "Jane", "Roe"
	start(t, s, "two", "engine-2", married)
	// Somebody else can get a name that is free again.
	john := Person{KeycloakUserID: "engine-john", Username: "jane", Email: "jane@example.org", DisplayName: "John Doe"}
	start(t, s, "three", "engine-3", john)
	second, err := s.OpenSession(t.Context(), hash("two"), begin, idle)
	if err != nil {
		t.Fatal(err)
	}
	third, err := s.OpenSession(t.Context(), hash("three"), begin, idle)
	if err != nil {
		t.Fatal(err)
	}
	if second.PersonID != first.PersonID || second.DisplayName != "Jane Roe" {
		t.Errorf("after the change = %+v, want the same person with the new name", second)
	}
	// From now on the portal knows her names, and an administrator changes them there.
	again := married
	again.Username, again.Email, again.DisplayName, again.GivenName, again.FamilyName = "jane.poe", "poe@example.org", "Janet Poe", "Janet", "Poe"
	start(t, s, "five", "engine-5", again)
	if person, err := s.Person(t.Context(), first.PersonID); err != nil || person.Username != "jane.poe" || person.Email != nil ||
		person.DisplayName != "Jane Roe" || *person.GivenName != "Jane" || *person.FamilyName != "Roe" {
		t.Errorf("after a change in the engine: %+v, %v, want only the new user name", person, err)
	}
	nameless := Person{KeycloakUserID: "engine-x", Username: "nameless"}
	start(t, s, "four", "engine-4", nameless)
	if fourth, err := s.OpenSession(t.Context(), hash("four"), begin, idle); err != nil || fourth.DisplayName != "nameless" {
		t.Errorf("without a name = %+v, %v, want the user name", fourth, err)
	}
	if third.PersonID == first.PersonID {
		t.Error("two people became one, because they had the same name")
	}
}

func TestAFailedSignInLeavesNobodyBehind(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	err := s.StartSession(t.Context(), jane, NewSession{
		Hash: hash("one"), KeycloakSessionID: "engine-1", TokensEncrypted: []byte("x"), SignedInAt: begin, ExpiresAt: begin,
	}, begin)
	if err == nil {
		t.Fatal("a session that is over at once was accepted")
	}
	var people int
	if err := storetest.Connect(t, db.App).QueryRow(t.Context(), "select count(*) from person").Scan(&people); err != nil {
		t.Fatal(err)
	}
	if people != 0 {
		t.Error("the person was saved without a session")
	}
}

func TestTheRunningRoleCannotForgeSessions(t *testing.T) {
	db := migrated(t)
	start(t, opened(t, db), "one", "engine-1", jane)
	app := storetest.Connect(t, db.App)
	for _, statement := range []string{
		"update session set expires_at = now() + interval '1 year'",
		"update session set person_id = uuidv7()",
		"update session set token_hash = sha256('x')",
		"update session set signed_in_at = now()",
		"update person set keycloak_user_id = 'other'", "update person set status = 'invited'",
		"delete from person",
	} {
		_, err := app.Exec(t.Context(), statement)
		if denied, ok := errors.AsType[*pgconn.PgError](err); !ok || denied.Code != "42501" {
			t.Errorf("%s: %v, want permission denied", statement, err)
		}
	}
	// The table refuses these for every role.
	owner := storetest.Connect(t, db.Owner)
	for _, statement := range []string{
		"update session set ended_at = now()",
		"update session set tokens_encrypted = null",
		"update session set token_hash = '\\x00'",
		"update session set person_id = uuidv7()",
		"insert into person (keycloak_user_id, username, display_name) values ('engine-jane', 'other', 'Other')",
	} {
		_, err := owner.Exec(t.Context(), statement)
		// Class 23: a rule of the table is broken.
		if refused, ok := errors.AsType[*pgconn.PgError](err); !ok || refused.Code[:2] != "23" {
			t.Errorf("%s: %v, want a broken rule", statement, err)
		}
	}
}

func TestOneOfManyRequestsNotesTheUse(t *testing.T) {
	s := opened(t, migrated(t))
	start(t, s, "one", "engine-1", jane)
	if touched, err := s.TouchSession(t.Context(), hash("one"), begin.Add(59*time.Second), time.Minute); err != nil || touched {
		t.Errorf("within the pause: TouchSession() = %v, %v, want false", touched, err)
	}
	var wait sync.WaitGroup
	var count atomic.Int32
	for range 20 {
		wait.Go(func() {
			touched, err := s.TouchSession(t.Context(), hash("one"), begin.Add(time.Minute), time.Minute)
			if err != nil {
				t.Error(err)
			}
			if touched {
				count.Add(1)
			}
		})
	}
	wait.Wait()
	if count.Load() != 1 {
		t.Errorf("%d requests noted the use, want 1", count.Load())
	}
}

func TestOldSessionsAreCleaned(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	const keep = 24 * time.Hour
	start(t, s, "idle", "engine-1", jane)
	start(t, s, "used", "engine-2", jane)
	start(t, s, "ended", "engine-3", jane)
	if err := s.EndSession(t.Context(), hash("ended"), begin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TouchSession(t.Context(), hash("used"), begin.Add(20*time.Minute), 0); err != nil {
		t.Fatal(err)
	}
	clean := func(after time.Duration, wantEnded, wantDeleted int64) {
		t.Helper()
		ended, deleted, err := s.CleanSessions(t.Context(), begin.Add(after), idle, keep)
		if err != nil || ended != wantEnded || deleted != wantDeleted {
			t.Errorf("after %v: CleanSessions() = %d, %d, %v, want %d, %d", after, ended, deleted, err, wantEnded, wantDeleted)
		}
	}
	clean(idle-time.Second, 0, 0)
	clean(idle, 1, 0)
	if !isOpen(t, s, "used", begin.Add(idle)) {
		t.Error("a session in use has ended")
	}
	clean(keep-time.Second, 1, 0)
	clean(keep, 0, 1)
	clean(keep+idle, 0, 1)
	var people int
	if err := storetest.Connect(t, db.App).QueryRow(t.Context(), "select count(*) from person").Scan(&people); err != nil || people != 1 {
		t.Errorf("%d people are left, %v", people, err)
	}

	// Used all the time, but over.
	start(t, s, "long", "engine-4", jane)
	if _, err := s.TouchSession(t.Context(), hash("long"), begin.Add(10*time.Hour-time.Second), 0); err != nil {
		t.Fatal(err)
	}
	clean(10*time.Hour, 1, 0)
}
