package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/secret"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/internal/store/storetest"
)

var began = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)

// fakeEngine does what the tests ask for. The real one is tested in internal/keycloak.
type fakeEngine struct {
	mu        sync.Mutex
	failure   error // Of everything.
	signIn    error
	renewals  []string
	ended     []string
	sessionID string
	limits    int // How many calls had to end in time.
}

// limited counts the calls that end by themselves if the engine never answers.
func (e *fakeEngine) limited(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if end, ok := ctx.Deadline(); ok && time.Until(end) <= engineTimeout {
		e.limits++
	}
}

func (e *fakeEngine) BeginSignIn(ctx context.Context, language string, task keycloak.Task, again bool) (string, keycloak.Attempt, error) {
	e.limited(ctx)
	page := "https://gopura.test/sign-in-page" + language + string(task)
	if again {
		page += "again"
	}
	return page, keycloak.Attempt{State: "right", Nonce: "nonce-secret", Verifier: "verifier-secret", Task: task, Again: again}, e.failure
}

func (e *fakeEngine) FinishSignIn(ctx context.Context, answer keycloak.Answer, attempt keycloak.Attempt) (keycloak.SignedIn, error) {
	e.limited(ctx)
	if attempt.State == "" || answer.State != attempt.State {
		return keycloak.SignedIn{}, keycloak.ErrStaleAnswer
	}
	if attempt.Verifier != "verifier-secret" || attempt.Nonce != "nonce-secret" || answer.Code != "code" || answer.Issuer != "issuer" {
		return keycloak.SignedIn{}, errors.New("not what the engine and the browser sent")
	}
	return keycloak.SignedIn{
		UserID: "engine-jane", Username: "jane", DisplayName: "Jane Doe", SessionID: e.sessionID, RefreshToken: config.NewSecret("refresh-secret-0"), At: began,
		Outcome: keycloak.Outcome(answer.TaskStatus),
	}, errors.Join(e.failure, e.signIn)
}

func (e *fakeEngine) RenewSession(ctx context.Context, token string) (string, error) {
	e.limited(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.renewals = append(e.renewals, token)
	return "refresh-secret-" + strconv.Itoa(len(e.renewals)), e.failure
}

func (e *fakeEngine) EndSession(ctx context.Context, token string) error {
	e.limited(ctx)
	e.ended = append(e.ended, token)
	return e.failure
}

func (e *fakeEngine) EndedSession(ctx context.Context, message string) (string, error) {
	e.limited(ctx)
	if id, ok := strings.CutPrefix(message, "signed:"); ok {
		return id, nil
	}
	return "", errors.New("not signed")
}

// portal is the API with a real database, a clock of its own and one browser.
type portal struct {
	*testing.T
	db       storetest.Database
	store    *store.Store
	engine   *fakeEngine
	sessions *Sessions
	people   *People
	accounts *fakeAccounts
	handler  http.Handler
	now      time.Time
	log      bytes.Buffer
	secrets  *fakeSecrets
	cookies  map[string]string
}

func newPortal(t *testing.T) *portal {
	t.Helper()
	p := &portal{T: t, db: storetest.New(t), engine: &fakeEngine{sessionID: "engine-1"}, now: began, cookies: map[string]string{}}
	if err := store.Migrate(t.Context(), p.db.Owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	var err error
	if p.store, err = store.Open(t.Context(), p.db.App); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.store.Close)
	p.withKey("a")
	return p
}

// withKey starts the portal with this key.
func (p *portal) withKey(digit string) {
	p.Helper()
	box, err := secret.NewBox(strings.Repeat(digit, 64))
	if err != nil {
		p.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&p.log, nil))
	p.sessions = NewSessions(logger, p.store, p.engine, box)
	p.sessions.now = func() time.Time { return p.now }
	p.accounts = &fakeAccounts{accounts: map[string]string{}}
	p.people = NewPeople(logger, p.store, p.accounts, true, time.FixedZone("ahead", 2*60*60))
	p.people.now = p.sessions.now
	p.secrets = &fakeSecrets{}
	applications := NewApplications(logger, p.store, p.secrets, "hu", time.UTC)
	applications.now = p.sessions.now
	requests := NewAccess(p.store, time.FixedZone("ahead", 2*60*60))
	requests.now = p.sessions.now
	p.handler = New(logger, p.sessions, p.people, applications, requests, NewLog(p.store, time.FixedZone("ahead", 2*60*60)), nil)
}

