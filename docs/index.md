---
page_title: "Provider: Kiosk Satellite"
description: |-
  Manage the settings of Kiosk Satellite tablets as code.
---

# Kiosk Satellite Provider

Manages the settings of [Kiosk Satellite](https://kiosksatellite.com/) tablets through their remote API. Use one aliased provider block per tablet.

There's one `kiosksatellite_settings` resource per tablet, listing the settings
you want Terraform to own. See the [remote API docs](https://kiosksatellite.com/docs/remote-api/)
for the API underneath. Not affiliated with Kiosk Satellite.

## Getting started

### 1. Prepare the tablet

In the app, open **Settings → Device → Remote Administration**:

- Turn on **Remote administration**.
- Set an **admin password**. The remote API only starts once a password is set.
- Note the **port** (2324 by default) and the tablet's address. A DHCP
  reservation or a DNS name keeps the address stable.

Settings that control the connection itself (`remote.*`) can't be managed by
this provider, so set them here on the tablet.

### 2. Configure the provider

Use one aliased provider block per tablet:

```terraform
terraform {
  required_providers {
    kiosksatellite = {
      source  = "eoinfarrell/kiosksatellite"
      version = "~> 0.1"
    }
  }
}

# One aliased provider per tablet.
provider "kiosksatellite" {
  alias    = "kitchen"
  url      = "http://kiosk-kitchen.example.lan:2324"
  password = var.kitchen_password

  # Settings that hold secrets but aren't flagged secret by the tablet.
  additional_secret_keys = ["btproxy.key"]
}

# A tablet with Use HTTPS on, trusting the certificate copied from
# Settings > Device > TLS on the tablet.
provider "kiosksatellite" {
  alias              = "hallway"
  url                = "https://kiosk-hallway.example.lan:2324"
  password           = var.hallway_password
  public_certificate = file("${path.module}/kiosk-hallway.pem")
}
```

The password can also come from `KIOSKSATELLITE_PASSWORD`, and the URL from
`KIOSKSATELLITE_URL`. The provider logs in with the password on each run. The
token it gets is kept only in memory, though the tablet treats it as valid for
7 days (the app's default).

#### HTTPS tablets

With **Use HTTPS** on (`remote.tls`), use an `https://` URL and tell the
provider which certificate to trust:

- **The tablet's own self-signed certificate** (the usual case): on the tablet,
  open **Settings → Device → TLS**, tap **Copy public certificate**, and save it
  as a file next to your config. The remote admin page can download it too.
  Then set `public_certificate = file("kiosk-kitchen.pem")`. It isn't secret.

  The provider trusts the public key inside the certificate rather than the
  certificate itself. The app renews its certificate every year with the same
  key, so renewals keep working. **Replace certificate** makes a new key, so
  after that, copy the certificate again.
- **A certificate from your own CA**: set `ca_certificate` to the CA's PEM
  certificate. The tablet's certificate must be valid for the URL's hostname.

To use the `curl` commands below against an HTTPS tablet, add
`--cacert kiosk-kitchen.pem` and use the address the certificate was made for.

### 3. Find the setting keys

Settings use the app's dotted keys, such as `screensaver.mode` or `ha.url`.
To list them, with their type, default and current value, ask the tablet:

```shell
TABLET=http://kiosk-kitchen.example.lan:2324
read -rs -p 'Admin password: ' PASSWORD; echo   # kept out of shell history
TOKEN=$(jq -n --arg p "$PASSWORD" '{password: $p}' \
  | curl -s "$TABLET/api/login" -H 'Content-Type: application/json' -d @- | jq -r .token)

# Every setting
curl -s -H "Authorization: Bearer $TOKEN" "$TABLET/api/settings" \
  | jq -r '.settings[] | [.key, .type, (.default|tostring), (.value|tostring)] | @tsv'

# Only the ones you've changed from their defaults: a starting config.
# Leaves out secrets, the settings the provider can't manage (remote.*, fleet.*)
# and the app's runtime state.
curl -s -H "Authorization: Bearer $TOKEN" "$TABLET/api/settings" | jq -r '
  .settings[]
  | select(.value != .default and (.secret | not))
  | select(.key | test("^(remote|fleet)\\.") | not)
  | select(.key | IN("voice.pending_selects", "alarms.runtime", "screensaver.immich_validated") | not)
  | "\(.key|tojson) = \(.value|tojson)\(if .perDevice then "  # per-device" else "" end)"'
```

Before you commit that output, check it for:

- **Secrets the tablet doesn't flag**, such as `btproxy.key`. Its value is
  printed in plain text. Move it to a sensitive variable and add the key to
  `additional_secret_keys`.
- **Per-device settings** (marked `# per-device`), such as `device.name`. If
  several tablets share a `locals` map, keep these in each tablet's own
  resource.
- **Lists and objects stored as JSON strings**, which print as a quoted string.
  They work as they are, or you can rewrite them as HCL lists and objects.

Each entry also lists `options` for choice settings, `min` and `max` for
numbers, and flags such as `secret`, `hidden` and `perDevice`.

### 4. Manage settings

See the [`kiosksatellite_settings` resource](https://registry.terraform.io/providers/eoinfarrell/kiosksatellite/latest/docs/resources/settings) for how
settings are written, compared and validated.

## Things to know

- **The tablet must be awake and reachable when you plan.** The provider reads
  the tablet's setting definitions during plan, to check every key and value
  before anything is sent.
- **Fleet sync.** If a tablet follows a [fleet](https://kiosksatellite.com/docs/fleet/)
  leader, the leader pushes its synced settings to it. Terraform managing the
  same settings on a follower would fight the leader on every apply. Manage the
  leader, or only settings fleet sync doesn't cover. `fleet.*` settings can't
  be managed at all.
- **App versions.** Tested against Kiosk Satellite 2026.11.24. App updates can
  rename or remove settings; plan fails on a key the tablet no longer has, so
  you'll see it before anything is applied.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `additional_secret_keys` (Set of String) Settings to treat as secret even though the tablet doesn't flag them (for example `btproxy.key`). Their values are never read back from the tablet.
- `ca_certificate` (String) For an HTTPS tablet whose certificate comes from your own CA: that CA's PEM certificate. The tablet's certificate must be valid for the url's hostname. Can also be set with `KIOSKSATELLITE_CA_CERTIFICATE`. Conflicts with `public_certificate`.
- `password` (String, Sensitive) The tablet's remote admin password. The provider logs in with it on each run. Can also be set with `KIOSKSATELLITE_PASSWORD`.
- `public_certificate` (String) For an HTTPS tablet with its own self-signed certificate: the PEM certificate from Settings > Device > TLS > Copy public certificate on the tablet (or `file("tablet.pem")`). The provider trusts the public key in it, so the app's automatic yearly renewal keeps working; after **Replace certificate** you need to copy the new one. Can also be set with `KIOSKSATELLITE_PUBLIC_CERTIFICATE`. Conflicts with `ca_certificate`.
- `url` (String) Base URL of the tablet's remote API, e.g. `http://kiosk.example.lan:2324`, or `https://…` when the tablet has **Use HTTPS** on. Can also be set with `KIOSKSATELLITE_URL`.
