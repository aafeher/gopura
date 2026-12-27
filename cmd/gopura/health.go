package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Longer than the portal itself waits for the database, so that its answer arrives.
const healthTimeout = 4 * time.Second

// checkHealth asks the portal that listens on the internal address whether it is ready.
// The image has neither a shell nor an HTTP client, so the program checks itself.
func checkHealth(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	client := http.Client{Transport: &http.Transport{
		// An address without a host, such as ":8081", means this computer here. The variables for a proxy have no effect.
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", address)
		},
		DisableKeepAlives: true,
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://gopura/health/ready", nil)
	if err != nil {
		return fmt.Errorf("ask the portal: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("ask the portal: %w", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("the portal is not ready, see its log")
	}
	return nil
}
