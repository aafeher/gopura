package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

func wiki() NewApplication {
	return NewApplication{
		Key: "wiki", ApplicationSettings: ApplicationSettings{
			Name: Texts{"en": "Wiki", "hu": "Tudástár"}, Description: Texts{"en": "What we know"}, URL: "https://wiki.test/",
			RedirectURIs: []string{"https://wiki.test/b", "https://wiki.test/a"}, PKCE: true, SignatureAlgorithm: "ES256",
		},
		Roles: []NewRole{
			{Key: "viewer", RoleSettings: RoleSettings{Name: Texts{"en": "Reader"}, Description: Texts{"en": "Reads"}, Requestable: true, Steps: []Step{{Kind: access.ApproverManager}}}},
			{Key: "editor", RoleSettings: RoleSettings{Name: Texts{"en": "Writer"}, MaxDays: new(int32(90)), Steps: []Step{{Kind: access.ApproverOwner}}}},
		},
	}
}

// samlWiki is another application, which introduces itself with a name of its own.
func samlWiki() NewApplication {
	a := wiki()
	a.Key, a.Connection, a.EntityID = "archive", ConnectionSAML, "https://archive.test/metadata"
	return a
}

// role is a role that is added, or what one becomes.
func role(name string) RoleSettings {
	return RoleSettings{Name: Texts{"en": name}, Description: Texts{}, Requestable: true, Steps: []Step{{Kind: access.ApproverManager}}}
}

const jobsForApplications = "select kind || ' ' || (args->>'application_id') from river_job order by id"

