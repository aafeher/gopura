package storetest

import (
	"bytes"
	"io"
	"net"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/aafeher/gopura/internal/config"
)

// Proxy stands between a test and the database. It can stop forwarding while all connections stay open,
// like a server that hangs or a network that loses packets.
type Proxy struct {
	// Database is the same database, reached through the proxy.
	Database config.Database

	hanging atomic.Bool
	trigger []byte
}

// NewProxy starts a proxy. It hangs as soon as a client sends the trigger, if that is not empty.
func NewProxy(t *testing.T, db config.Database, trigger string) *Proxy {
	t.Helper()
	address, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	server := address.Host
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address.Host = listener.Addr().String()
	p := &Proxy{Database: config.Database{URL: address.String(), Password: db.Password}, trigger: []byte(trigger)}

	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			upstream, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", server)
			if err != nil {
				_ = client.Close()
				continue
			}
			go p.forward(upstream, client, p.trigger)
			go p.forward(client, upstream, nil)
		}
	}()
	return p
}

// Hang stops forwarding, for open and for new connections.
func (p *Proxy) Hang() { p.hanging.Store(true) }

func (p *Proxy) forward(to io.WriteCloser, from io.Reader, trigger []byte) {
	buffer := make([]byte, 32<<10)
	for {
		n, err := from.Read(buffer)
		if len(trigger) > 0 && bytes.Contains(buffer[:n], trigger) {
			p.Hang()
		}
		if p.hanging.Load() {
			return // Both connections stay open.
		}
		if _, writeErr := to.Write(buffer[:n]); err != nil || writeErr != nil {
			_ = to.Close()
			return
		}
	}
}
