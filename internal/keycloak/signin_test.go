package keycloak

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // Authenticator apps use it.
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
)

const (
	testPassword = "correct horse battery staple"
	testSecret   = "secret-of-the-tests-"
)

// code returns what an authenticator app shows now (RFC 6238).
func code() string { return codeOf(testSecret) }

// codeOf does the same for any secret.
func codeOf(secret string) string {
	hash := hmac.New(sha1.New, []byte(secret))
	_ = binary.Write(hash, binary.BigEndian, time.Now().Unix()/30)
	sum := hash.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff%1_000_000)
}

func service(t *testing.T, cfg config.Keycloak) *Service {
	t.Helper()
	s, err := New(cfg, testPortal, noMail, "hu", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// withJane prepares an engine that knows one person, and returns her ID.
func withJane(t *testing.T) (*Service, *session, string) {
	t.Helper()
	cfg := fresh(t)
	cfg.NotifyURL = notifyURL
	mustEnsure(t, cfg)
	a := administrator(t)
	do(t, a, http.MethodPost, "/admin/realms/gopura/users", object{
		"username": "jane", "email": "jane@example.org", "firstName": "Jane", "lastName": "Doe", "enabled": true,
		"credentials": []object{
			{"type": "password", "value": testPassword},
			{ //nolint:gosec // Only for the tests.
				"type": "otp", "secretData": `{"value":"` + testSecret + `"}`,
				"credentialData": `{"subType":"totp","digits":6,"period":30,"counter":0,"algorithm":"HmacSHA1"}`,
			},
		},
	}, nil)
	// She signs in more often than her app has a new code.
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{
		"otpPolicyCodeReusable": true, "otpPolicyType": "totp", "otpPolicyAlgorithm": "HmacSHA1", "otpPolicyDigits": 6,
		"otpPolicyInitialCounter": 0, "otpPolicyLookAheadWindow": 1, "otpPolicyPeriod": 30,
	}, nil)
	var people []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/users?username=jane", nil, &people)
	return service(t, cfg), a, people[0]["id"].(string)
}

var action = regexp.MustCompile(`(?i)action="([^"]+)"`)

// browse returns a function that requests pages like a browser: it keeps the cookies.
func browse(t *testing.T, s *Service) func(method, address string, form url.Values) *http.Response {
	t.Helper()
	cookies := map[string]string{}
	return func(method, address string, form url.Values) *http.Response {
		t.Helper()
		// The name for browsers leads nowhere here.
		target := s.client.address + strings.TrimPrefix(address, testPortal)
		r, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for name, value := range cookies {
			r.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // It is sent, not set.
		}
		response, err := s.client.http.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range response.Cookies() {
			cookies[c.Name] = c.Value
		}
		return response
	}
}

// form returns the address that the form of a page sends to.
func form(t *testing.T, page *http.Response) string {
	t.Helper()
	content, err := io.ReadAll(page.Body)
	_ = page.Body.Close()
	found := action.FindSubmatch(content)
	if err != nil || found == nil {
		t.Fatalf("no form on the sign-in page: %d, %v", page.StatusCode, err)
	}
	return strings.ReplaceAll(string(found[1]), "&amp;", "&")
}

// visit walks through the sign-in pages, and returns what the engine sends to the portal.
func visit(t *testing.T, s *Service, address string) Answer {
	t.Helper()
	request := browse(t, s)
	page := request(http.MethodGet, address, nil)
	page = request(http.MethodPost, form(t, page), url.Values{"username": {"jane"}, "password": {testPassword}})
	if page.StatusCode != http.StatusOK {
		t.Fatalf("after the password: %d, want the question for the code", page.StatusCode)
	}
	back := request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
	_ = back.Body.Close()
	location, err := back.Location()
	if err != nil || !strings.HasPrefix(location.String(), testPortal+callbackPath+"?") {
		t.Fatalf("after the code: %d to %v, %v", back.StatusCode, location, err)
	}
	query := location.Query()
	return Answer{State: query.Get("state"), Code: query.Get("code"), Issuer: query.Get("iss"), Error: query.Get("error")}
}

func begin(t *testing.T, s *Service) (Answer, Attempt) {
	t.Helper()
	address, attempt, err := s.BeginSignIn(t.Context(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	return visit(t, s, address), attempt
}

func signInJane(t *testing.T, s *Service) SignedIn {
	t.Helper()
	answer, attempt := begin(t, s)
	person, err := s.FinishSignIn(t.Context(), answer, attempt)
	if err != nil {
		t.Fatal(err)
	}
	return person
}

func TestOnlyTheAnswerToOurOwnQuestionSignsIn(t *testing.T) {
	s, _, id := withJane(t)
	for name, change := range map[string]func(*Answer, *Attempt){
		"another state":    func(a *Answer, _ *Attempt) { a.State = random() },
		"no state":         func(a *Answer, b *Attempt) { a.State, b.State = "", "" },
		"another issuer":   func(a *Answer, _ *Attempt) { a.Issuer = "https://other.test/realms/gopura" },
		"no issuer":        func(a *Answer, _ *Attempt) { a.Issuer = "" },
		"open for long":    func(a *Answer, _ *Attempt) { a.Error = "temporarily_unavailable" },
		"another nonce":    func(_ *Answer, b *Attempt) { b.Nonce = random() },
		"no nonce":         func(_ *Answer, b *Attempt) { b.Nonce = "" },
		"another verifier": func(_ *Answer, b *Attempt) { b.Verifier = random() },
		"another code":     func(a *Answer, _ *Attempt) { a.Code = "x" },
		"an error":         func(a *Answer, _ *Attempt) { a.Error = "access_denied" },
	} {
		answer, attempt := begin(t, s)
		change(&answer, &attempt)
		person, err := s.FinishSignIn(t.Context(), answer, attempt)
		stale := slices.Contains([]string{"another state", "no state", "open for long", "another code", "another verifier"}, name)
		if err == nil || person != (SignedIn{}) || errors.Is(err, ErrStaleAnswer) != stale {
			t.Errorf("%s: %+v, %v, stale should be %v", name, person, err, stale)
		}
	}

	answer, attempt := begin(t, s)
	person, err := s.FinishSignIn(t.Context(), answer, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if person.UserID != id || person.Username != "jane" || person.Email != "jane@example.org" || person.DisplayName != "Jane Doe" ||
		person.SessionID == "" || time.Since(person.At).Abs() > time.Minute {
		t.Errorf("person = %+v", person)
	}
	if _, err := s.FinishSignIn(t.Context(), answer, attempt); !errors.Is(err, ErrStaleAnswer) {
		t.Errorf("the same answer again: %v, want ErrStaleAnswer", err)
	}
}

func TestASessionEndsWithTheOneInTheEngine(t *testing.T) {
	s, a, id := withJane(t)
	for name, end := range map[string]func(SignedIn){
		"signed out": func(p SignedIn) {
			for range 2 {
				if err := s.EndSession(t.Context(), p.RefreshToken.Reveal()); err != nil {
					t.Fatalf("EndSession() = %v", err)
				}
			}
		},
		"removed": func(p SignedIn) { do(t, a, http.MethodDelete, "/admin/realms/gopura/sessions/"+p.SessionID, nil, nil) },
		"disabled": func(SignedIn) {
			do(t, a, http.MethodPut, "/admin/realms/gopura/users/"+id, object{"enabled": false}, nil)
		},
	} {
		do(t, a, http.MethodPut, "/admin/realms/gopura/users/"+id, object{"enabled": true}, nil)
		person := signInJane(t, s)
		next, err := s.RenewSession(t.Context(), person.RefreshToken.Reveal())
		if err != nil || next == "" {
			t.Fatalf("%s: RenewSession() = %v before the end", name, err)
		}
		// Two requests at the same moment.
		if _, err := s.RenewSession(t.Context(), person.RefreshToken.Reveal()); err != nil {
			t.Errorf("%s: the same token again: %v", name, err)
		}
		end(person)
		if _, err := s.RenewSession(t.Context(), next); !errors.Is(err, ErrSessionOver) {
			t.Errorf("%s: RenewSession() = %v, want ErrSessionOver", name, err)
		}
	}
}

func TestATroubleOfTheEngineIsNotTheEndOfASession(t *testing.T) {
	s, a, _ := withJane(t)
	person := signInJane(t, s)
	troubled := map[string]*Service{}
	stopped := settings(t, strings.Repeat("a", 64))
	stopped.URL = "http://127.0.0.1:1"
	troubled["it does not answer"] = service(t, stopped)
	troubled["it does not know our key"] = service(t, settings(t, strings.Repeat("b", 64)))
	for name, other := range troubled {
		if _, err := other.RenewSession(t.Context(), person.RefreshToken.Reveal()); err == nil || errors.Is(err, ErrSessionOver) {
			t.Errorf("%s: RenewSession() = %v, want an error that does not end the session", name, err)
		}
		if err := other.EndSession(t.Context(), person.RefreshToken.Reveal()); err == nil {
			t.Errorf("%s: EndSession() reports success", name)
		}
	}
	if _, _, err := troubled["it does not answer"].BeginSignIn(t.Context(), "", "", false); err == nil {
		t.Error("the browser is sent to an engine that does not answer")
	}
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{"enabled": false}, nil)
	if _, err := s.RenewSession(t.Context(), person.RefreshToken.Reveal()); err == nil || errors.Is(err, ErrSessionOver) {
		t.Errorf("a disabled realm: RenewSession() = %v, want an error that does not end the session", err)
	}
}

func TestTheEngineTellsWhenASessionHasEnded(t *testing.T) {
	s, a, _ := withJane(t)
	person := signInJane(t, s)
	do(t, a, http.MethodDelete, "/admin/realms/gopura/sessions/"+person.SessionID, nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var message string
	for id := ""; id != person.SessionID; {
		select {
		case message = <-messages:
			// Others are from earlier tests.
			id, _ = s.EndedSession(t.Context(), message)
		case <-ctx.Done():
			t.Fatal("the engine said nothing")
		}
	}

	answer, attempt := begin(t, s)
	var tokens object
	if err := s.asPortal(t.Context(), "/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {answer.Code}, "code_verifier": {attempt.Verifier},
		"redirect_uri": {testPortal + callbackPath},
	}, &tokens); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(message, ".")
	for name, wrong := range map[string]string{
		"nothing": "", "no token": "x.y.z", "a token of a session": tokens["id_token"].(string),
		"no signature": parts[0] + "." + parts[1] + ".", "changed": parts[0] + "." + parts[1] + "." + encode(make([]byte, 64)),
		"unsigned": encode([]byte(`{"alg":"none"}`)) + "." + parts[1] + ".",
	} {
		if id, err := s.EndedSession(t.Context(), wrong); err == nil || id != "" {
			t.Errorf("%s: EndedSession() = %q, %v, want an error", name, id, err)
		}
	}
	other := service(t, settings(t, strings.Repeat("a", 64)))
	other.verifier = newVerifier(other.client, "https://other.test/realms/gopura", time.Now)
	if _, err := other.EndedSession(t.Context(), message); err == nil {
		t.Error("a message of another installation was accepted")
	}
	late := newVerifier(s.client, s.issuer, func() time.Time { return time.Now().Add(time.Hour) })
	if _, err := late.VerifyLogout(t.Context(), message); err == nil {
		t.Error("an old message was accepted")
	}
}

func TestAPasswordAloneDoesNotSignIn(t *testing.T) {
	s, a, id := withJane(t)
	const clients = "/admin/realms/gopura/clients"
	do(t, a, http.MethodPost, clients, object{"clientId": "direct", "publicClient": true, "directAccessGrantsEnabled": true}, nil)
	direct := func(more url.Values) error {
		form := url.Values{"grant_type": {"password"}, "client_id": {"direct"}, "username": {"jane"}, "password": {testPassword}}
		maps.Copy(form, more)
		_, err := s.client.token(t.Context(), realm, form)
		return err
	}
	if direct(nil) == nil {
		t.Error("an application that sends the password itself gets in without the code")
	}
	if err := direct(url.Values{"totp": {code()}}); err != nil {
		t.Errorf("with the code: %v", err)
	}

	person := "/admin/realms/gopura/users/" + id
	var list []object
	do(t, a, http.MethodGet, person+"/credentials", nil, &list)
	for _, credential := range list {
		if credential["type"] == "otp" {
			do(t, a, http.MethodDelete, person+"/credentials/"+credential["id"].(string), nil, nil)
		}
	}
	if direct(nil) == nil {
		t.Error("an application that sends the password itself gets in for a person without a second factor")
	}
	// Other tasks wait.
	do(t, a, http.MethodPut, person, object{"requiredActions": []string{"UPDATE_PROFILE", "VERIFY_EMAIL", "UPDATE_PASSWORD"}}, nil)
	address, _, err := s.BeginSignIn(t.Context(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	request := browse(t, s)
	back := request(http.MethodPost, form(t, request(http.MethodGet, address, nil)), url.Values{"username": {"jane"}, "password": {testPassword}})
	_ = back.Body.Close()
	location, err := back.Location()
	if err != nil || !strings.Contains(location.String(), "/required-action?execution=CONFIGURE_TOTP") {
		t.Errorf("after the password: %d to %v, %v, want the page to set up an authenticator app", back.StatusCode, location, err)
	}
}

var jane = url.Values{"username": {"jane"}, "password": {testPassword}}

func TestATaskOpensInTheEngine(t *testing.T) {
	s, _, _ := withJane(t)
	if _, _, err := s.BeginSignIn(t.Context(), "", "delete_account", false); err == nil {
		t.Error("an unknown task was accepted")
	}
	//nolint:gosec // Names of fields, not passwords.
	for task, field := range map[Task]string{TaskPassword: "password-new", TaskAuthenticator: "totpSecret", TaskPasskey: "attestationObject"} {
		address, attempt, err := s.BeginSignIn(t.Context(), "", task, false)
		if err != nil || attempt.Task != task {
			t.Fatalf("task = %q, %v, want %q", attempt.Task, err, task)
		}
		request := browse(t, s)
		page := request(http.MethodPost, form(t, request(http.MethodGet, address, nil)), jane)
		page = request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
		_ = page.Body.Close()
		location, err := page.Location()
		if err != nil {
			t.Fatalf("%s: %d, %v", task, page.StatusCode, err)
		}
		page = request(http.MethodGet, location.String(), nil)
		content, err := io.ReadAll(page.Body)
		_ = page.Body.Close()
		if err != nil || !strings.Contains(string(content), field) {
			t.Errorf("%s: the page has no field %s", task, field)
			continue
		}
		cancelled := request(http.MethodPost, strings.ReplaceAll(string(action.FindSubmatch(content)[1]), "&amp;", "&"), url.Values{"cancel-aia": {"true"}})
		_ = cancelled.Body.Close()
		if location, err = cancelled.Location(); err != nil {
			t.Fatalf("%s: %d, %v", task, cancelled.StatusCode, err)
		}
		query := location.Query()
		person, err := s.FinishSignIn(t.Context(), Answer{
			State: query.Get("state"), Code: query.Get("code"), Issuer: query.Get("iss"), TaskStatus: query.Get("kc_action_status"),
		}, attempt)
		if err != nil || person.Outcome != OutcomeCancelled {
			t.Errorf("%s: outcome = %q, %v, want cancelled", task, person.Outcome, err)
		}
	}
}

// Everybody can write the address of the sign-in, with any task in it.
func TestNobodyChangesTheirOwnNameOrAddress(t *testing.T) {
	s, a, id := withJane(t)
	try := func() object {
		for _, task := range []string{"UPDATE_PROFILE", "VERIFY_PROFILE", "UPDATE_EMAIL"} {
			address, _, err := s.BeginSignIn(t.Context(), "", "", false)
			if err != nil {
				t.Fatal(err)
			}
			request := browse(t, s)
			page := request(http.MethodPost, form(t, request(http.MethodGet, address+"&kc_action="+task, nil)), jane)
			page = request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
			// The way leads back to the portal, or to a page with a form.
			for page.StatusCode == http.StatusFound {
				_ = page.Body.Close()
				location, err := page.Location()
				if err != nil {
					t.Fatalf("%s: %v", task, err)
				}
				if strings.HasPrefix(location.String(), testPortal+callbackPath) {
					break
				}
				page = request(http.MethodGet, location.String(), nil)
			}
			if page.StatusCode == http.StatusFound {
				continue
			}
			t.Logf("%s opens a page", task)
			page = request(http.MethodPost, form(t, page), url.Values{
				"email": {"boss@example.org"}, "firstName": {"The"}, "lastName": {"Boss"},
			})
			_ = page.Body.Close()
		}
		var person object
		do(t, a, http.MethodGet, "/admin/realms/gopura/users/"+id, nil, &person)
		return object{"username": person["username"], "email": person["email"], "firstName": person["firstName"], "lastName": person["lastName"]}
	}
	want := object{"username": "jane", "email": "jane@example.org", "firstName": "Jane", "lastName": "Doe"}
	if have := try(); !reflect.DeepEqual(have, want) {
		t.Errorf("the person is now %v, want %v", have, want)
	}
	// The second lock holds alone: the page opens, and changes nothing.
	const task = "/admin/realms/gopura/authentication/required-actions/UPDATE_PROFILE"
	var settings object
	do(t, a, http.MethodGet, task, nil, &settings)
	settings["enabled"] = true
	do(t, a, http.MethodPut, task, settings, nil)
	if have := try(); !reflect.DeepEqual(have, want) {
		t.Errorf("with the page open the person is now %v, want %v", have, want)
	}
}

func TestOnlyTheEngineSaysThatATaskIsDone(t *testing.T) {
	for _, test := range []struct {
		task   Task
		status string
		want   Outcome
	}{
		{"", "success", ""},
		{TaskPassword, "", OutcomeFailed},
		{TaskPassword, "error", OutcomeFailed},
		{TaskPassword, "cancelled", OutcomeCancelled},
		{TaskPassword, "success", OutcomeDone},
	} {
		if have := outcomeOf(test.task, test.status); have != test.want {
			t.Errorf("outcomeOf(%q, %q) = %q, want %q", test.task, test.status, have, test.want)
		}
	}
}

func TestATaskNeedsARecentSignIn(t *testing.T) {
	s, a, _ := withJane(t)
	// Another limit than recently, so that nobody has to wait for 5 minutes.
	for _, alias := range actions {
		path := authentication + "/required-actions/" + alias
		var task object
		do(t, a, http.MethodGet, path, nil, &task)
		task["config"] = object{"max_auth_age": "1"}
		do(t, a, http.MethodPut, path, task, nil)
	}
	address, _, err := s.BeginSignIn(t.Context(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	request := browse(t, s)
	page := request(http.MethodPost, form(t, request(http.MethodGet, address, nil)), jane)
	page = request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
	_ = page.Body.Close()
	time.Sleep(2500 * time.Millisecond)
	for task := range actions {
		address, _, err := s.BeginSignIn(t.Context(), "", task, false)
		if err != nil {
			t.Fatal(err)
		}
		page := request(http.MethodGet, address, nil)
		content, err := io.ReadAll(page.Body)
		_ = page.Body.Close()
		if err != nil || page.StatusCode != http.StatusOK || !strings.Contains(string(content), `name="password"`) {
			t.Errorf("%s: %d, %v, want the question for the password", task, page.StatusCode, err)
		}
	}
}

func TestWhoeverSignsInAgainProvesEverything(t *testing.T) {
	s, _, _ := withJane(t)
	request := browse(t, s)
	// answer is what the engine sends to the portal, or nothing if it asks for something.
	answer := func(page *http.Response) Answer {
		t.Helper()
		location, err := page.Location()
		if err != nil {
			return Answer{}
		}
		_ = page.Body.Close()
		query := location.Query()
		return Answer{State: query.Get("state"), Code: query.Get("code"), Issuer: query.Get("iss"), Error: query.Get("error")}
	}
	start := func(again bool) (*http.Response, Attempt) {
		t.Helper()
		address, attempt, err := s.BeginSignIn(t.Context(), "", "", again)
		if err != nil {
			t.Fatal(err)
		}
		return request(http.MethodGet, address, nil), attempt
	}
	finish := func(page *http.Response, attempt Attempt) SignedIn {
		t.Helper()
		person, err := s.FinishSignIn(t.Context(), answer(page), attempt)
		if err != nil {
			t.Fatal(err)
		}
		return person
	}
	page, attempt := start(false)
	page = request(http.MethodPost, form(t, page), jane)
	first := finish(request(http.MethodPost, form(t, page), url.Values{"otp": {code()}}), attempt)
	time.Sleep(1100 * time.Millisecond)

	page, attempt = start(false)
	if known := finish(page, attempt); !known.At.Equal(first.At) {
		t.Errorf("without a question the sign-in is from %s, want %s", known.At, first.At)
	}

	page, attempt = start(true)
	if page.StatusCode != http.StatusOK {
		t.Fatalf("%d, want the question for the password", page.StatusCode)
	}
	page = request(http.MethodPost, form(t, page), jane)
	if page.StatusCode != http.StatusOK {
		t.Fatalf("after the password: %d, want the question for the code", page.StatusCode)
	}
	if again := finish(request(http.MethodPost, form(t, page), url.Values{"otp": {code()}}), attempt); !again.At.After(first.At) || again.UserID != first.UserID {
		t.Errorf("after the questions the sign-in is from %s, want later than %s", again.At, first.At)
	}
}
