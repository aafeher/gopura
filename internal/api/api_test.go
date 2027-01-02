package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

func nobody(*http.Request) (*session, error) { return nil, nil }

func somebody(*http.Request) (*session, error) {
	return &session{personID: "7", displayName: "Example Person"}, nil
}

type noInput struct{}

type textInput struct {
	Limit int `query:"limit" maximum:"10"`
	Body  struct {
		Text string `json:"text" maxLength:"7"`
	}
}

type noOutput struct{}

func call(t *testing.T, handler http.Handler, method, path, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		request.Header.Set(header[i], header[i+1])
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func wantProblem(t *testing.T, response *httptest.ResponseRecorder, status int, code Code) Problem {
	t.Helper()
	var p Problem
	if err := json.Unmarshal(response.Body.Bytes(), &p); err != nil {
		t.Fatalf("answer %d %q: %v", response.Code, response.Body, err)
	}
	if response.Code != status || p.Status != status || p.Code != code || p.Title != http.StatusText(status) {
		t.Errorf("answer = %d %s, want %d %s", response.Code, response.Body, status, code)
	}
	if got := response.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := response.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	return p
}

func TestAnOperationWithoutAPermissionStopsTheStart(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	register(newServer(slog.New(slog.DiscardHandler), nobody), operation{id: "forgotten", method: http.MethodGet, path: "/forgotten"},
		func(context.Context, *noInput) (*noOutput, error) { return nil, nil })
}

// Somebody may call Huma directly and so avoid the check above.
func TestAnOperationWithoutAPermissionIsRefused(t *testing.T) {
	s := newServer(slog.New(slog.DiscardHandler), somebody)
	huma.Register(s.huma, huma.Operation{OperationID: "around", Method: http.MethodGet, Path: "/api/v1/around"},
		func(context.Context, *noInput) (*noOutput, error) {
			t.Error("the handler was called")
			return nil, nil
		})
	wantProblem(t, call(t, s.handler(), http.MethodGet, "/api/v1/around", ""), 500, codeServerFailed)
}

func TestSessionNeedsASession(t *testing.T) {
	wantProblem(t, call(t, New(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil), http.MethodGet, "/api/v1/session", ""), 401, codeSessionMissing)
}

func TestSession(t *testing.T) {
	s := newServer(slog.New(slog.DiscardHandler), somebody)
	s.registerSession()
	response := call(t, s.handler(), http.MethodGet, "/api/v1/session", "")
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"personId":"7","displayName":"Example Person","administrator":false,"auditor":false}` {
		t.Errorf("answer = %d %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestAFailedLookupOfTheSessionIsNoPermission(t *testing.T) {
	var log bytes.Buffer
	s := newServer(slog.New(slog.NewTextHandler(&log, nil)), func(*http.Request) (*session, error) {
		return &session{}, errors.New("the reason")
	})
	s.registerSession()
	response := call(t, s.handler(), http.MethodGet, "/api/v1/session", "")
	wantProblem(t, response, 500, codeServerFailed)
	if strings.Contains(response.Body.String(), "the reason") || !strings.Contains(log.String(), "the reason") {
		t.Errorf("answer = %s, log = %s, want the reason only in the log", response.Body, log.String())
	}
}

func TestOnlyAnAdministratorMayDoWhatAdministratorsDo(t *testing.T) {
	for name, test := range map[string]struct {
		session *session
		status  int
		code    Code
	}{
		"nobody":        {nil, http.StatusUnauthorized, codeSessionMissing},
		"somebody":      {&session{personID: "7"}, http.StatusForbidden, codeNotAllowed},
		"administrator": {&session{personID: "7", administrator: true}, http.StatusNoContent, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(slog.New(slog.DiscardHandler), func(*http.Request) (*session, error) { return test.session, nil })
			called := false
			register(s, operation{id: "manage", method: http.MethodGet, path: "/manage", permission: permissionAdministrator},
				func(context.Context, *noInput) (*noOutput, error) { called = true; return nil, nil })
			response := call(t, s.handler(), http.MethodGet, "/api/v1/manage", "")
			if test.code != "" {
				wantProblem(t, response, test.status, test.code)
			} else if response.Code != test.status {
				t.Errorf("answer = %d %s, want %d", response.Code, response.Body, test.status)
			}
			if called != (test.code == "") {
				t.Errorf("the operation was called: %v", called)
			}
		})
	}
}

// echo accepts a text, and fails in the way that the text names.
func echo(t *testing.T, log *bytes.Buffer) http.Handler {
	t.Helper()
	s := newServer(slog.New(slog.NewTextHandler(log, nil)), somebody)
	register(s, operation{id: "echo", method: http.MethodPost, path: "/echo", permission: permissionPublic},
		func(_ context.Context, input *textInput) (*noOutput, error) {
			switch input.Body.Text {
			case "error":
				return nil, errors.New("internal detail")
			case "huma":
				return nil, huma.Error409Conflict("internal detail")
			case "huma500":
				return nil, huma.Error500InternalServerError("lost", errors.New("internal detail"))
			case "wrapped":
				return nil, fmt.Errorf("internal detail: %w", fail(codeServerFailed))
			case "panic":
				panic("internal detail")
			case "gone":
				return nil, fail(codeNotFound)
			}
			return nil, nil
		})
	register(s, operation{id: "private", method: http.MethodPost, path: "/private", permission: permissionSignedIn},
		func(context.Context, *textInput) (*noOutput, error) { return nil, nil })
	return s.handler()
}

func TestInternalErrorsStayInside(t *testing.T) {
	for _, text := range []string{"error", "panic", "huma500", "wrapped"} {
		t.Run(text, func(t *testing.T) {
			var log bytes.Buffer
			response := call(t, echo(t, &log), http.MethodPost, "/api/v1/echo", `{"text":"`+text+`"}`)
			wantProblem(t, response, 500, codeServerFailed)
			if strings.Contains(response.Body.String(), "internal detail") {
				t.Errorf("answer = %s", response.Body)
			}
			if !strings.Contains(log.String(), "internal detail") {
				t.Errorf("log = %q, want the reason", log.String())
			}
		})
	}
}

func TestErrorsOfHumaLoseTheirText(t *testing.T) {
	response := call(t, echo(t, &bytes.Buffer{}), http.MethodPost, "/api/v1/echo", `{"text":"huma"}`)
	wantProblem(t, response, 409, codeRefused)
	if strings.Contains(response.Body.String(), "internal detail") {
		t.Errorf("answer = %s", response.Body)
	}
}

func TestWrongRequests(t *testing.T) {
	tests := map[string]struct {
		path, body, contentType string
		status                  int
		code                    Code
		location                string
	}{
		"too long a value":  {"/api/v1/echo", `{"text":"hunter2 and more"}`, "", 422, codeInvalid, "body.text"},
		"wrong type":        {"/api/v1/echo", `{"text":["hunter2"]}`, "", 422, codeInvalid, "body.text"},
		"unknown field":     {"/api/v1/echo", `{"text":"a","more":"hunter2"}`, "", 422, codeInvalid, "body.more"},
		"wrong parameter":   {"/api/v1/echo?limit=hunter2", `{"text":"a"}`, "", 422, codeInvalid, "query.limit"},
		"unknown parameter": {"/api/v1/echo?other=hunter2", `{"text":"a"}`, "", 422, codeInvalid, "query.other"},
		"other case":        {"/api/v1/echo", `{"TEXT":"a"}`, "", 422, codeInvalid, "body"},
		"broken query":      {"/api/v1/echo?limit=%zz", `{"text":"a"}`, "", 400, codeMalformed, ""},
		"broken JSON":       {"/api/v1/echo", `{"text":hunter2`, "", 400, codeMalformed, ""},
		"no body":           {"/api/v1/echo", "", "", 400, codeMalformed, ""},
		"other format":      {"/api/v1/echo", "text=hunter2", "application/x-www-form-urlencoded", 415, codeUnsupportedType, ""},
		"too large":         {"/api/v1/echo", `{"text":"` + strings.Repeat("a", maxBodyBytes) + `"}`, "", 413, codeTooLarge, ""},
		"problem of ours":   {"/api/v1/echo", `{"text":"gone"}`, "", 404, codeNotFound, ""},
		"unknown path":      {"/api/v1/nothing", "", "", 404, codeNotFound, ""},
		"unknown version":   {"/api/v2/echo", "", "", 404, codeNotFound, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var header []string
			if test.contentType != "" {
				header = []string{"Content-Type", test.contentType}
			}
			response := call(t, echo(t, &bytes.Buffer{}), http.MethodPost, test.path, test.body, header...)
			p := wantProblem(t, response, test.status, test.code)
			if test.location != "" && (len(p.Errors) == 0 || p.Errors[0].Location != test.location) {
				t.Errorf("errors = %+v, want %s", p.Errors, test.location)
			}
			if strings.Contains(response.Body.String(), "hunter2") {
				t.Errorf("answer = %s, it repeats the input", response.Body)
			}
		})
	}
}

func TestThePermissionComesBeforeTheInput(t *testing.T) {
	s := newServer(slog.New(slog.DiscardHandler), nobody)
	register(s, operation{id: "private", method: http.MethodPost, path: "/private", permission: permissionSignedIn},
		func(context.Context, *textInput) (*noOutput, error) { return nil, nil })
	wantProblem(t, call(t, s.handler(), http.MethodPost, "/api/v1/private", "{"), 401, codeSessionMissing)
}

func TestChangesFromAnotherOriginAreRefused(t *testing.T) {
	handler := echo(t, &bytes.Buffer{})
	for name, header := range map[string][]string{
		"another site":       {"Sec-Fetch-Site", "cross-site"},
		"another subdomain":  {"Sec-Fetch-Site", "same-site"},
		"an older browser":   {"Origin", "https://other.example"},
		"an unknown origin":  {"Origin", "null"},
		"a similar own name": {"Origin", "https://example.com.other.example"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"/api/v1/echo", "/api/v1/private"} {
				wantProblem(t, call(t, handler, http.MethodPost, path, `{"text":"a"}`, header...), 403, codeForeignOrigin)
			}
		})
	}
	for name, header := range map[string][]string{
		"our own page":           {"Sec-Fetch-Site", "same-origin", "Origin", "https://example.com"},
		"our own, older browser": {"Origin", "https://example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			if response := call(t, handler, http.MethodPost, "/api/v1/echo", `{"text":"a"}`, header...); response.Code != http.StatusNoContent {
				t.Errorf("answer = %d %s, want 204", response.Code, response.Body)
			}
		})
	}
}

func TestAnUnfinishedAnswerBreaksTheConnection(t *testing.T) {
	for name, handle := range map[string]http.HandlerFunc{
		"panic after the content": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("half"))
			panic("too late")
		},
		"panic after the status": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			panic("too late")
		},
		"deliberate": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(slog.New(slog.DiscardHandler), nobody)
			s.mux.HandleFunc("GET /api/half", handle)
			defer func() {
				if cause := recover(); cause != http.ErrAbortHandler { //nolint:errorlint // See server.recover.
					t.Errorf("panic = %v, want http.ErrAbortHandler", cause)
				}
			}()
			call(t, s.handler(), http.MethodGet, "/api/half", "")
		})
	}
}

func TestAnotherMethodIsNotFound(t *testing.T) {
	wantProblem(t, call(t, New(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil), http.MethodPut, "/api/v1/session", ""), 404, codeNotFound)
}

func TestErrorsOfHumaGetACode(t *testing.T) {
	for status, want := range map[int]Code{
		400: codeMalformed, 404: codeNotFound, 406: codeRefused, 408: codeTimeout,
		413: codeTooLarge, 415: codeUnsupportedType, 422: codeInvalid, 500: codeServerFailed, 503: codeServerFailed,
	} {
		if got := translate(status, "", nil); got.Code != want || got.Status != status {
			t.Errorf("translate(%d) = %d %s, want %s", status, got.Status, got.Code, want)
		}
	}
}

// brokenBody fails while it is read, like a connection that breaks.
type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("internal detail") }

func TestErrorsBeforeTheHandlerAreLogged(t *testing.T) {
	var log bytes.Buffer
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/echo", brokenBody{})
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	echo(t, &log).ServeHTTP(response, request)
	wantProblem(t, response, 500, codeServerFailed)
	if !strings.Contains(log.String(), "internal detail") {
		t.Errorf("log = %q, want the reason", log.String())
	}
}

func TestTheDescriptionNamesEveryAnswer(t *testing.T) {
	s := newServer(slog.New(slog.DiscardHandler), nobody)
	handle := func(context.Context, *noInput) (*noOutput, error) { return nil, nil }
	register(s, operation{id: "read", method: http.MethodGet, path: "/read", permission: permissionPublic}, handle)
	register(s, operation{id: "read-own", method: http.MethodGet, path: "/read-own", permission: permissionSignedIn}, handle)
	register(s, operation{id: "end", method: http.MethodDelete, path: "/end", permission: permissionSignedIn}, handle)
	register(s, operation{id: "change", method: http.MethodPost, path: "/change", permission: permissionSignedIn},
		func(context.Context, *textInput) (*noOutput, error) { return nil, nil })

	paths := s.huma.OpenAPI().Paths
	for name, test := range map[string]struct {
		operation *huma.Operation
		want      string
	}{
		"read":     {paths["/api/v1/read"].Get, "204 400 422 429 500"},
		"read-own": {paths["/api/v1/read-own"].Get, "204 400 401 422 429 500"},
		"end":      {paths["/api/v1/end"].Delete, "204 400 401 403 422 429 500"},
		"change":   {paths["/api/v1/change"].Post, "204 400 401 403 408 413 415 422 429 500"},
	} {
		var got []string
		for status := range test.operation.Responses {
			got = append(got, status)
		}
		slices.Sort(got)
		if strings.Join(got, " ") != test.want {
			t.Errorf("%s answers %v, want %s", name, got, test.want)
		}
	}
	if got := len(s.huma.OpenAPI().Components.Schemas.Map()["Problem"].Properties["code"].Enum); got != len(codes) {
		t.Errorf("the description has %d codes, want %d", got, len(codes))
	}
}

func TestNothingLeadsToAnotherHost(t *testing.T) {
	for _, path := range []string{"/docs", "/openapi.json", "/openapi.yaml", "/schemas/Problem.json", "/api/v1/docs"} {
		wantProblem(t, call(t, New(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil), http.MethodGet, path, ""), 404, codeNotFound)
	}
}

// Every constant of the type Code must have a status, or fail would hide it behind server.failed.
func TestEveryCodeHasAStatus(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "problem.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if kind, ok := spec.Type.(*ast.Ident); !ok || kind.Name != "Code" {
			return true
		}
		found++
		text, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
		if err != nil {
			t.Fatal(err)
		}
		if got := fail(Code(text)).Code; got != Code(text) {
			t.Errorf("%s is missing from codes", text)
		}
		return true
	})
	if found != len(codes) {
		t.Errorf("%d constants, but %d codes with a status", found, len(codes))
	}
}