func TestAnApplicationComesWithItsRolesItsLogAndItsJob(t *testing.T) {
	db, s, admin, other := staffed(t)
	wanted := wiki()
	wanted.OwnerID = &other
	id, err := s.AddApplication(t.Context(), wanted, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Application(t.Context(), id)
	if err != nil || len(got.Roles) != 2 {
		t.Fatalf("Application() = %+v, %v", got, err)
	}
	want := ApplicationDetail{
		ApplicationEntry: ApplicationEntry{ID: id, Key: "wiki", Name: wanted.Name, URL: wanted.URL, Status: "active", Connection: ConnectionOIDC},
		Description:      wanted.Description, Owner: got.Owner, RedirectURIs: wanted.RedirectURIs, PKCE: true, SignatureAlgorithm: "ES256",
		Roles: []Role{
			{ID: got.Roles[0].ID, Key: "viewer", RoleSettings: wanted.Roles[0].RoleSettings, Approvers: []*PersonName{nil}},
			{ID: got.Roles[1].ID, Key: "editor", RoleSettings: RoleSettings{
				Name: Texts{"en": "Writer"}, Description: Texts{}, MaxDays: new(int32(90)), Steps: []Step{{Kind: access.ApproverOwner}},
			}, Approvers: []*PersonName{nil}},
		},
		Version: got.Version,
	}
	if !reflect.DeepEqual(got, want) || got.Owner == nil || got.Owner.ID != other || !got.Version.Equal(begin) {
		t.Errorf("Application() = %+v, want %+v", got, want)
	}
	entries := list(t, db, `select concat_ws(' ', action, object_type, object_id = any($1::uuid[]), actor_id = $2::uuid, after::text)
		from audit_event where action like 'application.%' or action like 'role.%' order by sequence`,
		[]string{id, got.Roles[0].ID, got.Roles[1].ID}, admin)
	for _, part := range []string{"application.added application t t", "role.added role t t", `"key": "wiki"`, `"url": "https://wiki.test/"`, `"https://wiki.test/a"`, `"key": "viewer"`, `"key": "editor"`, `"max_days": 90`, `"approver_kind": ["application_owner"]`} {
		if !strings.Contains(entries, part) {
			t.Errorf("log = %s, want it to contain %s", entries, part)
		}
	}
	if jobs := list(t, db, jobsForApplications); jobs != "application "+id {
		t.Errorf("jobs = %s", jobs)
	}

	ready := func() bool {
		all, err := s.Applications(t.Context())
		one := applicationOf(t, s, id)
		if err != nil || len(all) != 1 || all[0].Ready != one.Ready || !reflect.DeepEqual(all[0].Name, wanted.Name) {
			t.Fatalf("list = %+v, %v, one = %+v", all, err, one)
		}
		return one.Ready
	}
	if ready() {
		t.Error("ready before the engine knows it")
	}
	isSetUp(t, s, id, got.Version.Add(-time.Second))
	if ready() {
		t.Error("ready, but the engine has an earlier version")
	}
	isSetUp(t, s, id, got.Version)
	if !ready() || !applicationOf(t, s, id).Version.Equal(got.Version) {
		t.Error("not ready with this version, or it is another one by now")
	}
}

func applicationOf(t *testing.T, s *Store, id string) ApplicationDetail {
	t.Helper()
	application, err := s.Application(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return application
}

// isSetUp notes that the engine has this version, with a group for every role.
func isSetUp(t *testing.T, s *Store, id string, version time.Time) {
	t.Helper()
	groups := map[string]string{}
	for _, role := range applicationOf(t, s, id).Roles {
		groups[role.ID] = "group-" + role.ID
	}
	if err := s.ApplicationIsSetUp(t.Context(), id, version, "client-"+id, groups); err != nil {
		t.Fatal(err)
	}
}

// added is a portal with one application, which the engine has already.
func added(t *testing.T) (db storetest.Database, s *Store, admin, other, id string) {
	t.Helper()
	db, s, admin, other = staffed(t)
	id, err := s.AddApplication(t.Context(), wiki(), admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	isSetUp(t, s, id, begin)
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "delete from river_job"); err != nil {
		t.Fatal(err)
	}
	return db, s, admin, other, id
}

const lastEntry = `select concat_ws(' ', action, object_type, object_id, actor_id, before::text, after::text) from audit_event order by sequence desc limit 1`

func TestEditAnApplication(t *testing.T) {
	db, s, admin, other, id := added(t)
	seen := applicationOf(t, s, id)
	entries := list(t, db, "select count(*)::text from audit_event")

	// Nothing is new.
	if err := s.EditApplication(t.Context(), id, seen.Version, wiki().ApplicationSettings, admin, begin); err != nil {
		t.Fatal(err)
	}
	if now := applicationOf(t, s, id); !now.Version.Equal(seen.Version) || !now.Ready || list(t, db, jobsForApplications) != "" ||
		list(t, db, "select count(*)::text from audit_event") != entries {
		t.Errorf("a change without a difference did something: %+v", now)
	}

	wanted := ApplicationSettings{
		Name: Texts{"en": "Handbook"}, URL: "https://book.test/", OwnerID: &other, RedirectURIs: []string{"https://book.test/in"},
		LogoutURL: "https://book.test/ended", SignatureAlgorithm: "RS256",
	}
	if err := s.EditApplication(t.Context(), id, seen.Version, wanted, admin, begin); err != nil {
		t.Fatal(err)
	}
	got := applicationOf(t, s, id)
	want := seen
	want.Name, want.Description, want.URL, want.RedirectURIs = wanted.Name, Texts{}, wanted.URL, wanted.RedirectURIs
	want.LogoutURL = wanted.LogoutURL
	want.PKCE, want.SignatureAlgorithm, want.Owner, want.Version, want.Ready = false, "RS256", got.Owner, got.Version, false
	if !reflect.DeepEqual(got, want) || got.Owner == nil || got.Owner.ID != other || !got.Version.After(seen.Version) {
		t.Errorf("application = %+v, want %+v", got, want)
	}
	if jobs := list(t, db, jobsForApplications); jobs != "application "+id {
		t.Errorf("jobs = %s", jobs)
	}
	entry := list(t, db, lastEntry)
	for _, part := range []string{
		"application.changed application " + id + " " + admin, `"url": "https://wiki.test/"`, `"url": "https://book.test/"`, `"owner_id": null`,
		`"owner_id": "` + other + `"`, `"pkce": true`, `"pkce": false`, `"RS256"`, `"logout_url": null`, `"logout_url": "https://book.test/ended"`, `"https://wiki.test/a"`, `"https://book.test/in"`, `"fields": ["name", "description"]`,
	} {
		if !strings.Contains(entry, part) {
			t.Errorf("log = %s, want it to contain %s", entry, part)
		}
	}
	if strings.Contains(entry, "Handbook") {
		t.Errorf("the log contains a text that somebody wrote: %s", entry)
	}

	// Somebody else has seen the version before.
	if err := s.EditApplication(t.Context(), id, seen.Version, wiki().ApplicationSettings, admin, begin); !errors.Is(err, ErrApplicationChanged) {
		t.Errorf("a change of an earlier version: %v, want ErrApplicationChanged", err)
	}
	// An owner who has left stays, but nobody can choose them.
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	wanted.PKCE = true
	if err := s.EditApplication(t.Context(), id, got.Version, wanted, admin, begin); err != nil {
		t.Errorf("with an owner who has left in the meantime: %v", err)
	}
	wanted.OwnerID = nil
	if err := s.EditApplication(t.Context(), id, applicationOf(t, s, id).Version, wanted, admin, begin); err != nil || applicationOf(t, s, id).Owner != nil {
		t.Errorf("without an owner: %v", err)
	}
	wanted.OwnerID = &other
	if err := s.EditApplication(t.Context(), id, applicationOf(t, s, id).Version, wanted, admin, begin); !errors.Is(err, ErrNoOwner) {
		t.Errorf("an owner who has left: %v, want ErrNoOwner", err)
	}
}

func TestRetireAnApplication(t *testing.T) {
	db, s, admin, _, id := added(t)
	for i, step := range []struct {
		active         bool
		status, action string
	}{{false, "retired", "application.retired"}, {true, "active", "application.reinstated"}} {
		before := applicationOf(t, s, id)
		for range 2 { // The second click does nothing.
			if err := s.SetApplicationActive(t.Context(), id, step.active, admin, begin); err != nil {
				t.Fatal(err)
			}
		}
		got := applicationOf(t, s, id)
		if got.Status != step.status || got.Ready || !got.Version.After(before.Version) || !reflect.DeepEqual(got.Roles, before.Roles) {
			t.Errorf("application = %+v", got)
		}
		if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, step.action+" application "+id+" "+admin) || !strings.Contains(entry, `"status": "`+step.status+`"`) {
			t.Errorf("log = %s", entry)
		}
		if jobs := strings.Count(list(t, db, jobsForApplications), "application "+id); jobs != i+1 {
			t.Errorf("%d jobs, want %d", jobs, i+1)
		}
	}
}

func TestAddAndEditARole(t *testing.T) {
	db, s, admin, _, id := added(t)
	seen := applicationOf(t, s, id)
	if err := s.AddRole(t.Context(), id, NewRole{Key: "Viewer", RoleSettings: role("x")}, admin, begin); !errors.Is(err, ErrKeyTaken) {
		t.Errorf("a key that differs only in its case: %v, want ErrKeyTaken", err)
	}
	if now := applicationOf(t, s, id); !reflect.DeepEqual(now, seen) || list(t, db, jobsForApplications) != "" {
		t.Errorf("a refused role changed something: %+v", now)
	}
	if err := s.AddRole(t.Context(), id, NewRole{Key: "boss", RoleSettings: role("Boss")}, admin, begin); err != nil {
		t.Fatal(err)
	}
	got := applicationOf(t, s, id)
	if len(got.Roles) != 3 || got.Roles[2].Key != "boss" || got.Ready || !got.Version.After(seen.Version) || list(t, db, jobsForApplications) != "application "+id {
		t.Errorf("application = %+v", got)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "role.added role "+got.Roles[2].ID+" "+admin) || !strings.Contains(entry, id) {
		t.Errorf("log = %s", entry)
	}

	first, application := got.Roles[0], id
	edit := func(id string, version time.Time) error {
		return s.EditRole(t.Context(), application, id, version, role("Guest"), admin, begin)
	}
	if err := edit(first.ID, seen.Version); !errors.Is(err, ErrApplicationChanged) {
		t.Errorf("a change of an earlier version: %v, want ErrApplicationChanged", err)
	}
	if err := edit(first.ID, got.Version); err != nil {
		t.Fatal(err)
	}
	after := applicationOf(t, s, id)
	want := Role{ID: first.ID, Key: "viewer", RoleSettings: role("Guest"), Approvers: []*PersonName{nil}}
	if !reflect.DeepEqual(after.Roles[0], want) || !reflect.DeepEqual(after.Roles[1:], got.Roles[1:]) || !after.Version.After(got.Version) {
		t.Errorf("roles = %+v", after.Roles)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "role.changed role "+first.ID+" "+admin) ||
		!strings.Contains(entry, `"fields": ["name", "description"]`) || strings.Contains(entry, "Guest") {
		t.Errorf("log = %s", entry)
	}
	if err := edit(first.ID, after.Version); err != nil || !applicationOf(t, s, id).Version.Equal(after.Version) {
		t.Errorf("a change without a difference made a new version, %v", err)
	}

	// The role of another application.
	other := wiki()
	other.Key = "shop"
	shop, err := s.AddApplication(t.Context(), other, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := edit(applicationOf(t, s, shop).Roles[0].ID, after.Version); !errors.Is(err, ErrNoRole) {
		t.Errorf("the role of another application: %v, want ErrNoRole", err)
	}
}

func TestWhoDecidesAboutARole(t *testing.T) {
	db, s, admin, other, id := added(t)
	edit := func(wanted RoleSettings) error {
		before := applicationOf(t, s, id)
		return s.EditRole(t.Context(), id, before.Roles[0].ID, before.Version, wanted, admin, begin)
	}
	chosen := role("Reader")
	chosen.Steps = []Step{{Kind: access.ApproverOwner}, {Kind: access.ApproverPerson, PersonID: new("0194d3a0-0000-7000-8000-000000000000")}}
	if err := edit(chosen); !errors.Is(err, NoApproverError{Step: 1}) || !errors.Is(err, ErrNoApprover) {
		t.Errorf("nobody has this ID: %v, want ErrNoApprover", err)
	}
	for name, wrong := range map[string]RoleSettings{
		"nobody":       {Name: chosen.Name, Steps: []Step{{Kind: access.ApproverPerson}}},
		"both":         {Name: chosen.Name, Steps: []Step{{Kind: access.ApproverManager, PersonID: &other}}},
		"unknown kind": {Name: chosen.Name, Steps: []Step{{Kind: "anybody"}}},
		"no step":      {Name: chosen.Name},
		"no day":       {Name: chosen.Name, Steps: []Step{{Kind: access.ApproverManager}}, MaxDays: new(int32(0))},
	} {
		if err := edit(wrong); err == nil {
			t.Errorf("%s: the database accepts it", name)
		}
	}
	if got := applicationOf(t, s, id); !reflect.DeepEqual(got.Roles[0].RoleSettings, wiki().Roles[0].RoleSettings) {
		t.Errorf("a refused change has changed something: %+v", got.Roles[0])
	}

	chosen.Steps[1].PersonID, chosen.Requestable, chosen.MaxDays, chosen.Critical = &other, false, new(int32(30)), true
	if err := edit(chosen); err != nil {
		t.Fatal(err)
	}
	got := applicationOf(t, s, id).Roles[0]
	if !reflect.DeepEqual(got.RoleSettings, chosen) || len(got.Approvers) != 2 || got.Approvers[0] != nil || got.Approvers[1].ID != other || got.Approvers[1].DisplayName == "" {
		t.Errorf("role = %+v", got)
	}
	entry := list(t, db, "select before::text || after::text from audit_event order by sequence desc limit 1")
	for _, part := range []string{`"approver_kind": ["manager"]`, `"approver_kind": ["application_owner", "person"]`, `"approver_id": []`, other, `"max_days": 30`, `"critical": false`, `"critical": true`, `"requestable": false`, `"requestable": true`} {
		if !strings.Contains(entry, part) {
			t.Errorf("log = %s, want it to contain %s", entry, part)
		}
	}

	// Whoever has left may stay, but cannot be chosen.
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	chosen.MaxDays = nil
	if err := edit(chosen); err != nil || applicationOf(t, s, id).Roles[0].MaxDays != nil {
		t.Errorf("a change beside the approver: %v", err)
	}
	if err := edit(role("Reader")); err != nil || applicationOf(t, s, id).Roles[0].Approvers[0] != nil {
		t.Errorf("back to the manager: %v", err)
	}
	if err := edit(chosen); !errors.Is(err, ErrNoApprover) {
		t.Errorf("somebody who has left: %v, want ErrNoApprover", err)
	}
}

func TestTheLogKnowsWhoAskedForAClientSecret(t *testing.T) {
	db, s, admin, _, id := added(t)
	for renew, action := range map[bool]string{false: "application.secret_shown", true: "application.secret_renewed"} {
		if err := s.NoteClientSecret(t.Context(), id, renew, admin, begin); err != nil {
			t.Fatal(err)
		}
		if entry := list(t, db, lastEntry); entry != action+" application "+id+" "+admin {
			t.Errorf("log = %s, want only %s", entry, action)
		}
	}
	if list(t, db, jobsForApplications) != "" || !applicationOf(t, s, id).Ready {
		t.Error("the application is another one")
	}
	if err := s.ApplicationIsUncertain(t.Context(), id); err != nil || applicationOf(t, s, id).Ready {
		t.Errorf("ready, but nobody knows what the engine has, %v", err)
	}
}

func TestNothingChangesInAnApplicationThatDoesNotExist(t *testing.T) {
	_, s, admin, _ := staffed(t)
	const nobody = "0194d3a0-0000-7000-8000-000000000000"
	for name, err := range map[string]error{
		"edit":     s.EditApplication(t.Context(), nobody, begin, wiki().ApplicationSettings, admin, begin),
		"retire":   s.SetApplicationActive(t.Context(), nobody, false, admin, begin),
		"add role": s.AddRole(t.Context(), nobody, NewRole{Key: "x", RoleSettings: role("x")}, admin, begin),
		"role":     s.EditRole(t.Context(), nobody, nobody, begin, role("x"), admin, begin),
		"secret":   s.NoteClientSecret(t.Context(), nobody, false, admin, begin),
	} {
		if !errors.Is(err, ErrNoApplication) {
			t.Errorf("%s: %v, want ErrNoApplication", name, err)
		}
	}
}

func TestAChangeWithoutTheLogOrTheJobIsNone(t *testing.T) {
	for _, table := range []string{"audit_event", "river_job"} {
		db, s, admin, _, id := added(t)
		if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on "+table+" from gopura_app"); err != nil {
			t.Fatal(err)
		}
		before := applicationOf(t, s, id)
		wanted := wiki().ApplicationSettings
		wanted.PKCE = false
		for name, err := range map[string]error{
			"edit":     s.EditApplication(t.Context(), id, before.Version, wanted, admin, begin),
			"retire":   s.SetApplicationActive(t.Context(), id, false, admin, begin),
			"add role": s.AddRole(t.Context(), id, NewRole{Key: "x", RoleSettings: role("x")}, admin, begin),
			"role":     s.EditRole(t.Context(), id, before.Roles[0].ID, before.Version, role("x"), admin, begin),
		} {
			if err == nil {
				t.Errorf("%s without %s: no error", name, table)
			}
		}
		if after := applicationOf(t, s, id); !reflect.DeepEqual(after, before) {
			t.Errorf("without %s: %+v, want %+v", table, after, before)
		}
	}
}

func TestEveryApplicationIsCheckedOnce(t *testing.T) {
	db, s, admin, _, id := added(t)
	other := wiki()
	other.Key = "shop"
	shop, err := s.AddApplication(t.Context(), other, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "delete from river_job"); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		if err := s.CheckApplications(t.Context()); err != nil {
			t.Fatal(err)
		}
		jobs := list(t, db, jobsForApplications)
		if strings.Count(jobs, id) != want || strings.Count(jobs, shop) != want {
			t.Errorf("jobs = %s, want %d for each application", jobs, want)
		}
	}
	check(1)
	check(1) // The portal starts again, and the engine is still down.
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "update river_job set state = 'completed', finalized_at = now()"); err != nil {
		t.Fatal(err)
	}
	check(2)
}

