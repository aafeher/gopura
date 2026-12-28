package keycloak

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func answering(t *testing.T, handler http.HandlerFunc) *session {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &session{client: newClient(server.URL + "/"), token: "hunter2"}
}

func TestErrorsRepeatNothingThatWasSent(t *testing.T) {
	s := answering(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"conflict","error_description":"hunter2","errorMessage":"User hunter2 exists"}`))
	})
	err := s.call(t.Context(), http.MethodPost, "/users?username=hunter2", object{"password": "hunter2"}, nil)
	if !isStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "POST /users") || !strings.Contains(err.Error(), "conflict") {
		t.Errorf("error = %v, want the action, the status and the code", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error = %v, want it without what was sent", err)
	}
}

func TestAFailedConnectionHasAlwaysTheSameReason(t *testing.T) {
	s := answering(t, func(w http.ResponseWriter, _ *http.Request) {
		connection, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		// Ends it with a reset, like a container whose program does not listen yet.
		_ = connection.(*net.TCPConn).SetLinger(0)
		_ = connection.Close()
	})
	first := s.call(t.Context(), http.MethodPost, "/", nil, nil)
	second := s.call(t.Context(), http.MethodPost, "/", nil, nil)
	if first == nil || second == nil || first.Error() != second.Error() {
		t.Errorf("errors = %v and %v, want the same", first, second)
	}
}

func TestATokenFollowsNoRedirect(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the request went elsewhere") }))
	defer elsewhere.Close()
	s := answering(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	})
	if err := s.call(t.Context(), http.MethodGet, "/", nil, nil); !isStatus(err, http.StatusTemporaryRedirect) {
		t.Errorf("error = %v, want 307", err)
	}
}

func TestAnswersThatMakeNoSenseAreErrors(t *testing.T) {
	s := answering(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) })
	var out object
	if err := s.call(t.Context(), http.MethodGet, "/", nil, &out); err == nil {
		t.Error("no error for a page instead of JSON")
	}
	s = answering(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	if _, err := s.client.token(t.Context(), "x", url.Values{}); err == nil {
		t.Error("no error for an answer without a token")
	}
}
