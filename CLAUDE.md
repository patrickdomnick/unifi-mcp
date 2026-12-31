# unifi-mcp

MCP server in Go for a local UniFi console. It runs as a container on a Synology NAS, reachable only from the home network. `synology-mcp` is its sister project; the two share a structure but no code.

## Commands

- Test: `go test ./...`
- Same checks as CI: `gofmt -l .`, `go mod tidy -diff`, `go vet ./...`, `go run ./tools/privacycheck`
- Run: `go run ./cmd/unifi-mcp` (needs `secrets/mcp_token`)
- Enable the commit hook once per clone: `git config core.hooksPath .githooks`

## Layout

- `cmd/unifi-mcp`: startup, shutdown and the container health check
- `internal/config`: environment settings and credential files. `upstream.go` lists what UniFi needs.
- `internal/unifi`: UniFi client, endpoint catalogue, response sanitizer, paging, shortcut helpers, and opt-in two-step write planning
- `internal/server`: token check and MCP tools
- `tools/privacycheck`: finds real network details in files or history

## Rules

**Private data.** The repository is public, including its history.
- Never commit anything taken from a real system: names, serial numbers, MAC or IP addresses, hostnames, usernames, captured responses. Captures go in `/captures`, which git ignores.
- Write test data by hand. Use 192.0.2.x, 198.51.100.x, 203.0.113.x, MACs starting 00:00:5e:00:53 and example.com.
- Do not weaken `privacycheck` or skip the hook to get a commit through.

**Credentials.** The user enters them with `scripts/setup-secrets.ps1`.
- Never open, print or ask for the contents of `secrets/`.
- Keep credentials in `config.Secret`, and call `Reveal` only where the value is sent.
- Never put them in URLs, logs, errors or tool results. Filter them out of upstream responses too.

**Changes to the console.** The server is read-only by default (`ALLOW_WRITES=false`).
- Enforce read-only in `internal/unifi` (`unifi_call` refuses write endpoints even when `ALLOW_WRITES=true`). Tool annotations are only hints.
- Opt-in writes (`ALLOW_WRITES=true`) use two steps against a curated allowlist: `unifi_plan_write` validates and returns a single-use `plan_id` (5-minute TTL) with resolved path, sanitized body, and risk note; `unifi_apply_write` executes that `plan_id` after explicit user approval.
- Before the first change to a real console, take a fresh UniFi console backup and keep a direct way into the console/LAN that does not depend on the NAS: a bad network change can cut off the NAS and this server with it.

## Design

A few general tools instead of hundreds:
1. search the endpoint catalogue
2. describe one endpoint
3. call a read endpoint, with limits on response size and paging
4. a few shortcuts for frequent questions

## UniFi API notes

Confirmed against a local UniFi Network 11 console:
- The official local Integration API is under `/proxy/network/integration/v1/` and uses an `X-API-KEY` header. Official `v1` endpoints paginate with `offset`/`limit`/`totalCount` and support `filter`.
- The internal APIs under `/proxy/network/api/s/{site}/` (`legacy`) and `/proxy/network/v2/api/site/{site}/` (`v2`) also accept `X-API-KEY`. Prefer the official `v1` API where both work. Note that `legacy` `stat/alarm` and `stat/event` return 404 on Network 11; system logs are queried via `POST /proxy/network/v2/api/site/{site}/system-log/all`.
- Only `GET` counts as a read, plus explicitly allowlisted read-only `POST` endpoints (`v2.system_log.query`). Enforce this in `internal/unifi` as well as in tool annotations.
- Upstream responses contain sensitive fields (`x_passphrase`, `x_iapp_key`, `x_authkey`, `syslog_key`, `private_preshared_keys`, etc.) that `internal/unifi.Sanitize` scrubs before returning results.
- `legacy` `stat/routing` and `stat/dpi` answer 200 but stay empty on Network 11.1, so they are not in the catalogue.
- The system log pages by page number. `querySystemLog` turns `offset` and `limit` into pages.
- `v2` client lists use the MAC address as `id`. `v1.clients.get` needs the ID from `v1.clients.list`; `legacy.rest.users.*` needs `user_id`.
- In internal responses, fields ending in `-r` are bytes per second.
- `update_available` in `stat/sysinfo` stays false while the console offers updates. No path under `/proxy/network/` with the real state is known.
- The console usually has a self-signed certificate (or a domain certificate). Trust self-signed setups through `upstream_ca.pem`; never turn verification off.
