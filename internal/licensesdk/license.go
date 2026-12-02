// Package licensesdk provides local authorization for this self-hosted fork.
//
// Upstream go-emby verifies a license lease against a remote authorization
// server (https://tl.macacaaca.top) every 12 hours and blocks all traffic
// with HTTP 402 when verification fails. This fork removes that dependency:
// authorization is decided locally and is always granted, so the media
// server keeps working regardless of any external service.
package licensesdk

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"
)

// Retained for source compatibility with upstream. They no longer influence
// authorization decisions.
const DefaultServer = "https://tl.macacaaca.top"
const RefreshInterval = 12 * time.Hour
const MaxLeaseSeconds = 43260

// localMode is the authorization mode reported by Status and /license/status.
const localMode = "local"

type Client struct {
	OnError func(string)
	mu      sync.RWMutex
	// Retained for source compatibility with upstream tests and tooling.
	http   *http.Client
	url    string
	code   string
	device string
	until  time.Time
	reason string
	mode   string
}

// NewFromEnv returns a client that authorizes locally. It never fails and
// performs no network or machine-id checks.
func NewFromEnv() (*Client, error) {
	return &Client{mode: localMode}, nil
}

// Refresh is a no-op: local authorization has nothing to renew.
func (c *Client) Refresh(ctx context.Context) {}

// Status always reports a valid local authorization.
func (c *Client) Status() (bool, string, string) {
	return true, localMode, ""
}

// Run logs the local authorization state once and blocks until ctx ends.
func (c *Client) Run(ctx context.Context) {
	log.Printf("license: valid=true mode=%s reason= (local authorization, no network verification)", localMode)
	<-ctx.Done()
}

// Middleware serves /license/status and passes every other request through.
func (c *Client) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/license/status" {
			valid, mode, reason := c.Status()
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			json.NewEncoder(w).Encode(map[string]any{"valid": valid, "mode": mode, "reason": reason})
			return
		}
		next.ServeHTTP(w, r)
	})
}