func TestApplicationsThatCannotBeAdded(t *testing.T) {
	db, s, admin, other := staffed(t)
	if _, err := s.AddApplication(t.Context(), wiki(), admin, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	nobody := "0194d3a0-0000-7000-8000-000000000000"
	before := list(t, db, "select action from audit_event order by sequence")
	for name, test := range map[string]struct {
		change func(*NewApplication)
		want   error // Nil means that the database refuses it.
	}{
		"the same key":                  {func(*NewApplication) {}, ErrKeyTaken},
		"an owner who has left":         {func(a *NewApplication) { a.Key, a.OwnerID = "x1", &other }, ErrNoOwner},
		"an owner nobody knows":         {func(a *NewApplication) { a.Key, a.OwnerID = "x1", &nobody }, ErrNoOwner},
		"two roles with one key":        {func(a *NewApplication) { a.Key, a.Roles[1].Key = "x1", "Viewer" }, nil},
		"a role with a colon":           {func(a *NewApplication) { a.Key, a.Roles[1].Key = "x1", "a:b" }, nil},
		"a key with a colon":            {func(a *NewApplication) { a.Key = "x:1" }, nil},
		"no name":                       {func(a *NewApplication) { a.Key, a.Name = "x1", Texts{} }, nil},
		"no redirect address":           {func(a *NewApplication) { a.Key, a.RedirectURIs = "x1", []string{} }, nil},
		"SAML without a name":           {func(a *NewApplication) { a.Key, a.Connection = "x1", ConnectionSAML }, ErrEntityID},
		"SAML without an address":       {func(a *NewApplication) { *a = samlWiki(); a.RedirectURIs = nil }, ErrRedirects},
		"a name without SAML":           {func(a *NewApplication) { a.Key, a.EntityID = "x1", "x1" }, ErrEntityID},
		"a name with a space":           {func(a *NewApplication) { *a = samlWiki(); a.EntityID = "a b" }, nil},
		"a name too long":               {func(a *NewApplication) { *a = samlWiki(); a.EntityID = strings.Repeat("a", 256) }, nil},
		"the name of another one":       {func(a *NewApplication) { *a = samlWiki(); a.EntityID = "wiki" }, ErrEntityIDTaken},
		"no address for ended sessions": {func(a *NewApplication) { *a = samlWiki(); a.LogoutURL = "https://wiki.test/ended" }, ErrLogoutURL},
		"a weak signature":              {func(a *NewApplication) { a.Key, a.SignatureAlgorithm = "x1", "HS256" }, nil},
	} {
		wanted := wiki()
		test.change(&wanted)
		if _, err := s.AddApplication(t.Context(), wanted, admin, begin); err == nil || test.want != nil && !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	if all, err := s.Applications(t.Context()); err != nil || len(all) != 1 {
		t.Errorf("applications = %+v, %v, want one", all, err)
	}
	if after := list(t, db, "select action from audit_event order by sequence"); after != before {
		t.Errorf("log = %s, want nothing new", after)
	}
	if _, err := s.Application(t.Context(), nobody); !errors.Is(err, ErrNoApplication) {
		t.Errorf("an application that does not exist: %v", err)
	}
}

func TestWithoutTheLogOrTheJobNoApplicationIsAdded(t *testing.T) {
	for _, table := range []string{"audit_event", "river_job", "role"} {
		db, s, admin, _ := staffed(t)
		if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on "+table+" from gopura_app"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddApplication(t.Context(), wiki(), admin, begin); err == nil {
			t.Errorf("no error without %s", table)
		}
		if all, err := s.Applications(t.Context()); err != nil || len(all) != 0 {
			t.Errorf("without %s: %+v, %v, want nothing", table, all, err)
		}
	}
}

func TestThePortalCannotChangeKeysOrDeleteApplications(t *testing.T) {
	db, s, admin, _ := staffed(t)
	if _, err := s.AddApplication(t.Context(), wiki(), admin, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"update application set key = 'x1'", "update role set key = 'x1'", "delete from application", "delete from role",
		"update role set application_id = uuidv7()",
	} {
		if _, err := storetest.Connect(t, db.App).Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v, want it refused", statement, err)
		}
	}
}

