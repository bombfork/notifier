// Package webhook posts JSON to the incoming webhooks of chat services.
//
// A webhook URL is a credential: nothing here puts it in an error.
package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAttempts = 3
	requestTimeout  = 15 * time.Second
	// maxWait bounds what a server can ask through Retry-After.
	maxWait = 30 * time.Second
	// bodyLimit is how much of an error response is reported.
	bodyLimit = 300
)

// Client posts to webhooks. The zero value is ready to use.
type Client struct {
	// HTTP defaults to a client that has a timeout and follows no redirect.
	HTTP *http.Client
	// Attempts is how many times a request is tried. Defaults to 3.
	Attempts int
	// Sleep waits between attempts. Defaults to a wait that ctx interrupts.
	Sleep func(ctx context.Context, d time.Duration) error
}

// A redirect would carry the message, and for some services the credential,
// to a host that was not validated.
var defaultHTTP = &http.Client{
	Timeout: requestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// PostJSON sends payload as JSON. A response that is not 2xx is an error.
// Network errors, 429 and 5xx responses are tried again.
func (c Client) PostJSON(ctx context.Context, target string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode payload: %w", err)
	}
	client := c.HTTP
	if client == nil {
		client = defaultHTTP
	}
	attempts := c.Attempts
	if attempts <= 0 {
		attempts = defaultAttempts
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = sleepContext
	}

	var last error
	for attempt := 1; ; attempt++ {
		wait, retry, err := post(ctx, client, target, body)
		if err == nil {
			return nil
		}
		last = err
		if !retry || attempt == attempts {
			break
		}
		if wait == 0 {
			wait = time.Duration(attempt) * time.Second
		}
		if err := sleep(ctx, wait); err != nil {
			break
		}
	}
	return last
}

// post makes one attempt. retry says whether another one may succeed, and
// wait how long the server asked to wait before it.
func post(ctx context.Context, client *http.Client, target string, body []byte) (wait time.Duration, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, false, errors.New("the webhook URL cannot be used in a request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "bombfork-notifier")

	resp, err := client.Do(req)
	if err != nil {
		// A *url.Error prints the URL: keep only its cause.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, ctx.Err() == nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return 0, false, nil
	}

	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, bodyLimit))
	err = fmt.Errorf("the server answered %s", resp.Status)
	if text := strings.TrimSpace(string(snippet)); text != "" {
		err = fmt.Errorf("%w: %s", err, text)
	}
	retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	return retryAfter(resp.Header.Get("Retry-After")), retry, err
}

// retryAfter reads a Retry-After header given in seconds, whole or not.
// Zero means the header says nothing usable.
func retryAfter(header string) time.Duration {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(header), 64)
	if err != nil || seconds <= 0 {
		return 0
	}
	wait := time.Duration(seconds * float64(time.Second))
	if wait > maxWait {
		return maxWait
	}
	return wait
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
