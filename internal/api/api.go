package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"runtime/debug"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/aafeher/gopura/internal/store"
)

const (
	basePath = "/api/v1"
	// Enough for every form. Nothing is uploaded.
	maxBodyBytes = 64 << 10
)

// permission says who may call an operation. The zero value is a mistake: it means that nobody thought about it.
type permission int

const (
	permissionMissing permission = iota
	// permissionPublic allows everyone, without signing in.
	permissionPublic
	// permissionSignedIn allows every person with a session.
	permissionSignedIn
	// permissionAuditor allows auditors and administrators. It is only for operations that change nothing.
	permissionAuditor
	// permissionAdministrator allows those who have this role in the portal.
	permissionAdministrator
)

// The key of the permission in the metadata of an operation.
const permissionKey = "permission"

// The same for two more properties of an operation.
const (
	pageKey      = "page"
	unlimitedKey = "unlimited"
)

// session is the person who sends a request.
type session struct {
	personID      string
	displayName   string
	administrator bool
	auditor       bool
	signedInAt    time.Time // When the person last proved who they are.
	settings      store.Settings
	hash          store.TokenHash
	tokens        []byte // Encrypted.
}

type (
	loggerKey  struct{}
	sessionKey struct{}
	busyKey    struct{}
)

// identify returns the session of a request, or nil if there is none.
type identify func(*http.Request) (*session, error)

type server struct {
	logger       *slog.Logger
	identify     identify
	sessions     *Sessions
	people       *People
	applications *Applications
	access       *Access
	log          *Log
	status       *Status
	limits       limits
	mux          *http.ServeMux
	huma         huma.API
}

// New returns the API. It answers everything below /api/.
func New(logger *slog.Logger, sessions *Sessions, people *People, applications *Applications, access *Access, log *Log, status *Status) http.Handler {
	s := newServer(logger, func(r *http.Request) (*session, error) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			return nil, nil //nolint:nilerr // The only error is that there is none.
		}
		return sessions.find(r.Context(), c.Value)
	})
	s.sessions, s.people, s.applications, s.access, s.log, s.status = sessions, people, applications, access, log, status
	s.registerAll()
	return s.handler()
}

// Description returns the OpenAPI description of all operations, as YAML.
func Description() ([]byte, error) {
	s := newServer(slog.New(slog.DiscardHandler), nil)
	s.registerAll()
	return s.huma.OpenAPI().YAML()
}

// registerAll adds every operation, so that the description contains what the program answers.
func (s *server) registerAll() {
	s.registerSession()
	s.registerSignIn()
	s.registerPeople()
	s.registerApplications()
	s.registerAccess()
	s.registerLog()
	s.registerStatus()
	s.registerDecisions()
	s.registerDeputies()
	s.registerReviews()
	s.registerDrift()
	s.registerTasks()
	s.registerReport()
}

func newServer(logger *slog.Logger, identify identify) *server {
	cfg := huma.DefaultConfig("Gopura", "1")
	// No pages for people: they would load files from another host. The description is a file in the repository.
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	// No links to schemas in the answers.
	cfg.CreateHooks = nil
	cfg.Formats = map[string]huma.Format{"application/json": huma.DefaultJSONFormat, "json": huma.DefaultJSONFormat}
	cfg.RejectUnknownQueryParameters = true

	s := &server{logger: logger, identify: identify, limits: newLimits(), mux: http.NewServeMux()}
	s.huma = humago.New(s.mux, cfg)
	s.huma.UseMiddleware(s.authorize)
	// Also for a known path with another method: the client is generated, so nobody needs a 405.
	s.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fail(codeNotFound).write(w) })
	return s
}

// operation describes one route of the API.
type operation struct {
	id         string
	method     string
	path       string // Below basePath.
	summary    string
	permission permission
	status     int   // Of a success, if it is not the usual one.
	foreign    bool  // Somebody else chooses the parameters.
	page       bool  // A person sees the answer, so it leads to a page itself if it is busy.
	unlimited  bool  // Works after any number of requests.
	errors     []int // Statuses of its own failures, besides those that every operation can have.
}

