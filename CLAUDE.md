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
- `internal/unifi`: read-only client. `client.go` holds the request guard, `catalogue.go` the endpoint list, `read.go` the calls and paging, `redact.go` the removal of credentials, `schema.go` the response outlines.
- `internal/server`: token check and MCP tools (`tools.go`)
- `internal/fakeconsole`: made-up console for tests
- `tools/privacycheck`: finds real network details in files or history

## Rules

**Private data.** The repository is meant to become public, including its history.
- Never commit anything taken from a real system: names, serial numbers, MAC or IP addresses, hostnames, usernames, captured responses. Captures go in `/captures`, which git ignores.
- Write test data by hand. Use 192.0.2.x, 198.51.100.x, 203.0.113.x, MACs starting 00:00:5e:00:53 and example.com.
- Do not weaken `privacycheck` or skip the hook to get a commit through.

**Credentials.** The user enters them with `scripts/setup-secrets.ps1`.
- Never open, print or ask for the contents of `secrets/`.
- Keep credentials in `config.Secret`, and call `Reveal` only where the value is sent.
- Never put them in URLs, logs, errors or tool results. Filter them out of upstream responses too.

**Changes to the console.** The server is read-only until the user says otherwise.
- Enforce this in the client code, with anything not known to be a read refused. Tool annotations are only hints.
- Tools that change things come later, off by default, in two steps: one tool returns the exact request and an ID, a second applies that ID after the user approves.
- Before the first change to a real console, the user needs a fresh backup and a way in that does not depend on the NAS: a bad network change can cut off the NAS and this server with it.

## Design

A few general tools instead of hundreds:
1. search the endpoint catalogue
2. describe one endpoint
3. call a read endpoint, with limits on response size and paging
4. a few shortcuts for frequent questions

Built: 1 to 3. The shortcuts are still open.

## UniFi API notes

Checked on 2026-12-18 against Ubiquiti's documentation for Network 11.1.61 (https://developer.ui.com/network, which has a page and an `openapi.json` per version):
- The official local API is under `/proxy/network/integration/v1/` and uses an `X-API-KEY` header.
- It has 79 operations, 43 of them reads. All reads are `GET`, and no `POST` only reads.
- Lists take `offset`, `limit` (default 25, maximum 200; vouchers 100 and 1000) and often `filter`, and return `offset`, `limit`, `count`, `totalCount` and `data`.
- Errors are JSON with `code` and `message`.
- `getWifiBroadcastDetails` returns WiFi passwords in plain text. `redact.go` removes them.
- Subtypes refer to their parent schema, not the other way round. Follow `discriminator.mapping` or their fields are missed.
- It has no port forwards, event log, or traffic and client history.

Not official or not confirmed. Check each against the real console:
- The console serves its own OpenAPI document at `/proxy/network/api-docs/integration.json`. This comes from a community project; the catalogue depends on it.
- The console's certificate is self-signed and may not cover its IP address. Trust it through `upstream_ca.pem` and set `UNIFI_TLS_NAME` if needed; never turn verification off.
- Local API keys are created in the Network application under Settings > Control Plane > Integrations. Ubiquiti's page only describes keys from unifi.ui.com. The API document mentions read-only keys; use one if the console offers it.
- The older internal API is under `/proxy/network/api/s/{site}/` and `/proxy/network/v2/api/site/{site}/`. It covers more, but is undocumented and changes between versions. Whether it accepts the API key is unknown. The client refuses these paths; allow reads one by one if a shortcut needs them.
