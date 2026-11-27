# Sealing the Mac app

`tools/macapp` seals every `.app` it builds with an ad-hoc signature, the same result as
`codesign --force --deep --sign -` on a Mac: the identifier is the bundle id
(`CFBundleIdentifier`), the flags are ad-hoc only, and `Info.plist` and
`Contents/_CodeSignature/CodeResources` are bound in the signature. (Compared with a
`codesign` seal on a Mac by identifier, flags and resource count only, not byte for byte.)
Without this seal, macOS 26 calls a downloaded copy "damaged" and offers no way to open it.
Ad-hoc is not a Developer ID signature: macOS is expected to ask the person to allow the app
once ("Open Anyway"). Expected, not yet tried with a sealed build.

The tool is `rcodesign` from the apple-codesign project
(<https://github.com/indygreg/apple-platform-rs>), which runs on Linux.

| | |
|---|---|
| Version | `apple-codesign 0.29.0` (release of 2024-11-29, still the newest on 2026-11-26) |
| File | `apple-codesign-0.29.0-x86_64-unknown-linux-musl.tar.gz` |
| SHA-256 of the file | `dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002` |
| SHA-256 of `rcodesign` inside it | `dab9a7465f96aba3c81e793775510f745b91a46b6418e89f7317b5d8fc7bcea2` |

Only the x86_64 Linux file is recorded here. Another build machine (arm64 Linux, a Mac) needs
the matching file from the same release, its checksum from the release's `SHA256SUMS`, and a
line added to this table.

## How the tool is maintained (a known risk)

Looked up on 2026-11-26: the repository is not archived, but there has been no apple-codesign
release since 0.29.0 (2024-11-29, two years). The last commit by its maintainer was on
2026-04-17; since then only automated dependency updates (to 2026-08-09). About 125 issues are
open. That is enough for ad-hoc sealing, which is all this project uses, and the pinned static
binary keeps working whatever happens upstream. It should be checked again before any
Developer ID signing, or if a new macOS rejects the seal.

If rcodesign ever stops being usable, the fallback is to seal on a Mac with Apple's own
`codesign --force --deep --sign -` as a release step (needs a Mac for every release), or to
write the ad-hoc seal in Go inside `tools/macapp` (a CodeDirectory with page hashes and the
CodeResources file: a few hundred lines plus tests, and a new thing to maintain). Neither is
needed today.

## Install

Install it on the build machine:

```sh
B=https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign/0.29.0
F=apple-codesign-0.29.0-x86_64-unknown-linux-musl.tar.gz
curl -fsSLO "$B/$F"
echo "dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002  $F" | sha256sum -c -
tar xzf "$F"
install -m 755 apple-codesign-0.29.0-x86_64-unknown-linux-musl/rcodesign ~/.local/bin/rcodesign
```

`tools/macapp` runs `rcodesign` from `PATH` (or the path in `$RCODESIGN`), refuses any other
version than the one above, and stops with an error when the tool is missing. So `make release`
and anything else that builds the Mac app through `tools/macapp` cannot ship an unsealed bundle.
It runs `rcodesign sign -C /dev/null --timestamp-url none <bundle>`: no configuration file, no
certificate, no time server. The result is the same bytes on every run.

To look at a seal: `rcodesign print-signature-info "<app>/Contents/MacOS/plainhome-ai-connector"`.

Signing is a build step on the build machine. With no certificate and `--timestamp-url none`
it has no reason to connect anywhere (from its documentation; not measured). Either way it is
not a network destination of the program: the program itself still talks only to the places
listed in its privacy page.