func (p *portal) send(method, path, body string, header ...string) *httptest.ResponseRecorder {
	p.Helper()
	for name, value := range p.cookies {
		header = append(header, "Cookie", name+"="+value)
	}
	request := httptest.NewRequestWithContext(p.Context(), method, "/api/v1"+path, strings.NewReader(body))
	for i := 0; i < len(header); i += 2 {
		request.Header.Add(header[i], header[i+1])
	}
	response := httptest.NewRecorder()
	p.handler.ServeHTTP(response, request)
	for _, c := range response.Result().Cookies() {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || !strings.HasPrefix(c.Name, "__Host-") {
			p.Errorf("weak cookie: %s", c.Raw)
		}
		if p.cookies[c.Name] = c.Value; c.MaxAge < 0 {
			delete(p.cookies, c.Name)
		}
	}
	return response
}

const goodAnswer = "/sign-in/callback?state=right&code=code&iss=issuer&session_state=x&new_in_a_later_release=y"

func (p *portal) wantRedirect(response *httptest.ResponseRecorder, location string) {
	p.Helper()
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != location {
		p.Errorf("answer = %d to %q, want 303 to %q; %s", response.Code, response.Header().Get("Location"), location, response.Body)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		p.Errorf("Cache-Control = %q", got)
	}
}

func (p *portal) signIn() {
	p.Helper()
	p.wantRedirect(p.send(http.MethodGet, "/sign-in", ""), "https://gopura.test/sign-in-page")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/")
}

func (p *portal) wantSignedIn(when string, want bool) {
	p.Helper()
	response := p.send(http.MethodGet, "/session", "")
	if want && (response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Jane Doe")) {
		p.Errorf("%s: %d %s, want Jane Doe", when, response.Code, response.Body)
	}
	if !want {
		wantProblem(p.T, response, 401, codeSessionMissing)
	}
}

func TestAnAnswerWithoutItsQuestionSignsNobodyIn(t *testing.T) {
	p := newPortal(t)
	begin := func() string {
		p.send(http.MethodGet, "/sign-in", "")
		return p.cookies[attemptCookie]
	}
	for name, prepare := range map[string]func(){
		"another browser": func() { begin(); clear(p.cookies) },
		"a changed cookie": func() {
			value := []byte(begin())
			value[20] ^= 1
			p.cookies[attemptCookie] = string(value)
		},
		"no text of ours": func() { p.cookies[attemptCookie] = "!" },
		"a cookie of the sessions": func() {
			hash := hashOf("x")
			p.cookies[attemptCookie] = hex.EncodeToString(p.sessions.box.Seal([]byte(`{"State":"right"}`), tokensOf(hash)))
		},
		"too late": func() { begin(); p.now = p.now.Add(attemptLifetime) },
	} {
		p.now = began
		prepare()
		p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/sign-in-failed?reason=expired")
		if p.cookies[sessionCookie] != "" {
			t.Errorf("%s: signed in", name)
		}
		clear(p.cookies)
	}
	p.now = began
	begin()
	otherAnswer := strings.Replace(goodAnswer, "state=right", "state=wrong", 1)
	p.wantRedirect(p.send(http.MethodGet, otherAnswer, ""), "/api/v1/sign-in?language=")
	if p.cookies[sessionCookie] != "" {
		t.Error("the answer of another tab signed in")
	}
	// The question of this browser is still open.
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/")
	p.wantSignedIn("after the right answer", true)
}

func TestAFailedSignIn(t *testing.T) {
	p := newPortal(t)
	p.engine.failure = errors.New("no answer")
	p.wantRedirect(p.send(http.MethodGet, "/sign-in", ""), "/sign-in-failed?reason=unavailable")
	p.engine.failure = nil
	p.send(http.MethodGet, "/sign-in", "")
	p.engine.signIn = errors.New("the reason")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/sign-in-failed?reason=failed")
	p.wantSignedIn("after a failure", false)
	if !strings.Contains(p.log.String(), "the reason") {
		t.Errorf("log = %s, want the reason", p.log.String())
	}
}

