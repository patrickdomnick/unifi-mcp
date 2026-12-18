# Security Policy

## Supported Versions

Only the latest release on `main` (`v1.x` / `ghcr.io/patrickdomnick/unifi-mcp:latest`) is actively maintained and receives security patches.

| Version | Supported |
| :--- | :--- |
| Latest release on `main` | Yes |
| Older tags | No |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues or pull requests.**

If you discover a security issue in `unifi-mcp`, please report it privately via GitHub Private Vulnerability Reporting:

- **Private Advisory Form**: https://github.com/patrickdomnick/unifi-mcp/security/advisories/new

Please include as much detail as possible (reproduction steps, affected configuration or file path, and potential impact). `unifi-mcp` is maintained on a best-effort basis; you can expect an initial acknowledgment within **7 days** and coordinated disclosure once a fix is verified and released.

## Security Architecture Overview

- **Authentication**: Every `/mcp` request requires a 256-bit bearer token (`secrets/mcp_token`) verified in constant time. Only `/healthz` is unauthenticated and exposes no sensitive details.
- **Read-Only by Default**: `ALLOW_WRITES=false` is enforced inside `internal/unifi` (`unifi_call` rejects non-read endpoints regardless of `ALLOW_WRITES`). Opt-in writes (`ALLOW_WRITES=true`) require a two-step `unifi_plan_write` -> `unifi_apply_write` workflow against a curated allowlist with a single-use `plan_id` (5-minute TTL).
- **Upstream TLS & Redaction**: Connects to the local UniFi console over HTTPS with explicit certificate verification (`secrets/upstream_ca.pem` for self-signed setups) and scrubs credential fields in `internal/unifi.Sanitize` before returning tool results or logging errors.
- **Container Hardening**: Distroless `nonroot` image running with `--read-only` root filesystem, `--cap-drop ALL`, `no-new-privileges:true`, and loopback-only host binding by default.
- **Supply-Chain & CI Hardening**:
  - All GitHub Actions pinned to immutable commit SHAs with least-privilege permissions and restricted action allowlisting.
  - CodeQL (`go`), `govulncheck`, `gosec`, `gitleaks`, `tools/privacycheck`, and Trivy config/image vulnerability scanning in CI, plus signed SBOM and provenance attestations on releases.
  - Dependabot configured with a 7-day release cooldown, grouped minor/patch updates, and CI-gated auto-merge that holds major bumps for human review.
