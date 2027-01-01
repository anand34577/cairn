# Security

## Reporting a problem

Please don't open a public issue. On GitHub, go to the **Security** tab of this repository and choose **Report a vulnerability**. If you don't see that button, write to the maintainer privately.

Say which version you use (`cairn version`), what you did and what happened. Leave out keys and private messages.

## Supported versions

The newest release gets fixes. The one before it gets them for 90 days after its successor appears.

## What to expect from Cairn

Cairn has not been reviewed by an outside security team yet. How it protects its owner, and what it cannot protect against, is written down in [Security and privacy](docs/4-security-and-privacy.md).

## Releases

Releases are signed with Ed25519. An installed Cairn refuses an update whose signature doesn't match.

```bash
go run ./cmd/release key
CAIRN_SIGNING_KEY=… go run ./cmd/release build 1.2.0 https://example.com/files
```

Put the content of `dist/` at that address, and `release.json` at the address in `updates.url`.
