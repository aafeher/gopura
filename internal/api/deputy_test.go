package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

func (p *portal) idOf(username string) (id string) {
	p.Helper()
	if err := storetest.Connect(p.T, p.db.Owner).QueryRow(p.Context(), "select id::text from person where username = $1", username).Scan(&id); err != nil {
		p.Fatal(err)
	}
	return id
}

func deputyChoice(id, first, last string) string {
	return fmt.Sprintf(`{"deputyId":%q,"firstDay":%q,"lastDay":%q}`, id, first, last)
}

func TestNobodyHasADeputyWithoutASession(t *testing.T) {
	p, _ := employed(t)
	clear(p.cookies)
	for _, call := range [][3]string{
		{http.MethodGet, "/session/deputy", ""},
		{http.MethodPut, "/session/deputy", deputyChoice(p.idOf("max"), "2027-01-04", "2027-01-05")},
		{http.MethodDelete, "/session/deputy", ""},
		{http.MethodGet, "/colleagues?search=max", ""},
	} {
		wantProblem(t, p.send(call[0], call[1], call[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
}

func TestDeputiesThatCannotBe(t *testing.T) {
	p, _ := employed(t)
	p.execute("insert into person (keycloak_user_id, username, display_name, status) values ('engine-ina', 'ina', 'Ina Vited', 'invited')")
	max := p.idOf("max")
	for name, body := range map[string]string{
		"oneself":              deputyChoice(p.idOf("jane"), "2027-01-04", "2027-01-05"),
		"nobody":               deputyChoice("0194d3a0-0000-7000-8000-000000000000", "2027-01-04", "2027-01-05"),
		"not here yet":         deputyChoice(p.idOf("ina"), "2027-01-04", "2027-01-05"),
		"began yesterday":      deputyChoice(max, "2027-01-03", "2027-01-05"),
		"ends before it began": deputyChoice(max, "2027-01-06", "2027-01-05"),
		"for too long":         deputyChoice(max, "2027-01-04", "2028-01-05"),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, p.send(http.MethodPut, "/session/deputy", body, "Content-Type", "application/json"), 422, codeInvalid)
		})
	}
	if own := answered[OwnDeputy](p, http.MethodGet, "/session/deputy", "", 200); own.Deputy != nil || own.Today != "2027-01-04" || own.LatestDay != "2028-01-04" {
		t.Errorf("own = %+v", own)
	}
}

// Whoever has stolen a session could become the deputy, and approve requests for critical roles with a sign-in of their own.
func TestADeputyNeedsAFreshSignIn(t *testing.T) {
	p, _ := employed(t)
	p.now = began.Add(access.FreshFor + time.Second)
	wantProblem(t, p.send(http.MethodPut, "/session/deputy", deputyChoice(p.idOf("max"), "2027-01-04", "2027-01-05"), "Content-Type", "application/json"), 403, codeNotFresh)
	if own := answered[OwnDeputy](p, http.MethodGet, "/session/deputy", "", 200); own.Deputy != nil || !own.SignInAgain {
		t.Errorf("own = %+v", own)
	}
	// To end it gives nobody anything.
	if response := p.send(http.MethodDelete, "/session/deputy", ""); response.Code != 204 {
		t.Errorf("end: %d %s", response.Code, response.Body)
	}
	p.now = began.Add(access.FreshFor)
	if own := answered[OwnDeputy](p, http.MethodGet, "/session/deputy", "", 200); own.SignInAgain {
		t.Errorf("own = %+v", own)
	}
}

func TestChooseADeputy(t *testing.T) {
	p, _ := employed(t)
	if response := p.send(http.MethodPut, "/session/deputy", deputyChoice(p.idOf("max"), "2027-01-10", "2028-01-04"), "Content-Type", "application/json"); response.Code != 204 {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	own := answered[OwnDeputy](p, http.MethodGet, "/session/deputy", "", 200)
	if own.Deputy == nil || own.Deputy.DisplayName != "Max Boss" || !own.Deputy.Active || own.Deputy.FirstDay != "2027-01-10" || own.Deputy.LastDay != "2028-01-04" {
		t.Errorf("own = %+v", own.Deputy)
	}
	for range 2 { // The second time there is nothing to end.
		if response := p.send(http.MethodDelete, "/session/deputy", ""); response.Code != 204 {
			t.Fatalf("%d %s", response.Code, response.Body)
		}
	}
	if own := answered[OwnDeputy](p, http.MethodGet, "/session/deputy", "", 200); own.Deputy != nil {
		t.Errorf("own = %+v", own.Deputy)
	}
}

func TestColleaguesAreOnlyNames(t *testing.T) {
	p, _ := employed(t)
	p.execute("update person set email = 'secret@example.org' where username = 'max'")
	p.execute("insert into person (keycloak_user_id, username, display_name, status, former_status) values ('engine-maxine', 'maxine', 'Maxine Gone', 'left', 'active')")
	p.execute("insert into person (keycloak_user_id, username, display_name, status) values ('engine-ina', 'ina', 'Ina Vited', 'invited')")
	for _, search := range []string{"", "m", "%20%20m%20"} {
		wantProblem(t, p.send(http.MethodGet, "/colleagues?search="+search, ""), 422, codeInvalid)
	}
	for search, want := range map[string]int{"bo%20ma": 1, "secret": 0, "jane": 0, "maxine": 0, "vited": 0} {
		if found := answered[ColleagueList](p, http.MethodGet, "/colleagues?search="+search, "", 200); len(found.People) != want {
			t.Errorf("%s: %+v", search, found.People)
		}
	}
}
