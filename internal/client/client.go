// Package client talks to the Kiosk Satellite remote API
// (https://kiosksatellite.com/docs/remote-api/).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Definition is one entry of GET /api/settings. Only the fields the provider
// uses are decoded; the rest (titles, sections, dependsOn…) are for the UI.
type Definition struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"` // boolean, number, select, string, password
	Default any      `json:"default"`
	Value   any      `json:"value"`
	Secret  bool     `json:"secret"`
	Hidden  bool     `json:"hidden"`
	Options []string `json:"options"`
	Min     *float64 `json:"min"`
	Max     *float64 `json:"max"`
}

// Client is safe for concurrent use. It logs in on first use and reuses the
// token for the rest of the run.
type Client struct {
	baseURL  string
	password string
	http     *http.Client

	mu    sync.Mutex
	token string
}

func New(baseURL, password string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		password: password,
		http:     &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) BaseURL() string { return c.baseURL }

func (c *Client) login(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.token, nil
	}
	var out struct {
		Token string `json:"token"`
	}
	// ttl_days is left at the default (7 days): the token only lives for this run.
	if err := c.do(ctx, http.MethodPost, "/api/login", "", map[string]string{"password": c.password}, &out); err != nil {
		return "", fmt.Errorf("logging in: %w", err)
	}
	if out.Token == "" {
		return "", fmt.Errorf("logging in: response had no token")
	}
	c.token = out.Token
	return c.token, nil
}

// Settings returns every setting definition with its current value.
func (c *Client) Settings(ctx context.Context) (map[string]Definition, error) {
	token, err := c.login(ctx)
	if err != nil {
		return nil, err
	}
	var out struct {
		Settings []Definition `json:"settings"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/settings", token, nil, &out); err != nil {
		return nil, fmt.Errorf("reading settings: %w", err)
	}
	defs := make(map[string]Definition, len(out.Settings))
	for _, d := range out.Settings {
		defs[d.Key] = d
	}
	return defs, nil
}

// PatchSettings writes a partial update. The device validates each value and
// reports the keys it refused, which are returned as an error.
func (c *Client) PatchSettings(ctx context.Context, values map[string]any) error {
	token, err := c.login(ctx)
	if err != nil {
		return err
	}
	var out map[string]any
	if err := c.do(ctx, http.MethodPatch, "/api/settings", token, values, &out); err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}
	// The response shape isn't documented; the WebSocket equivalent returns
	// "rejected" and "errors", so treat either being non-empty as a failure.
	for _, field := range []string{"rejected", "errors"} {
		if v, ok := out[field]; ok && !isEmpty(v) {
			b, _ := json.Marshal(out)
			return fmt.Errorf("device refused some settings: %s", b)
		}
	}
	return nil
}

func isEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	case string:
		return v == ""
	case bool:
		return !v
	}
	return false
}

func (c *Client) do(ctx context.Context, method, path, token string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s %s: decoding response: %w", method, path, err)
	}
	return nil
}
