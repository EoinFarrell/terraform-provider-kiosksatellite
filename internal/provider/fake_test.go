package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

const (
	fakePassword = "hunter2"
	fakeToken    = "fake-token"
)

// fakeDevice mimics the Kiosk Satellite remote API endpoints the provider
// uses. Its definitions follow the shape of a real GET /api/settings response.
type fakeDevice struct {
	mu      sync.Mutex
	defs    []map[string]any
	values  map[string]any
	patches []map[string]any
}

func newFakeDevice(t *testing.T) (*fakeDevice, *httptest.Server) {
	t.Helper()
	f := newFake()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

// newFakeTLSDevice serves over HTTPS with httptest's self-signed certificate,
// like a tablet with Use HTTPS on.
func newFakeTLSDevice(t *testing.T) (*fakeDevice, *httptest.Server) {
	t.Helper()
	f := newFake()
	srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func newFake() *fakeDevice {
	f := &fakeDevice{
		defs: []map[string]any{
			{"key": "screensaver.enabled", "type": "boolean", "default": false},
			{"key": "screensaver.mode", "type": "select", "default": "clock", "options": []string{"clock", "immich", "dashboard"}},
			{"key": "screen.default_brightness", "type": "number", "default": 80, "min": 0, "max": 100},
			{"key": "ha.url", "type": "string", "default": ""},
			{"key": "voice.wake_words", "type": "string", "default": "[\"ok_nabu\"]", "hidden": true},
			{"key": "nav.compass_layout", "type": "string", "default": ""},
			{"key": "ha.token", "type": "password", "default": nil, "secret": true},
			{"key": "btproxy.key", "type": "string", "default": "", "perDevice": true},
			{"key": "fleet.id", "type": "string", "default": "", "hidden": true},
			{"key": "remote.port", "type": "number", "default": 2324},
		},
		values: map[string]any{},
	}
	for _, d := range f.defs {
		f.values[d["key"].(string)] = d["default"]
	}
	return f
}

func (f *fakeDevice) set(key string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[key] = v
}

func (f *fakeDevice) get(key string) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

func (f *fakeDevice) lastPatch() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.patches) == 0 {
		return nil
	}
	return f.patches[len(f.patches)-1]
}

func (f *fakeDevice) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.URL.Path == "/api/login" && r.Method == http.MethodPost {
		var body struct{ Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Password != fakePassword {
			http.Error(w, `{"error":"invalid password"}`, http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]string{"token": fakeToken})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+fakeToken {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	switch {
	case r.URL.Path == "/api/settings" && r.Method == http.MethodGet:
		out := make([]map[string]any, 0, len(f.defs))
		for _, d := range f.defs {
			def := map[string]any{}
			for k, v := range d {
				def[k] = v
			}
			def["value"] = f.values[d["key"].(string)]
			if d["secret"] == true {
				// Secrets read back masked, like the real device.
				if s, _ := def["value"].(string); s != "" {
					def["value"] = "__set__"
				} else {
					def["value"] = ""
				}
			}
			out = append(out, def)
		}
		writeJSON(w, map[string]any{"settings": out, "subpageHints": map[string]string{}})

	case r.URL.Path == "/api/settings" && r.Method == http.MethodPatch:
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.patches = append(f.patches, body)
		var rejected []string
		for k, v := range body {
			if _, ok := f.values[k]; !ok {
				rejected = append(rejected, k)
				continue
			}
			f.values[k] = v
		}
		writeJSON(w, map[string]any{"ok": len(rejected) == 0, "rejected": rejected})

	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
