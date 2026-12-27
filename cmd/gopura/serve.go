package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/api"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store"
)

// Docker kills a container 10 seconds after asking it to stop.
const defaultStopTimeout = 8 * time.Second

// publicHandler answers what the proxy forwards.
func publicHandler(logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", api.New(logger))
	return mux
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	// A stop request while starting is handled by run.
	starting := context.WithoutCancel(ctx)
	db, err := store.Open(starting, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := listen(starting, cfg, logger, publicHandler(logger), db.Ping)
	if err != nil {
		return err
	}
	return s.run(ctx)
}

// servers are the public and the internal HTTP server. The internal one answers health checks and has an address of
// its own, so that no mistake in the proxy can make it reachable from outside.
type servers struct {
	logger           *slog.Logger
	health           *api.Health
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
	internal := s.newServer(s.health.Handler())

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
