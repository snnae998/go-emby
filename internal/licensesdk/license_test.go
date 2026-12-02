package licensesdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAlwaysValid(t *testing.T) {
	c, err := NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if ok, mode, reason := c.Status(); !ok || mode != localMode || reason != "" {
		t.Fatalf("expected always valid, got ok=%v mode=%q reason=%q", ok, mode, reason)
	}
	// Refresh must be a no-op and never revoke authorization.
	c.Refresh(context.Background())
	if ok, _, _ := c.Status(); !ok {
		t.Fatal("refresh revoked authorization")
	}
}

func TestMiddlewarePassesEverything(t *testing.T) {
	c := &Client{}
	h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, path := range []string{"/Items", "/health", "/emby/Items", "/web/index.html"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 204 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/license/status", nil))
	if w.Code != 200 {
		t.Fatalf("status endpoint: %d", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["valid"] != true || body["mode"] != localMode {
		t.Fatalf("unexpected status body: %#v", body)
	}
}

func TestRunReturnsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		(&Client{}).Run(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