func TestSignInAndOut(t *testing.T) {
	p := newPortal(t)
	p.cookies[sessionCookie] = "guessed"
	p.wantSignedIn("with a guessed cookie", false)
	p.signIn()
	p.wantSignedIn("after the sign-in", true)
	id := p.cookies[sessionCookie]
	if len(id) != 43 || p.cookies[attemptCookie] != "" {
		t.Errorf("cookies = %v", p.cookies)
	}
	// The back button.
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/")

	p.wantProblemFrom("https://other.test", 403)
	p.wantSignedIn("after a foreign request", true)

	// The database and the log know neither the ID nor the token.
	var row string
	var tokens, hash []byte
	if err := storetest.Connect(t, p.db.App).QueryRow(t.Context(),
		"select session::text, tokens_encrypted, token_hash from session").Scan(&row, &tokens, &hash); err != nil {
		t.Fatal(err)
	}
	response := p.send(http.MethodDelete, "/session", "")
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"everywhere":true}` || p.cookies[sessionCookie] != "" {
		t.Errorf("sign-out = %d %s, cookies %v", response.Code, response.Body, p.cookies)
	}
	if len(p.engine.ended) != 1 || p.engine.ended[0] != "refresh-secret-0" {
		t.Errorf("the engine ended %v", p.engine.ended)
	}
	p.cookies[sessionCookie] = id
	p.wantSignedIn("with the old cookie", false)
	for _, hidden := range []string{id[:16], "secret"} {
		if strings.Contains(row+string(tokens)+string(hash)+p.log.String(), hidden) {
			t.Errorf("%q is in the database or in the log", hidden)
		}
	}
}

func (p *portal) wantProblemFrom(origin string, status int) {
	p.Helper()
	if response := p.send(http.MethodDelete, "/session", "", "Origin", origin); response.Code != status {
		p.Errorf("sign-out from %s = %d, want %d", origin, response.Code, status)
	}
}

func TestSignOutWithoutTheEngine(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	id := p.cookies[sessionCookie]
	p.engine.failure = errors.New("no answer")
	if response := p.send(http.MethodDelete, "/session", ""); response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"everywhere":false}` {
		t.Errorf("sign-out = %d %s", response.Code, response.Body)
	}
	p.cookies[sessionCookie] = id
	p.wantSignedIn("after the sign-out", false)
}

func TestANewSignInEndsTheEarlierSession(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	earlier := p.cookies[sessionCookie]
	p.signIn()
	p.wantSignedIn("after the second sign-in", true)
	if p.cookies[sessionCookie] == earlier {
		t.Error("the ID is the same")
	}
	p.cookies[sessionCookie] = earlier
	p.wantSignedIn("with the earlier cookie", false)
}

func TestASessionHasItsLimits(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.now = began.Add(keycloak.SessionIdle)
	p.wantSignedIn("after the idle time", false)

	p.now = began
	p.signIn()
	for p.now.Before(began.Add(keycloak.SessionLifetime - 20*time.Minute)) {
		p.now = p.now.Add(20 * time.Minute)
		p.wantSignedIn("in use", true)
	}
	p.now = began.Add(keycloak.SessionLifetime)
	p.wantSignedIn("after the whole lifetime", false)
}

func TestASessionInUseIsRenewed(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.now = began.Add(renewalPause - time.Second)
	p.wantSignedIn("before the pause is over", true)
	if len(p.engine.renewals) != 0 {
		t.Errorf("renewed %d times, want 0", len(p.engine.renewals))
	}
	p.now = began.Add(renewalPause)
	var wait sync.WaitGroup
	for range 10 {
		wait.Go(func() {
			if found, err := p.sessions.find(t.Context(), p.cookies[sessionCookie]); found == nil || err != nil {
				t.Errorf("find() = %v, %v", found, err)
			}
		})
	}
	wait.Wait()
	p.now = p.now.Add(renewalPause)
	p.wantSignedIn("later", true)
	if got := strings.Join(p.engine.renewals, " "); got != "refresh-secret-0 refresh-secret-1" {
		t.Errorf("renewed with %q, want each token once", got)
	}
}

func TestTheEngineDecidesWhetherASessionIsOver(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.engine.failure = errors.New("no answer")
	p.now = p.now.Add(renewalPause)
	p.wantSignedIn("without an answer", true)
	p.engine.failure = keycloak.ErrSessionOver
	p.wantSignedIn("before the next question", true)
	p.now = p.now.Add(renewalPause)
	p.wantSignedIn("after the end in the engine", false)
	p.engine.failure = nil
	p.wantSignedIn("again", false)
}

