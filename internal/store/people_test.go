package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/storetest"
)

var mia = Invited{KeycloakUserID: "engine-mia", Username: "mia", Email: "mia@example.org", GivenName: "Mia", FamilyName: "Szabó-Őri"}

func idOf(t *testing.T, s *Store, search string) string {
	t.Helper()
	people, _, err := s.People(t.Context(), search, nil, 10)
	if err != nil || len(people) != 1 {
		t.Fatalf("People(%q) = %v, %v, want one", search, people, err)
	}
	return people[0].ID
}

func TestTheSearchFindsPeople(t *testing.T) {
	s := opened(t, migrated(t))
	start(t, s, "jane", "engine-1", jane)
	if _, err := s.AddInvited(t.Context(), mia, idOf(t, s, "jane"), begin); err != nil {
		t.Fatal(err)
	}
	for search, want := range map[string]string{
		"": "jane mia", "szabo": "mia", "ŐRI mia": "mia", "ori": "mia", "example.org": "jane mia", "jane mia": "", "  doe ": "jane",
		// Signs without a meaning of their own.
		"%": "", "_": "", `\`: "", "*": "",
	} {
		people, more, err := s.People(t.Context(), search, nil, 10)
		var names []string
		for _, person := range people {
			names = append(names, person.Username)
		}
		if got := strings.Join(names, " "); err != nil || more || got != want {
			t.Errorf("People(%q) = %q, %v, %v, want %q", search, got, more, err, want)
		}
	}
}

func TestSomebodyInvitedBecomesActiveWithTheFirstSignIn(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "jane", "engine-1", jane)
	actor := idOf(t, s, "jane")
	id, err := s.AddInvited(t.Context(), mia, actor, begin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddInvited(t.Context(), mia, actor, begin); !errors.Is(err, ErrPersonKnown) {
		t.Errorf("a second time: %v, want ErrPersonKnown", err)
	}
	if err := s.InvitationSent(t.Context(), id, "engine-mia", begin); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.Status != "invited" || person.InvitedAt == nil {
		t.Errorf("Person() = %+v, %v", person, err)
	}

	// Again, but the account is not the one that somebody saw.
	if err := s.WithdrawInvitation(t.Context(), id, "engine-other", actor, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation() of another account: %v, want ErrPersonChanged", err)
	}
	if err := s.WithdrawInvitation(t.Context(), id, "engine-mia", actor, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-other", "engine-new", begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("ChangeAccount() of another account: %v, want ErrPersonChanged", err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-mia", "engine-new", begin); err != nil {
		t.Fatal(err)
	}
	// A message for the earlier account does not count.
	if err := s.InvitationSent(t.Context(), id, "engine-mia", begin); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.InvitedAt != nil || person.KeycloakUserID != "engine-new" {
		t.Errorf("Person() = %+v, %v, want nothing sent", person, err)
	}

	start(t, s, "mia", "engine-2", Person{KeycloakUserID: "engine-new", Username: "mia", DisplayName: "Mia Szabó-Őri"})
	if person, err := s.Person(t.Context(), id); err != nil || person.Status != "active" {
		t.Errorf("after the sign-in: %+v, %v", person, err)
	}
	if err := s.WithdrawInvitation(t.Context(), id, "engine-new", actor, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation() after the sign-in: %v, want ErrPersonChanged", err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-new", "engine-newer", begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("ChangeAccount() after the sign-in: %v, want ErrPersonChanged", err)
	}

	rows, err := storetest.Connect(t, db.App).Query(t.Context(), `
		select e.action || ' ' || (e.actor_id = $1) || ' ' || (e.object_id = $2) || ' ' || coalesce(e.before::text, '') || coalesce(e.after::text, '')
		from audit_event e order by sequence`, actor, id)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if got := strings.Join(entries, ";"); err != nil || got != "person.invited true true ;person.invited_again true true " {
		t.Errorf("log = %q, %v", got, err)
	}
}

func TestWithoutTheLogNobodyIsInvited(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "jane", "engine-1", jane)
	actor := idOf(t, s, "jane")
	id, err := s.AddInvited(t.Context(), mia, actor, begin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on audit_event from gopura_app"); err != nil {
		t.Fatal(err)
	}
	other := mia
	other.KeycloakUserID, other.Username = "engine-tom", "tom"
	if _, err := s.AddInvited(t.Context(), other, actor, begin); err == nil {
		t.Error("AddInvited() without the log succeeded")
	}
	if err := s.InvitationSent(t.Context(), id, "engine-mia", begin); err != nil {
		t.Fatal(err)
	}
	if err := s.WithdrawInvitation(t.Context(), id, "engine-mia", actor, begin.Add(time.Minute)); err == nil {
		t.Error("WithdrawInvitation() without the log succeeded")
	}
	if known, err := s.IsKnown(t.Context(), "tom"); err != nil || known {
		t.Errorf("IsKnown() = %v, %v", known, err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.InvitedAt == nil {
		t.Errorf("Person() = %+v, %v, want the invitation", person, err)
	}
	if _, err := s.Person(t.Context(), "0194d3a0-0000-7000-8000-000000000000"); !errors.Is(err, ErrNoPerson) {
		t.Errorf("Person() of nobody: %v", err)
	}
}

// The portal stopped before it noted the new account. Otherwise there would be two people for one.
func TestTheFirstSignInFindsTheInvitedPerson(t *testing.T) {
	s := opened(t, migrated(t))
	start(t, s, "jane", "engine-1", jane)
	id, err := s.AddInvited(t.Context(), mia, idOf(t, s, "jane"), begin)
	if err != nil {
		t.Fatal(err)
	}
	// The same user name, but somebody else: nobody takes over what belongs to the invited person.
	start(t, s, "other", "engine-2", Person{KeycloakUserID: "engine-other", Username: "mia", Email: "other@example.org"})
	if person, err := s.Person(t.Context(), id); err != nil || person.KeycloakUserID != "engine-mia" || person.Status != "invited" {
		t.Errorf("after the sign-in of somebody else: %+v, %v", person, err)
	}
	start(t, s, "mia", "engine-3", Person{KeycloakUserID: "engine-new", Username: "mia", Email: "Mia@example.org"})
	if person, err := s.Person(t.Context(), id); err != nil || person.KeycloakUserID != "engine-new" || person.Status != "active" {
		t.Errorf("after the first sign-in: %+v, %v, want the new account", person, err)
	}
}
