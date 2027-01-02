package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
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

func personOf(t *testing.T, s *Store, id string) PersonDetail {
	t.Helper()
	person, err := s.Person(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return person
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
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.Status != "invited" || person.InvitedAt == nil {
		t.Errorf("Person() = %+v, %v", person, err)
	}

	// Again, but the account is not the one that somebody saw.
	other := personOf(t, s, id)
	other.KeycloakUserID = "engine-other"
	if err := s.WithdrawInvitation(t.Context(), other, actor, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation() of another account: %v, want ErrPersonChanged", err)
	}
	if err := s.WithdrawInvitation(t.Context(), personOf(t, s, id), actor, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-other", "engine-new", mia.Email, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("ChangeAccount() of another account: %v, want ErrPersonChanged", err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-mia", "engine-new", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	// A message for the earlier account does not count.
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.InvitedAt != nil || person.KeycloakUserID != "engine-new" {
		t.Errorf("Person() = %+v, %v, want nothing sent", person, err)
	}

	start(t, s, "mia", "engine-2", Person{KeycloakUserID: "engine-new", Username: "mia", Email: "Mia@example.org", DisplayName: "Mia Szabó-Őri"})
	if person, err := s.Person(t.Context(), id); err != nil || person.Status != "active" {
		t.Errorf("after the sign-in: %+v, %v", person, err)
	}
	if err := s.WithdrawInvitation(t.Context(), personOf(t, s, id), actor, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation() after the sign-in: %v, want ErrPersonChanged", err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-new", "engine-newer", mia.Email, begin); !errors.Is(err, ErrPersonChanged) {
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
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.WithdrawInvitation(t.Context(), personOf(t, s, id), actor, begin.Add(time.Minute)); err == nil {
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

// edited returns what a person looks like, ready for a change.
func edited(t *testing.T, s *Store, id string) Edit {
	t.Helper()
	person, err := s.Person(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{GivenName: "Jane", FamilyName: "Doe", Email: person.Email, Version: person.Version}
	if person.GivenName != nil {
		edit.GivenName, edit.FamilyName = *person.GivenName, *person.FamilyName
	}
	if person.Manager != nil {
		edit.ManagerID = &person.Manager.ID
	}
	return edit
}

func fine() error { return nil }

// inOrder adds people who are active, and returns their IDs.
func inOrder(t *testing.T, s *Store, names ...string) []string {
	t.Helper()
	ids := make([]string, len(names))
	for i, name := range names {
		start(t, s, name, "engine-"+name, Person{KeycloakUserID: "account-" + name, Username: name, GivenName: name, FamilyName: "Doe", DisplayName: name + " Doe"})
		ids[i] = idOf(t, s, name)
	}
	return ids
}

func logOf(t *testing.T, db storetest.Database) string {
	t.Helper()
	rows, err := storetest.Connect(t, db.App).Query(t.Context(),
		"select concat_ws(' ', action, before::text, after::text) from audit_event order by sequence")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(entries, ";")
}

func TestNobodyIsTheirOwnManagerNotEvenThroughOthers(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	ids := inOrder(t, s, "ann", "bob", "cid", "dan")
	manage := func(person, manager string) error {
		edit := edited(t, s, person)
		edit.ManagerID = &manager
		return s.EditPerson(t.Context(), person, edit, ids[0], begin, func() error { return errors.New("the account has no manager") })
	}
	for _, person := range ids {
		if err := manage(person, person); !errors.Is(err, ErrManagerCircle) {
			t.Errorf("their own manager: %v, want ErrManagerCircle", err)
		}
	}
	if err := manage(ids[1], ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := manage(ids[2], ids[1]); err != nil {
		t.Fatal(err)
	}
	for _, manager := range ids[1:3] {
		if err := manage(ids[0], manager); !errors.Is(err, ErrManagerCircle) {
			t.Errorf("a circle: %v, want ErrManagerCircle", err)
		}
	}
	if err := manage(ids[0], "0194d3a0-0000-7000-8000-000000000000"); !errors.Is(err, ErrNoManager) {
		t.Errorf("nobody: %v, want ErrNoManager", err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "update person set status = 'left', former_status = 'active' where id = $1", ids[3]); err != nil {
		t.Fatal(err)
	}
	if err := manage(ids[0], ids[3]); !errors.Is(err, ErrNoManager) {
		t.Errorf("somebody who has left: %v, want ErrNoManager", err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "update person set status = 'active', former_status = null, ends_on = '2100-01-01' where id = $1", ids[3]); err != nil {
		t.Fatal(err)
	}
	if err := manage(ids[0], ids[3]); !errors.Is(err, ErrNoManager) {
		t.Errorf("somebody who is going to leave: %v, want ErrNoManager", err)
	}
	if person, err := s.Person(t.Context(), ids[0]); err != nil || person.Manager != nil {
		t.Errorf("Person() = %+v, %v, want no manager", person, err)
	}
	if person, err := s.Person(t.Context(), ids[2]); err != nil || person.Manager == nil || *person.Manager != (Manager{ID: ids[1], DisplayName: "bob Doe", Username: "bob"}) {
		t.Errorf("Person() = %+v, %v, want bob", person, err)
	}
	want := `person.manager_changed {"manager_id": null} {"manager_id": "` + ids[0] + `"};person.manager_changed {"manager_id": null} {"manager_id": "` + ids[1] + `"}`
	if got := logOf(t, db); got != want {
		t.Errorf("log = %s, want %s", got, want)
	}
}

func TestTwoChangesAtOnceMakeNoCircle(t *testing.T) {
	s := opened(t, migrated(t))
	ids := inOrder(t, s, "ann", "bob", "cid", "dan", "eve")
	// Bob reports to Cid, and Dan to Ann. The two changes touch different people, also in the log, so only the lock keeps them apart.
	for _, i := range []int{1, 3} {
		edit := edited(t, s, ids[i])
		edit.ManagerID = &ids[(i+1)%4]
		if err := s.EditPerson(t.Context(), ids[i], edit, ids[4], begin, fine); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, 2)
	for _, i := range []int{0, 2} {
		edit := edited(t, s, ids[i])
		edit.ManagerID = &ids[i+1]
		// The change waits, so that both are under way.
		edit.FamilyName = "Roe"
		go func() {
			results <- s.EditPerson(t.Context(), ids[i], edit, ids[4], begin, func() error { time.Sleep(200 * time.Millisecond); return nil })
		}()
	}
	one, other := <-results, <-results
	if one != nil || !errors.Is(other, ErrManagerCircle) {
		t.Errorf("EditPerson() = %v and %v, want one to succeed", one, other)
	}
}

// The log refers to whoever makes a change, while somebody else is changing them.
func TestTwoPeopleEditEachOtherAtOnce(t *testing.T) {
	s := opened(t, migrated(t))
	ids := inOrder(t, s, "ann", "bob")
	results := make(chan error, 2)
	for range 20 {
		for i := range ids {
			edit := edited(t, s, ids[i])
			edit.FamilyName += "x"
			go func() { results <- s.EditPerson(t.Context(), ids[i], edit, ids[1-i], begin, fine) }()
		}
		for range ids {
			if err := <-results; err != nil {
				t.Fatalf("EditPerson() = %v", err)
			}
		}
	}
}

func TestAChangeIsCompleteOrNothing(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	id := inOrder(t, s, "ann")[0]
	edit := edited(t, s, id)
	address := "ann@example.org"
	edit.GivenName, edit.Email = "Anna", &address

	down := errors.New("down")
	if err := s.EditPerson(t.Context(), id, edit, id, begin, func() error { return down }); !errors.Is(err, down) {
		t.Errorf("EditPerson() = %v, want the failure of the engine", err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.DisplayName != "ann Doe" || person.Email != nil || logOf(t, db) != "" {
		t.Errorf("after the failure: %+v, %v, log %q", person, err, logOf(t, db))
	}
	if err := s.EditPerson(t.Context(), id, edit, id, begin, fine); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.DisplayName != "Anna Doe" || *person.Email != address {
		t.Errorf("Person() = %+v, %v", person, err)
	}
	// No name and no address in the log.
	if got := logOf(t, db); got != `person.changed {"fields": ["name", "email"]}` {
		t.Errorf("log = %s", got)
	}

	// Somebody else still has the earlier state on the screen.
	edit.FamilyName = "Roe"
	if err := s.EditPerson(t.Context(), id, edit, id, begin, fine); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("a change of an earlier state: %v, want ErrPersonChanged", err)
	}
	// Signing in is no change.
	edit = edited(t, s, id)
	start(t, s, "later", "engine-later", Person{KeycloakUserID: "account-ann", Username: "ann", DisplayName: "Else"})
	edit.ManagerID = nil
	// An earlier attempt that failed may have changed the account, so it gets what the portal has.
	if err := s.EditPerson(t.Context(), id, edit, id, begin, func() error { return down }); !errors.Is(err, down) {
		t.Errorf("a change of nothing: %v, want a call to the engine", err)
	}
	if got := logOf(t, db); strings.Count(got, ";") != 0 {
		t.Errorf("log = %s, want nothing new", got)
	}
	if err := s.EditPerson(t.Context(), "0194d3a0-0000-7000-8000-000000000000", edit, id, begin, fine); !errors.Is(err, ErrNoPerson) {
		t.Errorf("nobody: %v, want ErrNoPerson", err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on audit_event from gopura_app"); err != nil {
		t.Fatal(err)
	}
	edit.GivenName = "Ann"
	if err := s.EditPerson(t.Context(), id, edit, id, begin, fine); err == nil {
		t.Error("a change without the log succeeded")
	}
}

func TestOnlyAnAdministratorMakesAuditors(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	ids := inOrder(t, s, "ann", "bob")
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'auditor')", ids[1])
	for _, id := range ids {
		if err := s.SetAuditor(t.Context(), id, true, ids[1], begin); !errors.Is(err, ErrNotAdministrator) {
			t.Errorf("an auditor made an auditor: %v", err)
		}
	}
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", ids[0])
	change(t, db, "delete from portal_role where role = 'auditor'")
	// A second time changes nothing.
	for _, wanted := range []bool{true, true, false, false} {
		if err := s.SetAuditor(t.Context(), ids[1], wanted, ids[0], begin); err != nil {
			t.Fatal(err)
		}
		if person, err := s.Person(t.Context(), ids[1]); err != nil || person.Auditor != wanted || person.Administrator {
			t.Errorf("person = %+v, %v", person, err)
		}
	}
	const entries = "select concat_ws(' ', action, before->>'role', after->>'role', object_id) from audit_event where action like 'portal_role.%' order by sequence"
	if got := list(t, db, entries); strings.Count(got, "portal_role.granted auditor "+ids[1]) != 1 || strings.Count(got, "portal_role.ended auditor "+ids[1]) != 1 {
		t.Errorf("log = %s", got)
	}
	day := begin.AddDate(0, 0, -1)
	// Whoever leaves loses it, and does not get it back. That is in the log, also if the last day is over.
	if err := errors.Join(s.SetAuditor(t.Context(), ids[1], true, ids[0], begin), s.SetActive(t.Context(), ids[1], false, ids[0], begin), s.SetActive(t.Context(), ids[1], true, ids[0], begin)); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), ids[1]); err != nil || person.Auditor {
		t.Errorf("after the return: %+v, %v", person, err)
	}
	if err := errors.Join(s.SetAuditor(t.Context(), ids[1], true, ids[0], begin), s.SetLastDay(t.Context(), ids[1], &day, ids[0], begin), s.Leave(t.Context(), today, begin)); err != nil {
		t.Fatal(err)
	}
	if person, err := s.Person(t.Context(), ids[1]); err != nil || person.Auditor || person.Status != "left" {
		t.Errorf("after the last day: %+v, %v", person, err)
	}
	if got := list(t, db, entries); strings.Count(got, "portal_role.ended auditor "+ids[1]) != 3 {
		t.Errorf("log = %s", got)
	}
}

func TestAnAdministratorNeverEndsTheOwnRole(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	ids := inOrder(t, s, "ann", "bob")
	set := func(id string, wanted bool, actor string) error {
		return s.SetAdministrator(t.Context(), id, wanted, actor, begin)
	}
	if err := set(ids[0], true, ids[0]); !errors.Is(err, ErrNotAdministrator) {
		t.Errorf("somebody made themselves an administrator: %v", err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "insert into portal_role (person_id, role) values ($1, 'administrator')", ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := set(ids[0], false, ids[0]); !errors.Is(err, ErrOwnRole) {
		t.Errorf("the own role: %v, want ErrOwnRole", err)
	}
	invited, err := s.AddInvited(t.Context(), mia, ids[0], begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := set(invited, true, ids[0]); !errors.Is(err, ErrNotActive) {
		t.Errorf("somebody who has not signed in: %v, want ErrNotActive", err)
	}
	if err := set("0194d3a0-0000-7000-8000-000000000000", true, ids[0]); !errors.Is(err, ErrNoPerson) {
		t.Errorf("nobody: %v, want ErrNoPerson", err)
	}
	for range 2 { // A second click changes nothing.
		if err := set(ids[1], true, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	// At the same moment each ends the role of the other. The first one is not finished yet.
	first, err := storetest.Connect(t, db.App).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(t.Context()) }()
	if err := generated.New(first).LockAdministrators(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Exec(t.Context(), "update portal_role set ended_at = now() where person_id = $1", ids[1]); err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() { second <- set(ids[0], false, ids[1]) }()
	owner := storetest.Connect(t, db.Owner)
	for waiting := false; !waiting; {
		select {
		case err := <-second:
			t.Fatalf("SetAdministrator() = %v, it did not wait", err)
		case <-time.After(10 * time.Millisecond):
		}
		if err := owner.QueryRow(t.Context(), "select exists (select from pg_locks where locktype = 'advisory' and not granted)").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, ErrNotAdministrator) {
		t.Errorf("SetAdministrator() = %v, want ErrNotAdministrator", err)
	}
	for range 2 {
		if err := set(ids[1], true, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	if err := set(ids[1], false, ids[0]); err != nil {
		t.Fatal(err)
	}
	role := `{"role": "administrator"}`
	if got, want := logOf(t, db), "person.invited;portal_role.granted "+role+";portal_role.granted "+role+";portal_role.ended "+role; got != want {
		t.Errorf("log = %s, want %s", got, want)
	}
	if _, err := storetest.Connect(t, db.App).Exec(t.Context(), "update portal_role set ended_at = null where ended_at is not null"); err == nil {
		t.Error("a role came back to life")
	}
}

func TestAnotherAddressTakesTheInvitationBack(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	actor := inOrder(t, s, "ann")[0]
	id, err := s.AddInvited(t.Context(), mia, actor, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	edit := edited(t, s, id)
	address := "right@example.org"
	edit.Email, edit.WithdrawInvitation = &address, true
	seen := personOf(t, s, id)
	if err := s.EditPerson(t.Context(), id, edit, actor, begin, fine); err != nil {
		t.Fatal(err)
	}
	// Somebody sends the invitation again at the same moment, and still knows the earlier address.
	if err := s.WithdrawInvitation(t.Context(), seen, actor, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation() of an earlier state: %v, want ErrPersonChanged", err)
	}
	if err := s.ChangeAccount(t.Context(), id, "engine-mia", "engine-new", mia.Email, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("ChangeAccount() for the earlier address: %v, want ErrPersonChanged", err)
	}
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	// Whoever reads the earlier mailbox may have set up the account.
	err = s.StartSession(t.Context(), Person{KeycloakUserID: "engine-mia", Username: "mia", Email: mia.Email}, NewSession{
		Hash: hash("stranger"), KeycloakSessionID: "engine-9", TokensEncrypted: []byte("sealed"), SignedInAt: begin, ExpiresAt: begin.Add(time.Hour),
	}, begin)
	if !errors.Is(err, ErrOtherAddress) || isOpen(t, s, "stranger", begin) || personOf(t, s, id).Status != StatusInvited {
		t.Errorf("a sign-in with the earlier address: %v, want ErrOtherAddress and no session", err)
	}
	if person, err := s.Person(t.Context(), id); err != nil || person.InvitedAt != nil || *person.Email != address {
		t.Errorf("Person() = %+v, %v, want the new address and no invitation", person, err)
	}
	if got := logOf(t, db); got != `person.invited;person.changed {"fields": ["email"]};person.invited_again` {
		t.Errorf("log = %s", got)
	}
}
