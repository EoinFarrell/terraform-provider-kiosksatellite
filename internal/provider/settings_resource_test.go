package provider

import (
	"encoding/pem"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"kiosksatellite": providerserver.NewProtocol6WithError(New("test")()),
}

func providerBlock(url string) string {
	return fmt.Sprintf(`
provider "kiosksatellite" {
  url                    = %q
  password               = %q
  additional_secret_keys = ["btproxy.key"]
}
`, url, fakePassword)
}

func config(url, settings string) string {
	return providerBlock(url) + fmt.Sprintf(`
resource "kiosksatellite_settings" "this" {
  settings = %s
}
`, settings)
}

// checkDevice asserts a value on the fake device after apply.
func checkDevice(f *fakeDevice, key string, want any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.get(key); fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("device %s = %#v, want %#v", key, got, want)
		}
		return nil
	}
}

const fullSettings = `{
    "screensaver.enabled"       = true
    "screensaver.mode"          = "immich"
    "screen.default_brightness" = 60
    "voice.wake_words"          = ["ok_nabu", "hey_jarvis"]
    "nav.compass_layout"        = { center = { kind = "dashboard", path = "home" } }
    "ha.token"                  = "secret-token"
    "btproxy.key"               = "bt-key"
  }`

func TestAccSettings_lifecycle(t *testing.T) {
	f, srv := newFakeDevice(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			// Create writes every value, lists and objects as JSON strings.
			// The framework then checks a second plan is empty, which covers
			// JSON round-tripping and the masked secret.
			{
				Config: config(srv.URL, fullSettings),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("kiosksatellite_settings.this", "id", srv.URL),
					checkDevice(f, "screensaver.enabled", true),
					checkDevice(f, "screensaver.mode", "immich"),
					checkDevice(f, "screen.default_brightness", 60),
					checkDevice(f, "voice.wake_words", `["ok_nabu","hey_jarvis"]`),
					checkDevice(f, "nav.compass_layout", `{"center":{"kind":"dashboard","path":"home"}}`),
					checkDevice(f, "ha.token", "secret-token"),
					checkDevice(f, "btproxy.key", "bt-key"),
				),
			},
			// The device reformats JSON and an extra secret changes: no drift.
			{
				PreConfig: func() {
					f.set("voice.wake_words", "[ \"ok_nabu\",\n \"hey_jarvis\" ]")
					f.set("nav.compass_layout", `{"center": {"path": "home", "kind": "dashboard"}}`)
					f.set("btproxy.key", "rotated-on-device")
				},
				Config:   config(srv.URL, fullSettings),
				PlanOnly: true,
			},
			// A value changed on the device is drift, and apply puts it back.
			{
				PreConfig: func() { f.set("screensaver.mode", "clock") },
				Config:    config(srv.URL, fullSettings),
				Check:     checkDevice(f, "screensaver.mode", "immich"),
			},
			// A secret cleared on the device is drift too.
			{
				PreConfig: func() { f.set("ha.token", "") },
				Config:    config(srv.URL, fullSettings),
				Check:     checkDevice(f, "ha.token", "secret-token"),
			},
			// Changing one key sends only that key.
			{
				Config: config(srv.URL, `{
    "screensaver.enabled"       = true
    "screensaver.mode"          = "dashboard"
    "screen.default_brightness" = 60
    "voice.wake_words"          = ["ok_nabu", "hey_jarvis"]
    "nav.compass_layout"        = { center = { kind = "dashboard", path = "home" } }
    "ha.token"                  = "secret-token"
    "btproxy.key"               = "bt-key"
  }`),
				Check: func(*terraform.State) error {
					p := f.lastPatch()
					if len(p) != 1 || p["screensaver.mode"] != "dashboard" {
						return fmt.Errorf("last PATCH = %v, want only screensaver.mode", p)
					}
					return nil
				},
			},
			// Removing keys from config leaves the device's values alone.
			{
				Config: config(srv.URL, `{ "screensaver.mode" = "dashboard" }`),
				Check: resource.ComposeTestCheckFunc(
					checkDevice(f, "screensaver.enabled", true),
					checkDevice(f, "screen.default_brightness", 60),
				),
			},
		},
		// Destroy changes nothing on the device.
		CheckDestroy: func(*terraform.State) error {
			if got := f.get("screensaver.mode"); got != "dashboard" {
				return fmt.Errorf("destroy changed screensaver.mode to %v", got)
			}
			return nil
		},
	})
}

func TestAccSettings_validation(t *testing.T) {
	_, srv := newFakeDevice(t)

	cases := map[string]struct {
		settings string
		err      string
	}{
		"remote key":   {`{ "remote.port" = 2325 }`, `remote\.\* settings control the connection`},
		"fleet key":    {`{ "fleet.id" = "x" }`, `fleet\.\* settings belong to the app's fleet sync`},
		"unknown key":  {`{ "screensaver.mood" = "clock" }`, `no setting with this key`},
		"wrong type":   {`{ "screensaver.enabled" = "yes" }`, `Expected a bool`},
		"out of range": {`{ "screen.default_brightness" = 150 }`, `Must be at most 100`},
		"bad option":   {`{ "screensaver.mode" = "slideshow" }`, `Must be one of: clock, immich, dashboard`},
		"bad password": {`{ "ha.token" = ["x"] }`, `Expected a string`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config:      config(srv.URL, tc.settings),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}

func TestAccSettings_badPassword(t *testing.T) {
	_, srv := newFakeDevice(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "kiosksatellite" {
  url      = %q
  password = "wrong"
}
resource "kiosksatellite_settings" "this" {
  settings = { "screensaver.mode" = "clock" }
}
`, srv.URL),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`HTTP 401`),
		}},
	})
}

func TestAccSettings_https(t *testing.T) {
	f, srv := newFakeTLSDevice(t)
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	tlsConfig := func(extra string) string {
		return fmt.Sprintf(`
provider "kiosksatellite" {
  url      = %q
  password = %q
  %s
}
resource "kiosksatellite_settings" "this" {
  settings = { "screensaver.mode" = "immich" }
}
`, srv.URL, fakePassword, extra)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			// Without the certificate, the error says where to get it.
			{
				Config:      tlsConfig(""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`public_certificate`),
			},
			{
				Config: tlsConfig(fmt.Sprintf("public_certificate = %q", cert)),
				Check:  checkDevice(f, "screensaver.mode", "immich"),
			},
		},
	})
}
