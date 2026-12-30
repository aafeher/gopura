// The example application signs people in through Gopura, and shows the roles that they have here. Whoever has none does not
// get in. README.md says how to connect it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type config struct {
	// issuer, clientID and secret are the values that Gopura shows for this application.
	issuer, clientID, secret string
	// url is the address of this application in the browser, without anything behind the name.
	url    string
	listen string
	// session says after which time the roles are asked for again. Whoever has lost their access stays for as long at most.
	session time.Duration
}

func main() {
	if err := run(); err != nil {
		slog.Error("the example application ends", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := settings(os.Getenv)
	if err != nil {
		return err
	}
	a, err := newApp(ctx, cfg)
	if err != nil {
		return err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.listen)
	if err != nil {
		return err
	}
	slog.Info("the example application is ready", "address", cfg.url)
	server := &http.Server{Handler: a.handler(), ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func settings(env func(string) string) (config, error) {
	cfg := config{
		issuer: env("APP_ISSUER"), clientID: env("APP_CLIENT_ID"), url: strings.TrimSuffix(env("APP_URL"), "/"),
		listen: env("APP_LISTEN"), session: 5 * time.Minute,
	}
	for name, value := range map[string]string{
		"APP_ISSUER": cfg.issuer, "APP_CLIENT_ID": cfg.clientID, "APP_CLIENT_SECRET_FILE": env("APP_CLIENT_SECRET_FILE"), "APP_URL": cfg.url,
	} {
		if value == "" {
			return config{}, fmt.Errorf("%s is missing", name)
		}
	}
	own, err := url.Parse(cfg.url)
	// Whatever else the address has, is missing in this comparison.
	if err != nil || own.Host == "" || own.Scheme+"://"+own.Host != cfg.url {
		return config{}, errors.New("APP_URL must be an address without anything behind the name, such as https://app.example.org")
	}
	if own.Scheme != "https" && (own.Scheme != "http" || own.Hostname() != "localhost") {
		return config{}, errors.New("APP_URL must begin with https://, except for localhost")
	}
	if cfg.listen == "" {
		cfg.listen = "127.0.0.1:9000"
	}
	if text := env("APP_SESSION"); text != "" {
		if cfg.session, err = time.ParseDuration(text); err != nil || cfg.session <= 0 {
			return config{}, errors.New("APP_SESSION must be a duration such as 5m")
		}
	}
	// From a file, because the variables of a program are easier to see for others.
	secret, err := os.ReadFile(env("APP_CLIENT_SECRET_FILE"))
	if err != nil {
		return config{}, fmt.Errorf("read the client secret: %w", err)
	}
	if cfg.secret = strings.TrimSpace(string(secret)); cfg.secret == "" {
		return config{}, errors.New("the file with the client secret is empty")
	}
	return cfg, nil
}
