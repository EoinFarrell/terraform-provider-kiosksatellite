resource "kiosksatellite_settings" "kitchen" {
  provider = kiosksatellite.kitchen

  settings = {
    "screensaver.enabled"       = true
    "screensaver.mode"          = "immich"
    "screen.default_brightness" = 60
    "ha.url"                    = "https://ha.example.com"
    "ha.token"                  = var.ha_token

    # Stored by the tablet as JSON strings; write them as normal values.
    "voice.wake_words"   = ["ok_nabu"]
    "nav.compass_layout" = { center = { kind = "dashboard", path = "home" } }
  }
}
