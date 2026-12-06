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

Tested against Kiosk Satellite 2026.11.24. For a tablet with HTTPS on, see
[HTTPS tablets](https://registry.terraform.io/providers/eoinfarrell/kiosksatellite/latest/docs#https-tablets).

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

Releases go through a release PR, opened and kept up to date by
[release-please](https://github.com/googleapis/release-please) from the
[conventional commits](https://www.conventionalcommits.org/) on `main`:
`fix:` makes a patch release and `feat:` a minor one, and `CHANGELOG.md` is
written from them. Merge the release PR to publish: the release workflow tags
it, then GoReleaser builds the binaries, signs the checksums with the GPG key
in the `GPG_PRIVATE_KEY` and `PASSPHRASE` secrets, and uploads them to the
GitHub release, which the Terraform Registry picks up.

Published registry versions can't be removed, so check the release PR before
merging it. To publish an existing tag by hand, run the Release workflow with
that tag.
