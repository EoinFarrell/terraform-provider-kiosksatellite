# Terraform provider for Kiosk Satellite

Manages the settings of [Kiosk Satellite](https://kiosksatellite.com/) devices
through their [remote API](https://kiosksatellite.com/docs/remote-api/).

Not affiliated with Kiosk Satellite.

## Usage

Configure one aliased provider per device, then list the settings you want to manage:

```hcl
terraform {
  required_providers {
    kiosksatellite = {
      source = "eoinfarrell/kiosksatellite"
    }
  }
}

provider "kiosksatellite" {
  alias                  = "kitchen"
  url                    = "http://kiosk-kitchen.example.lan:2324"
  password               = var.kitchen_password
  additional_secret_keys = ["btproxy.key"]
}

resource "kiosksatellite_settings" "kitchen" {
  provider = kiosksatellite.kitchen

  settings = {
    "screensaver.mode" = "immich"
    "ha.token"         = var.ha_token
    "voice.wake_words" = ["ok_nabu"]
  }
}
```

Setting keys are the dotted keys from the device's `GET /api/settings`. The
remote API must be enabled on the device, with an admin password set.

## How it behaves

- **Only the keys you list are managed.** Other settings are left alone.
  Removing a key, or destroying the resource, changes nothing on the device.
- **Drift is detected per key.** A setting changed in the app or the remote UI
  shows up in the next plan.
- **Lists and objects** are accepted for settings the device stores as JSON
  strings (`voice.wake_words`, `launcher.apps`, `nav.compass_layout`…). They are
  compared by meaning, so the device reformatting the JSON isn't drift.
- **Secrets are write-only.** The device reads secrets back masked, so drift is
  reported only when the device says a secret is unset. Use
  `additional_secret_keys` for settings that hold secrets but aren't flagged
  secret by the device, such as `btproxy.key`.
- **Plan checks every key against the device.** Unknown keys, wrongly typed
  values, numbers out of range and invalid choices fail at plan time, so plan
  needs the device to be reachable.
- **`remote.*` and `fleet.*` settings can't be managed.** Changing `remote.*`
  could cut off the provider's own connection, and `fleet.*` belongs to the
  app's fleet sync. Settings the device marks hidden (such as
  `voice.wake_words` or `ha.custom_pages`) are edited through custom screens in
  the app and can be managed like any other; a few hold the app's runtime
  state (`voice.pending_selects`, `alarms.runtime`), so don't set those.

`terraform import` isn't supported yet.

## Development

```sh
go build ./...
TF_ACC=1 go test ./...   # acceptance tests run real Terraform against a fake device API
go generate ./...        # regenerate docs/ after schema or example changes
```

To try a local build, point Terraform at it in `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "eoinfarrell/kiosksatellite" = "/path/to/go/bin"
  }
  direct {}
}
```

then run `go install .`

## Releasing

Push a `v*` tag. The release workflow builds the binaries with GoReleaser,
signs the checksums with the GPG key in the `GPG_PRIVATE_KEY` and `PASSPHRASE`
secrets, and publishes a GitHub release, which the Terraform Registry picks up.
