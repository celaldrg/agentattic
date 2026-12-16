# Security

agentattic stores coding-agent transcripts, which can contain source code and secrets. Its security model:

* **Local only.** No outbound network connections. The UI listens on loopback; `serve` refuses other addresses.
* **Browser hardening.** Requests with a non-loopback `Host` header are rejected (DNS rebinding). Every non-GET request needs an `X-Agentattic: 1` header, which a cross-site form or image cannot send (CSRF). Responses carry a strict Content-Security-Policy, `nosniff`, `no-referrer` and `no-store`.
* **Least privilege on disk.** Agent folders are opened read-only. The vault uses `0700` directories and `0600` files.
* **Masking is best effort.** `--redact` and **Mask secrets** use patterns for common credential formats and e-mail addresses. Review exports before sharing them.

Anyone who can read your home directory can read your vault, just as they can read the agents' own folders. Use full-disk encryption.

## Reporting a vulnerability

Please open a [private security advisory](https://github.com/celaldrg/agentattic/security/advisories/new) instead of a public issue.
