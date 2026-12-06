// Package client talks to the Kiosk Satellite remote API
// (https://kiosksatellite.com/docs/remote-api/).
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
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

// TLSOptions controls how the client trusts an HTTPS tablet. With neither set,
// the system's CA store is used, which a tablet's self-signed certificate
// won't pass.
type TLSOptions struct {
	// PublicCertificatePEM pins the tablet's key: the PEM certificate copied
	// from Settings > Device > TLS. Only the public key inside it is compared,
	// so the app's automatic renewals (which keep the key) still match; a
	// replaced certificate (new key) doesn't. Issuer and names aren't checked.
	PublicCertificatePEM string
	// CACertificatePEM trusts certificates issued by this CA (for a tablet
	// given a certificate from your own CA), with normal hostname checks.
	CACertificatePEM string
}

func New(baseURL, password string, opts TLSOptions) (*Client, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	transport := http.DefaultTransport.(*http.Transport).Clone()

	if opts.PublicCertificatePEM != "" || opts.CACertificatePEM != "" {
		if !strings.HasPrefix(strings.ToLower(baseURL), "https://") {
			return nil, fmt.Errorf("public_certificate and ca_certificate only apply to an https:// url, got %q", baseURL)
		}
		if opts.PublicCertificatePEM != "" && opts.CACertificatePEM != "" {
			return nil, fmt.Errorf("set public_certificate or ca_certificate, not both")
		}
	}

	switch {
	case opts.PublicCertificatePEM != "":
		pinned, err := parseCertificate("public_certificate", opts.PublicCertificatePEM)
		if err != nil {
			return nil, err
		}
		want := keyHash(pinned)
		transport.TLSClientConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			// Chain and hostname checks are replaced by the key pin below: a
			// self-signed tablet certificate has no chain to check.
			InsecureSkipVerify: true, //nolint:gosec // verified by VerifyConnection
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("the tablet presented no certificate")
				}
				if keyHash(cs.PeerCertificates[0]) != want {
					return errors.New("the tablet's certificate has a different key from public_certificate. " +
						"If the tablet's certificate was replaced, copy the new one from Settings > Device > TLS " +
						"on the tablet and update public_certificate")
				}
				return nil
			},
		}
	case opts.CACertificatePEM != "":
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(opts.CACertificatePEM)) {
			return nil, fmt.Errorf("ca_certificate: no certificate found in the PEM")
		}
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	}

	return &Client{
		baseURL:  baseURL,
		password: password,
		http:     &http.Client{Timeout: 30 * time.Second, Transport: transport},
	}, nil
}

// parseCertificate returns the first certificate in a PEM string.
func parseCertificate(attr, s string) (*x509.Certificate, error) {
	rest := []byte(s)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, fmt.Errorf("%s: no certificate found; expected a PEM block starting with -----BEGIN CERTIFICATE-----", attr)
		}
		if block.Type == "CERTIFICATE" {
			c, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", attr, err)
			}
			return c, nil
		}
	}
}

// keyHash is the SHA-256 of the certificate's public key (its SPKI), which
// stays the same when a certificate is renewed with the same key.
func keyHash(c *x509.Certificate) [sha256.Size]byte {
	return sha256.Sum256(c.RawSubjectPublicKeyInfo)
}

// explainTLSError says what to do when the tablet's certificate isn't
// trusted, which is what a tablet with its own self-signed certificate and no
// public_certificate looks like.
func explainTLSError(err error) error {
	var cve *tls.CertificateVerificationError
	if !errors.As(err, &cve) {
		return err
	}
	return fmt.Errorf("%w\n\nThe tablet's HTTPS certificate isn't trusted. If it's the tablet's own "+
		"self-signed certificate, copy it from Settings > Device > TLS > Copy public certificate on the "+
		"tablet and set public_certificate in the provider block", err)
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
	// The device replies {"ok": bool, "rejected": [keys], "errors": {key: msg}},
	// with HTTP 200 even when it refuses a value, so check both fields.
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
		return explainTLSError(err)
	}
	defer func() { _ = resp.Body.Close() }()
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