func TestAnApplicationWithSAML(t *testing.T) {
	db, s, admin, _, other := added(t)
	id, err := s.AddApplication(t.Context(), samlWiki(), admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	seen := applicationOf(t, s, id)
	if seen.Connection != ConnectionSAML || seen.EntityID != samlWiki().EntityID || seen.Ready || !slices.Equal(seen.RedirectURIs, samlWiki().RedirectURIs) {
		t.Errorf("application = %+v", seen)
	}
	entry := list(t, db, "select after::text from audit_event where action = 'application.added' and object_id = '"+id+"'")
	if !strings.Contains(entry, `"entity_id": "https://archive.test/metadata"`) || strings.Contains(entry, "pkce") || strings.Contains(entry, "signature") {
		t.Errorf("log = %s", entry)
	}
	if jobs := list(t, db, jobsForApplications); jobs != "application "+id {
		t.Errorf("jobs = %s", jobs)
	}
	if err := s.NoteClientSecret(t.Context(), id, false, admin, begin); !errors.Is(err, ErrNoApplication) {
		t.Errorf("a client secret: %v, want none", err)
	}

	// The engine knows every application under one name.
	late := wiki()
	late.Key = "late"
	edit := func(id string, change func(*ApplicationSettings)) error {
		wanted := samlWiki().ApplicationSettings
		change(&wanted)
		return s.EditApplication(t.Context(), id, applicationOf(t, s, id).Version, wanted, admin, begin)
	}
	for name, test := range map[string]struct{ got, want error }{
		"no name":                {edit(id, func(a *ApplicationSettings) { a.EntityID = "" }), ErrEntityID},
		"no address":             {edit(id, func(a *ApplicationSettings) { a.RedirectURIs = nil }), ErrRedirects},
		"a name for OIDC":        {edit(other, func(a *ApplicationSettings) { a.EntityID = "other" }), ErrEntityID},
		"ended sessions":         {edit(id, func(a *ApplicationSettings) { a.LogoutURL = "https://archive.test/ended" }), ErrLogoutURL},
		"the key of another one": {edit(id, func(a *ApplicationSettings) { a.EntityID = "wiki" }), ErrEntityIDTaken},
		"another name":           {edit(id, func(a *ApplicationSettings) { a.EntityID = "late" }), nil},
	} {
		if !errors.Is(test.got, test.want) {
			t.Errorf("%s: %v, want %v", name, test.got, test.want)
		}
	}
	if got := applicationOf(t, s, id).EntityID; got != "late" {
		t.Errorf("entity ID = %q", got)
	}
	if entry := list(t, db, lastEntry); !strings.Contains(entry, `"entity_id": "late"`) || !strings.Contains(entry, `"entity_id": "https://archive.test/metadata"`) {
		t.Errorf("log = %s", entry)
	}
	if _, err := s.AddApplication(t.Context(), late, admin, begin); !errors.Is(err, ErrKeyTaken) {
		t.Errorf("a key that is the name of another application: %v, want ErrKeyTaken", err)
	}
}
