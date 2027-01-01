package api

import (
	"net/http"
	"testing"
)

func TestDifferences(t *testing.T) {
	p := administered(t)
	application := p.add(wiki)
	if found := answered[DifferenceList](p, http.MethodGet, "/differences", "", 200); found.Differences == nil || len(found.Differences) != 0 {
		t.Errorf("differences = %+v", found)
	}
	p.execute(`insert into drift (account_id, account_name, application_id, role_key, kind, detected_at) values ('engine-x', 'stranger', '` + application.ID + `', 'by-hand', 'extra', now())`)
	found := answered[DifferenceList](p, http.MethodGet, "/differences", "", 200).Differences
	if len(found) != 1 || found[0].Kind != "extra" || found[0].Account != "stranger" || found[0].Person != nil || found[0].Role != nil || found[0].RoleKey != "by-hand" || found[0].Application.ID != application.ID {
		t.Fatalf("differences = %+v", found)
	}
	path := "/differences/" + found[0].ID + "/correction"
	wantProblem(t, p.send(http.MethodPost, "/differences/"+application.ID+"/correction", ""), 404, codeNotFound)
	if response := p.send(http.MethodPost, path, ""); response.Code != 204 {
		t.Errorf("correct: %d %s", response.Code, response.Body)
	}
	wantProblem(t, p.send(http.MethodPost, path, ""), 404, codeNotFound)
	entries := answered[LogPage](p, http.MethodGet, "/log-entries?kind=access", "", 200).Entries
	if len(entries) != 1 || entries[0].Action != "access.drift_corrected" || entries[0].Application == nil || entries[0].Actor == nil {
		t.Fatalf("entries = %+v", entries)
	}
	details := answered[LogEntryDetails](p, http.MethodGet, "/log-entries/"+entries[0].ID, "", 200)
	if len(details.Changes) != 2 || details.Changes[0].Field != "difference" || details.Changes[1].Field != "key" {
		t.Errorf("changes = %+v", details.Changes)
	}

	p.execute("update portal_role set ended_at = now() where ended_at is null")
	wantProblem(t, p.send(http.MethodGet, "/differences", ""), 403, codeNotAllowed)
	wantProblem(t, p.send(http.MethodPost, path, ""), 403, codeNotAllowed)
}