func TestTheEngineSaysThatASessionHasEnded(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	form := []string{"Content-Type", "application/x-www-form-urlencoded"}
	for name, body := range map[string]string{"not signed": "logout_token=engine-1", "nothing": "other=x", "no form": "%zz", "empty": ""} {
		if response := p.send(http.MethodPost, "/sign-in/ended", body, form...); response.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, response.Code, response.Body)
		}
	}
	signed := func(id string) {
		t.Helper()
		if response := p.send(http.MethodPost, "/sign-in/ended", url.Values{"logout_token": {"signed:" + id}}.Encode(), form...); response.Code != http.StatusNoContent {
			t.Errorf("answer = %d %s, want 204", response.Code, response.Body)
		}
	}
	signed("engine-2")
	p.wantSignedIn("after the end of another session", true)
	signed("engine-1")
	p.wantSignedIn("after the end", false)
	signed("engine-1")
}

func TestAFailureOfTheDatabaseLeadsToAPage(t *testing.T) {
	p := newPortal(t)
	p.send(http.MethodGet, "/sign-in", "")
	p.engine.sessionID = "" // The database refuses it.
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/sign-in-failed?reason=failed")
	if p.cookies[sessionCookie] != "" {
		t.Error("signed in")
	}
}

func TestTheSignInPageLearnsTheLanguage(t *testing.T) {
	p := newPortal(t)
	if got := p.send(http.MethodGet, "/sign-in?language=hu%26prompt%3Dnone", ""); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("something else than a language: %d", got.Code)
	}
	p.wantRedirect(p.send(http.MethodGet, "/sign-in?language=hu", ""), "https://gopura.test/sign-in-pagehu")
	p.wantRedirect(p.send(http.MethodGet, strings.Replace(goodAnswer, "state=right", "state=wrong", 1), ""), "/api/v1/sign-in?language=hu")
}

func TestSomebodyCanSignInAgain(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	earlier := p.cookies[sessionCookie]
	p.wantRedirect(p.send(http.MethodGet, "/sign-in?again=true", ""), "https://gopura.test/sign-in-pageagain")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/")
	p.wantSignedIn("after the second time", true)
	if p.cookies[sessionCookie] == earlier {
		t.Error("the session is still the earlier one")
	}
	// Another tab was faster. The earlier session is still there, but it is not what was asked for.
	p.send(http.MethodGet, "/sign-in?again=true&language=hu", "")
	other := strings.Replace(goodAnswer, "state=right", "state=wrong", 1)
	p.wantRedirect(p.send(http.MethodGet, other, ""), "/api/v1/sign-in?again=true&language=hu")
	p.engine.signIn = errors.New("no")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/sign-in-failed?reason=failed&again=true")
	p.engine.signIn = nil
	p.cookies = map[string]string{}
	p.send(http.MethodGet, "/sign-in?again=true&language=hu", "")
	p.wantRedirect(p.send(http.MethodGet, other, ""), "/api/v1/sign-in?again=true&language=hu")
}

func TestATaskLeadsBackToTheSettings(t *testing.T) {
	p := newPortal(t)
	if got := p.send(http.MethodGet, "/sign-in?task=delete_account", ""); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown task: %d", got.Code)
	}
	p.signIn()
	for outcome, want := range map[string]string{
		"done":      "/settings?outcome=done&task=passkey#security",
		"failed":    "/settings?outcome=failed&task=passkey#security",
		"cancelled": "/settings#security",
	} {
		earlier := p.cookies[sessionCookie]
		p.wantRedirect(p.send(http.MethodGet, "/sign-in?task=passkey", ""), "https://gopura.test/sign-in-pagepasskey")
		p.wantRedirect(p.send(http.MethodGet, goodAnswer+"&kc_action_status="+outcome, ""), want)
		p.wantSignedIn(outcome, true)
		if p.cookies[sessionCookie] == earlier {
			t.Errorf("%s: the session is still the earlier one", outcome)
		}
	}
	// The task of another tab, or the same answer twice: the portal cannot know how it ended.
	p.send(http.MethodGet, "/sign-in?task=passkey", "")
	p.wantRedirect(p.send(http.MethodGet, strings.Replace(goodAnswer, "state=right", "state=earlier", 1)+"&kc_action_status=done", ""),
		"/settings?outcome=unknown&task=passkey#security")
	// The engine has the new password, but the portal gets no token.
	p.engine.signIn = errors.New("lost")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer+"&kc_action_status=done", ""), "/settings?outcome=unknown&task=passkey#security")
	p.engine.signIn, p.engine.failure = nil, errors.New("down")
	p.wantRedirect(p.send(http.MethodGet, "/sign-in?task=password", ""), "/settings?outcome=failed&task=password#security")
	p.engine.failure = nil
	p.wantSignedIn("after the failures", true)
	// Without a task the address cannot claim one.
	p.wantRedirect(p.send(http.MethodGet, "/sign-in", ""), "https://gopura.test/sign-in-page")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer+"&kc_action_status=done", ""), "/")

	// Two tabs: the task is not lost.
	p.cookies = map[string]string{}
	p.send(http.MethodGet, "/sign-in?task=password&language=hu", "")
	p.wantRedirect(p.send(http.MethodGet, strings.Replace(goodAnswer, "state=right", "state=wrong", 1), ""), "/api/v1/sign-in?language=hu&task=password")
}

