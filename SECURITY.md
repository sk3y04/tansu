# Security Policy

## Reporting a vulnerability

Please report security vulnerabilities through GitHub's private reporting:
open the **Security** tab of this repository and choose **Report a
vulnerability**. If you cannot use private reporting, email the maintainer
(the address in the latest git tag) with a description, a reproduction, and
the affected versions.

Please do not open a public issue for a vulnerability until a fix or a
mitigation is released, so the report does not double as an advisory.

When reporting, include:

- the affected surface (CLI, TUI, `engine` facade, embedded library use),
- versions or commit SHA,
- what an attacker gains (read local state, write outside a root, execute,
  disclose a path or credential),
- a reproduction, ideally a test or a one-line command.

## Scope and trust model

`provenance` is a **single-user local tool**. It has no server mode, no user
accounts and no authentication surface of its own; the only listener is the
Soulseek webhook receiver (`soulseek webhook-listen`), which binds `:8791` by
default — all interfaces, so point `--addr` at loopback or a private network
where it should answer. It rejects requests whose
`X-Provenance-Webhook-Secret` header does not match the configured secret
(const-time digest comparison), and an empty secret disables the handler
entirely. The trust boundaries that matter are:

- **Untrusted remote content.** Everything a source serves: torrent metainfo,
  HTTP responses, page HTML, yt-dlp output, slskd API replies. Paths derived
  from these are confined to their roots (`internal/resolve`, `internal/archive`,
  the bittorrent workspace and staging checks); parsing helpers harden against
  malformed input (bencode, metainfo, magnet).
- **Local state.** JSON stores under the data root, the blobstore vault, and
  the torrent queue. They are written with `internal/atomicfile` under
  `internal/filelock`, and a corrupt record should fail closed with a diagnosable
  error, not silently corrupt neighbours.
- **Credentials.** Cookies files, the slskd profile (a `0600` JSON store), and
  whatever environment the process inherits. These never cross a boundary a
  remote peer can read; the `internal/redact` package keeps tokens out of logs
  and events.
- **Subprocesses.** yt-dlp, ffmpeg/ffprobe and Chrome are executed, not
  embedded. `Config.ChromePath` and the tool cache paths are operator-supplied.

Out of scope by design: a malicious local user (they already own the machine),
denial-of-service against the CLI itself, and vulnerabilities that require a
compromised `go.sum`-verified dependency to also be reachable from the code
(govulncheck's reachability model is what CI enforces).

## Automated scanning

- **govulncheck** on every push to `master` (Security workflow) — the official
  scanner, reachability-aware.
- **Snyk Open Source** on every push and weekly — manifest-level, SARIF upload
  to code scanning.
- **dependency-review** on pull requests — flags dependency changes that add
  known-vulnerable versions.
- **Dependabot** — weekly minor/patch groups for `go.mod` and Actions.

## Supported versions

Only the latest minor release receives security fixes. The current series is
`v0.11.x`; the next release supersedes it.
