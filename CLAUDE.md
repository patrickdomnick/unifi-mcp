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
- `internal/server`: token check and MCP tools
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

## UniFi API notes

Starting points from general knowledge. Confirm each against the real console before relying on it.
- The official local API is under `/proxy/network/integration/v1/` and uses an `X-API-KEY` header. The Network application's Integrations page documents the installed version.
- The older internal API is under `/proxy/network/api/s/{site}/` and `/proxy/network/v2/api/site/{site}/`. It covers more, but is undocumented and changes between versions. Prefer the official API where both work. Check whether the API key is accepted here, too.
- Only `GET` counts as a read. Some internal `POST` endpoints only read data; allow those one by one.
- The console usually has a self-signed certificate. Trust it through `upstream_ca.pem`; never turn verification off.
