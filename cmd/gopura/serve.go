package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/aafeher/gopura/internal/api"
	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/health"
	"github.com/aafeher/gopura/internal/jobs"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/secret"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/internal/ui"
	"github.com/aafeher/gopura/web"
)

// Docker kills a container 10 seconds after asking it to stop.
const defaultStopTimeout = 8 * time.Second

// publicHandler answers what the proxy forwards.
func publicHandler(logger *slog.Logger, api http.Handler, files fs.FS, language string) (http.Handler, error) {
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	// Otherwise the page would answer 200, and a monitor with the wrong address would always see a healthy portal.
	mux.Handle("/health/", http.NotFoundHandler())
	mux.Handle("/metrics", http.NotFoundHandler())
	pages, err := ui.New(files, language)
	switch {
	case errors.Is(err, ui.ErrNotBuilt):
		// The API works without it, and so do the Go tests in a fresh clone.
		logger.Warn(err.Error())
	case err != nil:
		return nil, err
	default:
		mux.Handle("/", pages)
	}
	return ui.Secure(mux), nil
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	// A stop request while starting is handled by run.
	starting := context.WithoutCancel(ctx)
	db, err := store.Open(starting, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	engine, err := keycloak.New(cfg.Keycloak, cfg.URL, cfg.Mail, cfg.Language, logger)
	if err != nil {
		return err
	}
	box, err := secret.NewBox(cfg.Keycloak.Key.Reveal())
	if err != nil {
		return err
	}
	signer, err := audit.NewSigner(cfg.Keycloak.Key.Reveal())
	if err != nil {
		return err
	}
	sender, err := mail.New(cfg.Mail, cfg.URL, cfg.Language)
	if err != nil {
		return err
	}
	sessions := api.NewSessions(logger, db, engine, box)
	checker, err := newChecker(cfg, db, engine, sender)
	if err != nil {
		return err
	}
	routes := api.New(logger, sessions, api.NewPeople(logger, db, engine, cfg.Mail.Host != "", cfg.TimeZone),
		api.NewApplications(logger, db, engine, cfg.Language, cfg.TimeZone), api.NewAccess(db, cfg.TimeZone), api.NewLog(db, cfg.TimeZone), api.NewStatus(*checker))
	public, err := publicHandler(logger, routes, web.Files(), cfg.Language)
	if err != nil {
		return err
	}
	s, err := listen(starting, cfg, logger, public, db.Ping)
	if err != nil {
		return err
	}
	s.metrics = health.NewMetrics(*checker, version())
	// In the background: without the sign-in engine the open sessions still work.
	working, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() {
		setUp(working, logger, s.health, func(ctx context.Context) error {
			err := engine.EnsureRealm(ctx)
			if err == nil {
				logger.Info("the sign-in engine is ready")
			}
			return err
		}, func(ctx context.Context) error {
			return ensureAdministrator(ctx, cfg.Administrator, db, engine, logger)
		}, time.Second)
		// A newer portal may want other settings, and somebody may have changed them in the engine by hand.
		setUpSignIn(working, logger, "the applications could not be checked.", db.CheckApplications, time.Second)
	})
	background.Go(func() { sessions.Clean(working) })
	defer func() {
		cancel()
		background.Wait()
	}()
	wait, err := jobs.Start(working, logger, db, engine, sender, signer, cfg.TimeZone)
	if err != nil {
		s.close()
		return err
	}
	background.Go(wait)
	return s.run(ctx)
}

// setUp makes the realm and the first administrator. Only then the portal is healthy: at the first start nobody else can
// sign in.
func setUp(ctx context.Context, logger *slog.Logger, health *api.Health, realm, administrator func(context.Context) error, pause time.Duration) {
	setUpSignIn(ctx, logger, "the sign-in engine is not ready, nobody can sign in.", realm, pause)
	setUpSignIn(ctx, logger, "the first administrator could not be made.", administrator, pause)
	if ctx.Err() == nil {
		health.SetUp()
	}
}

// Short, because nobody can sign in until then.
const longestPause = 10 * time.Second

// setUpSignIn repeats a step until it succeeds or the context ends. The pauses get longer. The log says what a failure
// means, and names a reason only when it changes, not at every attempt.
func setUpSignIn(ctx context.Context, logger *slog.Logger, failure string, ensure func(context.Context) error, pause time.Duration) {
	reason := ""
	for {
		err := ensure(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			return
		}
		if err.Error() != reason {
			reason = err.Error()
			logger.Warn(failure+" Trying again.", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(2*pause, longestPause)
	}
}

// servers are the public and the internal HTTP server. The internal one answers health checks and metrics, and has an address of
// its own, so that no mistake in the proxy can make it reachable from outside.
type servers struct {
	logger           *slog.Logger
	health           *api.Health
	metrics          http.Handler
	public, internal net.Listener
	publicHandler    http.Handler
	stopTimeout      time.Duration
}

// listen opens both addresses, so that a wrong one is noticed before anything is served.
func listen(
	ctx context.Context, cfg config.Config, logger *slog.Logger, handler http.Handler, ready func(context.Context) error,
) (*servers, error) {
	var lc net.ListenConfig
	public, err := lc.Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return nil, fmt.Errorf("open the public address: %w", err)
	}
	internal, err := lc.Listen(ctx, "tcp", cfg.InternalListen)
	if err != nil {
		_ = public.Close()
		return nil, fmt.Errorf("open the internal address: %w", err)
	}
	return &servers{
		logger:        logger,
		health:        api.NewHealth(logger, ready),
		public:        public,
		internal:      internal,
		publicHandler: handler,
		stopTimeout:   defaultStopTimeout,
	}, nil
}

func (s *servers) close() {
	_ = s.public.Close()
	_ = s.internal.Close()
}

// run serves until the context ends or a server fails. Then it finishes the running requests.
func (s *servers) run(ctx context.Context) error {
	public := s.newServer(s.publicHandler)
	own := http.NewServeMux()
	own.Handle("/health/", s.health.Handler())
	if s.metrics != nil {
		own.Handle("GET /metrics", s.metrics)
	}
	internal := s.newServer(own)

	failed := make(chan error, 2)
	go func() { failed <- public.Serve(s.public) }()
	go func() { failed <- internal.Serve(s.internal) }()
	s.logger.Info("started", "version", version(),
		"address", s.public.Addr().String(), "internalAddress", s.internal.Addr().String())

	var failure error
	select {
	case <-ctx.Done():
	case err := <-failed:
		failure = fmt.Errorf("serve: %w", err)
	}

	s.logger.Info("stopping")
	s.health.Stop()
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.stopTimeout)
	defer cancel()
	// The internal server goes last, so that health checks are answered until the end.
	err := errors.Join(failure, stop(stopCtx, "public", public), stop(stopCtx, "internal", internal))
	if err == nil {
		s.logger.Info("stopped")
	}
	return err
}

// stop waits for running requests and aborts them when the context ends.
func stop(ctx context.Context, name string, server *http.Server) error {
	err := server.Shutdown(ctx)
	if err == nil {
		return nil
	}
	_ = server.Close()
	return fmt.Errorf("stop the %s server, running requests were aborted: %w", name, err)
}

func (s *servers) newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(s.logger.Handler(), slog.LevelWarn),
	}
}
