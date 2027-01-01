package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestNobodyReviewsWithoutBeingAllowed(t *testing.T) {
	p, roles := employed(t)
	nobody := "0194d3a0-0000-7000-8000-000000000000"
	if list := answered[ReviewList](p, http.MethodGet, "/reviews", "", 200); list.Reviews == nil || len(list.Reviews) != 0 || list.Today == "" {
		t.Errorf("reviews = %+v", list)
	}
	wantProblem(t, p.send(http.MethodGet, "/reviews/"+nobody, ""), 404, codeNotFound)
	wantProblem(t, p.send(http.MethodPost, "/reviews/"+nobody+"/items/"+nobody+"/decision", `{"result":"keep"}`, "Content-Type", "application/json"), 404, codeNotFound)
	p.execute("update portal_role set ended_at = now() where ended_at is null")
	wantProblem(t, p.send(http.MethodPost, "/applications/"+roles[0]+"/reviews", ""), 403, codeNotAllowed)
}

func TestReviews(t *testing.T) {
	p := administered(t)
	p.execute(`insert into person (username, display_name, status, keycloak_user_id) values ('john', 'John Roe', 'active', 'engine-john')`)
	application := p.add(strings.Replace(wiki, `"roles"`, `"reviewMonths": 12, "roles"`, 1))
	path := "/applications/" + application.ID
	if application.ReviewMonths == nil || *application.ReviewMonths != 12 || application.NextReview == "" || application.OpenReview != nil {
		t.Errorf("a new application = %+v", application)
	}
	if response := p.send(http.MethodPost, "/applications", strings.Replace(wiki, `"roles"`, `"reviewMonths": 5, "roles"`, 1), "Content-Type", "application/json"); response.Code != 422 {
		t.Errorf("5 months: %d", response.Code)
	}
	wantProblem(t, p.send(http.MethodPost, path+"/reviews", ""), 409, codeNothingToReview)

	p.execute(`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select p.id, p.id, r.id, 'x', '2099-02-01', 'approved', now() from person p, role r where r.key = 'viewer'`)
	p.execute(`insert into assignment (person_id, role_id, request_id, valid_from, valid_until) select subject_id, role_id, id, now(), valid_until from access_request`)
	begun := answered[ApplicationDetails](p, http.MethodPost, path+"/reviews", "", 201)
	if begun.OpenReview == nil || begun.OpenReview.LastDay == "" {
		t.Fatalf("begun = %+v", begun)
	}
	wantProblem(t, p.send(http.MethodPost, path+"/reviews", ""), 409, codeReviewOpen)
	list := answered[ReviewList](p, http.MethodGet, "/reviews", "", 200)
	if len(list.Reviews) != 1 || list.Reviews[0].Total != 2 || list.Reviews[0].Decided != 0 || list.Reviews[0].Waiting != 1 || list.Reviews[0].Owner != nil {
		t.Fatalf("list = %+v", list)
	}

	review := "/reviews/" + begun.OpenReview.ID
	seen := answered[ReviewDetails](p, http.MethodGet, review, "", 200)
	decide := func(item ReviewItem) string {
		return review + "/items/" + item.AssignmentID + "/decision"
	}
	if len(seen.Items) != 2 || seen.Items[0].Person.Username != "jane" || seen.Items[0].MayDecide || !seen.Items[1].MayDecide {
		t.Fatalf("review = %+v", seen)
	}
	wantProblem(t, p.send(http.MethodPost, decide(seen.Items[0]), `{"result":"keep"}`, "Content-Type", "application/json"), 403, codeSelfApproval)
	if response := p.send(http.MethodPost, decide(seen.Items[1]), `{"result":"keep"}`, "Content-Type", "application/json"); response.Code != 204 {
		t.Fatalf("keep: %d %s", response.Code, response.Body)
	}
	wantProblem(t, p.send(http.MethodPost, decide(seen.Items[1]), `{"result":"remove"}`, "Content-Type", "application/json"), 409, codeReviewDecided)
	seen = answered[ReviewDetails](p, http.MethodGet, review, "", 200)
	if seen.Decided != 1 || seen.Waiting != 0 || seen.Items[1].Result != "keep" || seen.Items[1].By.Username != "jane" || seen.Items[1].DecidedAt == nil {
		t.Errorf("after the decision = %+v", seen)
	}

	entries := answered[LogPage](p, http.MethodGet, "/log-entries?kind=application", "", 200).Entries
	if len(entries) == 0 || entries[0].Action != "application.review_begun" {
		t.Errorf("entries = %+v", entries)
	}
}