func TestNobodyWaitsLongForTheEngine(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.now = p.now.Add(renewalPause)
	p.wantSignedIn("after the pause", true)
	p.send(http.MethodPost, "/sign-in/ended", "logout_token=x", "Content-Type", "application/x-www-form-urlencoded")
	p.send(http.MethodDelete, "/session", "")
	if p.engine.limits != 5 {
		t.Errorf("%d of 5 calls have a limit", p.engine.limits)
	}
}

func TestANewKeyEndsAllSessions(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.withKey("b")
	p.now = p.now.Add(renewalPause)
	p.wantSignedIn("with another key", false)
	if len(p.engine.renewals) != 0 || !strings.Contains(p.log.String(), "change of the key") {
		t.Errorf("renewals = %v, log = %s", p.engine.renewals, p.log.String())
	}
}

func TestCleaningStopsWithThePortal(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.now = p.now.Add(keycloak.SessionIdle)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { p.sessions.Clean(ctx); close(done) }()
	db := storetest.Connect(t, p.db.App)
	for left := 1; left > 0; time.Sleep(10 * time.Millisecond) {
		if err := db.QueryRow(t.Context(), "select count(*) from session where tokens_encrypted is not null").Scan(&left); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	<-done
}

func TestTheRoleOfThePersonCounts(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	for _, statement := range []string{"", "insert into portal_role (person_id, role) select id, 'administrator' from person"} {
		if _, err := storetest.Connect(t, p.db.App).Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
		// The next request already.
		current, err := p.sessions.find(t.Context(), p.cookies["__Host-gopura-session"])
		if err != nil || current == nil || current.administrator != (statement != "") {
			t.Errorf("after %q: %+v, %v", statement, current, err)
		}
	}
}

func TestSettingsOfThePerson(t *testing.T) {
	p := newPortal(t)
	const path = "/session/settings"
	personID := "0194d3a0-0000-7000-8000-000000000000"
	change := func(settings string) *httptest.ResponseRecorder {
		return p.send(http.MethodPatch, path, fmt.Sprintf(`{"personId":%q,%s}`, personID, settings), "Content-Type", "application/json")
	}
	wantProblem(t, change(`"theme":"dark"`), 401, codeSessionMissing)
	p.signIn()
	// The page still shows somebody else.
	wantProblem(t, change(`"theme":"dark"`), 409, codeOtherPerson)
	var session CurrentSession
	if err := json.Unmarshal(p.send(http.MethodGet, "/session", "").Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	personID = session.PersonID
	for _, body := range []string{
		`"theme":"pink"`, `"language":"Hungarian!"`, `"language":""`, `"administrator":true`,
	} {
		wantProblem(t, change(body), 422, codeInvalid)
	}
	if got := p.send(http.MethodGet, "/session", "").Body.String(); strings.Contains(got, "theme") || strings.Contains(got, "language") {
		t.Errorf("before a choice: %s", got)
	}
	for _, body := range []string{`"theme":"dark"`, `"language":"hu"`} {
		if response := change(body); response.Code != http.StatusNoContent {
			t.Errorf("%s: %d %s", body, response.Code, response.Body)
		}
	}
	got := p.send(http.MethodGet, "/session", "").Body.String()
	if !strings.Contains(got, `"language":"hu"`) || !strings.Contains(got, `"theme":"dark"`) {
		t.Errorf("afterwards: %s", got)
	}
}
