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
