# unifi-mcp

A small [MCP](https://modelcontextprotocol.io) server for a local UniFi console. It aims to reach everything the console's API offers through a few general tools, instead of one hand-written tool per feature.

**Status:** read-only UniFi client, endpoint catalogue, MCP tools, and opt-in two-step write planning (`ALLOW_WRITES=true`) are implemented and tested against a real UniFi Network 11 console.

## Tools

- `server_status` — report server version, read-only mode, and configuration status
- `unifi_search_endpoints` — search the read-only UniFi API catalogue by keyword, API tier (`v1`, `v2`, `legacy`), or tag
- `unifi_describe_endpoint` — inspect an endpoint's path, parameters, and paging behavior
- `unifi_call` — call any catalogued read-only endpoint with automatic site resolution, secret redaction, pagination, field filtering, and response size caps
- `unifi_overview` — console/application version, subsystem health, and device/client counts
- `unifi_list_devices` — adopted devices with optional state filter and CPU/memory/uptime stats
- `unifi_list_clients` — active clients with search, wired/wireless filter, network/SSID filter, and pagination
- `unifi_network_summary` — combined summary of LANs/VLANs, WiFi broadcasts, WANs, and DNS policies
- `unifi_plan_write` *(when `ALLOW_WRITES=true`)* — stage an allowlisted write operation and return a single-use `plan_id` (5-minute TTL) for review
- `unifi_apply_write` *(when `ALLOW_WRITES=true`)* — execute a staged `plan_id` after explicit user approval

## Run it on your computer

Requires Go (version in `go.mod`) and Git.

```powershell
git config core.hooksPath .githooks   # turns on the checks before each commit
.\scripts\setup-secrets.ps1           # asks for credentials, saves them in .\secrets
$env:UNIFI_URL = 'https://<your console>'
go run ./cmd/unifi-mcp
```

Then, in another terminal, connect Claude Code:

```powershell
claude mcp add --transport http unifi http://127.0.0.1:8080/mcp --header "Authorization: Bearer $(Get-Content -Raw secrets\mcp_token)"
```

Claude Code stores that token in its own settings file on your computer.

To run it on a NAS, see [docs/deploy.md](docs/deploy.md).

## Settings

| Name | Where | Purpose |
| --- | --- | --- |
| `LISTEN_ADDR` | environment | Address to listen on. Default `127.0.0.1:8080`. |
| `SECRETS_DIR` | environment | Folder with the files below. Default `secrets`. |
| `UNIFI_URL` | environment | Address of the console, `https` only. |
| `ALLOW_WRITES` | environment | Optional. Set `true` to enable two-step `unifi_plan_write` / `unifi_apply_write` tools. Default `false`. |
| `mcp_token` | secrets folder | Token that MCP clients must send. At least 32 characters. |
| `unifi_api_key` | secrets folder | API key created on the console. |
| `upstream_ca.pem` | secrets folder | Optional. Certificate to trust if the console uses a self-signed one. |

## Security

- Every MCP request needs the token. Only `/healthz` is open, and it reveals nothing.
- The server is read-only by default (`ALLOW_WRITES=false`). Take a fresh UniFi console backup and keep direct LAN access available before enabling `ALLOW_WRITES=true`.
- Do not expose it to the internet.
- `tools/privacycheck` and gitleaks run before each commit and in CI, to keep credentials and details of real networks out of the repository.
- CI also runs CodeQL, `govulncheck`, `gosec`, and Trivy (config + container image) scans on every push, PR, and weekly schedule.
- Dependabot checks Go modules, GitHub Actions, and Docker base images weekly in grouped minor/patch PRs with a 7-day release cooldown. Passing minor/patch/security PRs auto-merge into `main` (while major bumps are held for review), triggering an automatic SemVer release and signed/attested GHCR image build (starting at `v1.0.0`).
- For reporting security vulnerabilities, see [SECURITY.md](SECURITY.md).
