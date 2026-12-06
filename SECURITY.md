# Security policy

## Reporting a vulnerability

Please report security problems privately, through GitHub's
[private vulnerability reporting](https://github.com/EoinFarrell/terraform-provider-kiosksatellite/security/advisories/new),
not in a public issue.

Useful things to include: the provider version, what an attacker could do, and
how to reproduce it. Leave out real passwords, tokens and keys.

This is a one-person project, so expect a reply within a week or two rather
than a day. Fixes are released as a new provider version, with a GitHub
security advisory.

## Supported versions

Only the latest release gets fixes.

## Scope

In scope: this provider's code, its release process, and how it handles the
tablet's admin password and secret settings.

Out of scope: the Kiosk Satellite app and its remote API. Report those to the
[app's maintainers](https://github.com/jxlarrea/kiosk-satellite).

## Verifying releases

Release checksums are signed with the GPG key registered for the
`eoinfarrell` namespace on the Terraform Registry (fingerprint
`A72B F1B6 CC80 C099 B256  EBAB F540 CCB3 E15B 5EFC`). Terraform checks the
signature when it installs the provider.
