# Terraform provider for Kiosk Satellite

Manages the settings of [Kiosk Satellite](https://kiosksatellite.com/) tablets
through their [remote API](https://kiosksatellite.com/docs/remote-api/).
Not affiliated with Kiosk Satellite.

**Documentation:** [registry.terraform.io/providers/eoinfarrell/kiosksatellite](https://registry.terraform.io/providers/eoinfarrell/kiosksatellite/latest/docs)
covers setting up the tablet, finding setting keys, and how the provider
compares, validates and writes settings.

```hcl
terraform {
  required_providers {
    kiosksatellite = {
      source  = "eoinfarrell/kiosksatellite"
      version = "~> 0.1"
    }
  }
}

provider "kiosksatellite" {
  url      = "http://kiosk-kitchen.example.lan:2324"
  password = var.kiosk_password
}

resource "kiosksatellite_settings" "kitchen" {
  settings = {
    "screensaver.mode" = "immich"
    "voice.wake_words" = ["ok_nabu"]
  }
}
```

Tested against Kiosk Satellite 2026.11.24. HTTPS tablets aren't supported yet
([#6](https://github.com/EoinFarrell/terraform-provider-kiosksatellite/issues/6)).

## Development

```sh
go build ./...
TF_ACC=1 go test ./...   # acceptance tests run real Terraform against a fake device API
go generate ./...        # regenerate docs/ from templates/ and examples/
```

The registry pages are generated: edit `templates/` and `examples/`, never
`docs/` (CI fails if `docs/` is out of date).

To try a local build, point Terraform at it in `~/.terraformrc`, then run
`go install .`:

```hcl
provider_installation {
  dev_overrides {
    "eoinfarrell/kiosksatellite" = "/path/to/go/bin"
  }
  direct {}
}
```

## Releasing

Push a `v*` tag. The release workflow builds the binaries with GoReleaser,
signs the checksums with the GPG key in the `GPG_PRIVATE_KEY` and `PASSPHRASE`
secrets, and publishes a GitHub release with notes grouped from the commit
messages. The Terraform Registry picks it up from there.
