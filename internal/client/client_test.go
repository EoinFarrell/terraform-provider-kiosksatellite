package client

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// selfSigned makes a self-signed certificate for 127.0.0.1 with the given key,
// like the one a tablet generates. serial tells renewals apart.
func selfSigned(t *testing.T, key *ecdsa.PrivateKey, serial int64) tls.Certificate {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "kiosk-satellite"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pemOf(c tls.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Certificate[0]}))
}

// newTLSDevice serves just enough of the API for a login and a settings read,
// over HTTPS with the given certificate.
func newTLSDevice(t *testing.T, cert tls.Certificate) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "t"})
		case "/api/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"settings": []map[string]any{{"key": "a.b", "type": "boolean", "value": true}}})
		default:
			http.NotFound(w, r)
		}
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func settings(t *testing.T, url string, opts TLSOptions) error {
	t.Helper()
	c, err := New(url, "pw", opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Settings(context.Background())
	return err
}

func TestTLSPublicCertificateMatches(t *testing.T) {
	cert := selfSigned(t, newKey(t), 1)
	srv := newTLSDevice(t, cert)
	if err := settings(t, srv.URL, TLSOptions{PublicCertificatePEM: pemOf(cert)}); err != nil {
		t.Fatal(err)
	}
}

func TestTLSPublicCertificateSurvivesRenewal(t *testing.T) {
	key := newKey(t)
	pinned := selfSigned(t, key, 1)
	// The app renews with the same key: a new certificate, same public key.
	srv := newTLSDevice(t, selfSigned(t, key, 2))
	if err := settings(t, srv.URL, TLSOptions{PublicCertificatePEM: pemOf(pinned)}); err != nil {
		t.Fatalf("renewed certificate was refused: %v", err)
	}
}

func TestTLSPublicCertificateReplaced(t *testing.T) {
	pinned := selfSigned(t, newKey(t), 1)
	// "Replace certificate" makes a new key.
	srv := newTLSDevice(t, selfSigned(t, newKey(t), 2))
	err := settings(t, srv.URL, TLSOptions{PublicCertificatePEM: pemOf(pinned)})
	if err == nil || !strings.Contains(err.Error(), "different key") {
		t.Fatalf("want a different-key error, got %v", err)
	}
}

func TestTLSSelfSignedWithoutPin(t *testing.T) {
	srv := newTLSDevice(t, selfSigned(t, newKey(t), 1))
	err := settings(t, srv.URL, TLSOptions{})
	if err == nil {
		t.Fatal("expected an error for an untrusted self-signed certificate")
	}
	for _, want := range []string{"public_certificate", "Settings > Device > TLS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q: %v", want, err)
		}
	}
}

func TestTLSCACertificate(t *testing.T) {
	cert := selfSigned(t, newKey(t), 1)
	srv := newTLSDevice(t, cert)
	// A self-signed certificate is its own CA, with a valid name for 127.0.0.1.
	if err := settings(t, srv.URL, TLSOptions{CACertificatePEM: pemOf(cert)}); err != nil {
		t.Fatal(err)
	}
}

func TestTLSOptionsInvalid(t *testing.T) {
	cert := pemOf(selfSigned(t, newKey(t), 1))
	cases := map[string]struct {
		url  string
		opts TLSOptions
		err  string
	}{
		"not PEM":                    {"https://t:2324", TLSOptions{PublicCertificatePEM: "abcd"}, "BEGIN CERTIFICATE"},
		"public key, not cert":       {"https://t:2324", TLSOptions{PublicCertificatePEM: "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"}, "BEGIN CERTIFICATE"},
		"both set":                   {"https://t:2324", TLSOptions{PublicCertificatePEM: cert, CACertificatePEM: cert}, "not both"},
		"bad CA PEM":                 {"https://t:2324", TLSOptions{CACertificatePEM: "not a cert"}, "no certificate"},
		"public certificate on http": {"http://t:2324", TLSOptions{PublicCertificatePEM: cert}, "https://"},
		"CA certificate on http":     {"http://t:2324", TLSOptions{CACertificatePEM: cert}, "https://"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(tc.url, "pw", tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("New error = %v, want one mentioning %q", err, tc.err)
			}
		})
	}
}