// register adds an operation. It panics without a permission, so that the program does not start.
func register[I, O any](s *server, op operation, handle func(context.Context, *I) (*O, error)) {
	if op.permission == permissionMissing {
		panic("api: the operation " + op.id + " declares no permission")
	}
	huma.Register(s.huma, huma.Operation{
		OperationID:        op.id,
		Method:             op.method,
		Path:               basePath + op.path,
		Summary:            op.summary,
		MaxBodyBytes:       maxBodyBytes,
		DefaultStatus:      op.status,
		SkipValidateParams: op.foreign,
		Errors:             failures(op, reflect.TypeFor[I]()),
		Metadata:           map[string]any{permissionKey: op.permission, pageKey: op.page, unlimitedKey: op.unlimited},
	}, func(ctx context.Context, input *I) (*O, error) {
		output, err := handle(ctx, input)
		if err == nil {
			return output, nil
		}
		if p, ok := errors.AsType[*Problem](err); ok && (p.Status < http.StatusInternalServerError || p.Status == http.StatusServiceUnavailable) {
			return nil, p
		}
		s.logger.Error("request failed", "operation", op.id, "error", err)
		return nil, fail(codeServerFailed)
	})
}

// failures lists the statuses that the description of an operation names besides success.
func failures(op operation, input reflect.Type) []int {
	statuses := append([]int{http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusInternalServerError}, op.errors...)
	if !op.page && !op.unlimited {
		statuses = append(statuses, http.StatusTooManyRequests)
	}
	if op.permission != permissionPublic {
		statuses = append(statuses, http.StatusUnauthorized)
	}
	if op.method != http.MethodGet || op.permission == permissionAuditor || op.permission == permissionAdministrator {
		statuses = append(statuses, http.StatusForbidden) // Another origin, or a missing role.
	}
	_, ours := input.FieldByName("Body")
	if _, raw := input.FieldByName("RawBody"); ours || raw {
		statuses = append(statuses,
			http.StatusRequestTimeout, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType)
	}
	return statuses
}

// authorize runs before the input is read. An operation without a known permission is refused.
func (s *server) authorize(ctx huma.Context, next func(huma.Context)) {
	needed, _ := ctx.Operation().Metadata[permissionKey].(permission)
	switch needed {
	case permissionPublic:
		s.limitVisitor(ctx, next)
	case permissionSignedIn, permissionAuditor, permissionAdministrator:
		request, w := humago.Unwrap(ctx)
		current, err := s.identify(request)
		if err != nil {
			s.logger.Error("read the session", "operation", ctx.Operation().OperationID, "error", err)
			fail(codeServerFailed).write(w)
			return
		}
		if current == nil {
			fail(codeSessionMissing).write(w)
			return
		}
		if !s.limitSession(ctx, current) {
			return
		}
		if needed == permissionAdministrator && !current.administrator || needed == permissionAuditor && !current.administrator && !current.auditor {
			fail(codeNotAllowed).write(w)
			return
		}
		next(huma.WithValue(ctx, sessionKey{}, current))
	default:
		_, w := humago.Unwrap(ctx)
		s.logger.Error("an operation has no permission", "operation", ctx.Operation().OperationID)
		fail(codeServerFailed).write(w)
	}
}

// handler puts around all operations what does not depend on them.
func (s *server) handler() http.Handler {
	protection := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		answer := &recorder{ResponseWriter: w}
		defer s.recover(answer, r)
		if err := protection.Check(r); err != nil {
			fail(codeForeignOrigin).write(answer)
			return
		}
		// Huma ignores what it cannot parse, and a list would come without its filter.
		if _, err := url.ParseQuery(r.URL.RawQuery); err != nil {
			fail(codeMalformed).write(answer)
			return
		}
		s.mux.ServeHTTP(answer, r.WithContext(context.WithValue(r.Context(), loggerKey{}, s.logger)))
	})
}

// recover answers a request whose handler panicked, and logs where.
func (s *server) recover(w *recorder, r *http.Request) {
	cause := recover()
	if cause == nil {
		return
	}
	if cause == http.ErrAbortHandler { //nolint:errorlint // The value of a panic is compared like net/http does it.
		panic(cause)
	}
	s.logger.Error("panic", "method", r.Method, "path", r.URL.Path, "cause", cause, "stack", string(debug.Stack()))
	if w.started {
		// Half of an answer must not look like a whole one.
		panic(http.ErrAbortHandler)
	}
	fail(codeServerFailed).write(w)
}

var _ interface{ Unwrap() http.ResponseWriter } = (*recorder)(nil)

// recorder remembers whether the answer has started.
type recorder struct {
	http.ResponseWriter
	started bool
}

func (w *recorder) WriteHeader(status int) {
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *recorder) Write(content []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(content)
}

// Unwrap is called by http.ResponseController. Without it Huma cannot limit the time for reading a request.
func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }
