package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// recorder is a Sleep that returns at once and keeps what it was asked.
type recorder struct{ waits []time.Duration }

func (r *recorder) sleep(_ context.Context, d time.Duration) error {
	r.waits = append(r.waits, d)
	return nil
}

func TestPostJSON(t *testing.T) {
	var got map[string]string
	var contentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	if err := (Client{}).PostJSON(context.Background(), server.URL, map[string]string{"text": "hello"}); err != nil {
		t.Fatal(err)
	}
	if got["text"] != "hello" {
		t.Errorf("payload = %v", got)
	}
	if contentType != "application/json" {
		t.Errorf("content type = %q", contentType)
	}
}

func TestPostJSONRetries(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		switch calls {
		case 1:
			w.Header().Set("Retry-After", "0.5")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	var rec recorder
	if err := (Client{Sleep: rec.sleep}).PostJSON(context.Background(), server.URL, struct{}{}); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Errorf("%d calls, want 3", calls)
	}
	// What the server asked for, then the default for a second attempt.
	want := []time.Duration{500 * time.Millisecond, 2 * time.Second}
	if len(rec.waits) != 2 || rec.waits[0] != want[0] || rec.waits[1] != want[1] {
		t.Errorf("waits = %v, want %v", rec.waits, want)
	}
}

func TestPostJSONGivesUp(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	var rec recorder
	err := Client{Sleep: rec.sleep}.PostJSON(context.Background(), server.URL, struct{}{})
	if err == nil {
		t.Fatal("no error")
	}
	if calls != defaultAttempts {
		t.Errorf("%d calls, want %d", calls, defaultAttempts)
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("error %q does not give the status", err)
	}
	for _, wait := range rec.waits {
		if wait != maxWait {
			t.Errorf("waited %s, want the cap %s", wait, maxWait)
		}
	}
}

func TestPostJSONDoesNotRetryARefusal(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message": "Unknown Webhook", "code": 10015}`)
	}))
	defer server.Close()

	var rec recorder
	err := Client{Sleep: rec.sleep}.PostJSON(context.Background(), server.URL+"/secret-token", struct{}{})
	if err == nil {
		t.Fatal("no error")
	}
	if calls != 1 {
		t.Errorf("%d calls, want 1", calls)
	}
	for _, want := range []string{"404", "Unknown Webhook"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("error %q holds the URL", err)
	}
}

func TestPostJSONDoesNotFollowRedirects(t *testing.T) {
	followed := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		followed = true
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	err := Client{}.PostJSON(context.Background(), server.URL, struct{}{})
	if err == nil {
		t.Fatal("no error")
	}
	if followed {
		t.Error("the redirect was followed")
	}
}

func TestPostJSONNetworkErrorHidesTheURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	target := server.URL + "/api/webhooks/1/secret-token"
	server.Close()

	var rec recorder
	err := Client{Sleep: rec.sleep}.PostJSON(context.Background(), target, struct{}{})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("error %q holds the URL", err)
	}
	if len(rec.waits) != defaultAttempts-1 {
		t.Errorf("%d waits, want %d: a network error is tried again", len(rec.waits), defaultAttempts-1)
	}
}

func TestPostJSONStopsWhenTheContextEnds(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := Client{Sleep: func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}}
	if err := client.PostJSON(ctx, server.URL, struct{}{}); err == nil {
		t.Fatal("no error")
	}
	if calls != 1 {
		t.Errorf("%d calls, want 1", calls)
	}
}
