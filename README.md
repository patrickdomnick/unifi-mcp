# unifi-mcp

A small [MCP](https://modelcontextprotocol.io) server for a local UniFi console. It aims to reach everything the console's API offers through a few general tools, instead of one hand-written tool per feature.

**Status:** early. The server reads the UniFi Network application's official API. So far it has only been tested against a fake console, not a real one. Deployment to a NAS has not been tried yet.

## Tools

| Tool | Purpose |
| --- | --- |
| `search_endpoints` | Search the API of the installed UniFi version. |
| `describe_endpoint` | Show an endpoint's parameters, filters and response. |
| `read_endpoint` | Call an endpoint that only reads. |
| `server_status` | Show the server's version and which settings are missing. |

The list of endpoints comes from the console itself, so it matches the installed version.

## Run it on your computer

Requires Go (version in `go.mod`) and Git.

```powershell
git config core.hooksPath .githooks   # turns on the checks before each commit
.\scripts\setup-secrets.ps1           # asks for credentials, saves them in .\secrets
$env:UNIFI_URL = 'https://<your console>'
go run ./cmd/unifi-mcp
```

If the console uses a self-signed certificate, open it in your browser, export the certificate as PEM (Base64) and save it as `secrets\upstream_ca.pem`. If the server then reports that the certificate is for another name, set `UNIFI_TLS_NAME` to a name it lists.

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
| `UNIFI_TLS_NAME` | environment | Optional. Name to expect in the console's certificate if it does not cover the address in `UNIFI_URL`. |
| `mcp_token` | secrets folder | Token that MCP clients must send. At least 32 characters. |
| `unifi_api_key` | secrets folder | API key created on the console. |
| `upstream_ca.pem` | secrets folder | Optional. Certificate to trust if the console uses a self-signed one. |

## Security

- Every MCP request needs the token. Only `/healthz` is open, and it reveals nothing.
- The server is read-only. Its HTTP client refuses everything except `GET` requests to the official API of the configured console, and does not follow redirects.
- WiFi passwords, keys and voucher codes are removed from results, based on field names. Everything else the console returns, such as device names and addresses, goes to the MCP client.
- Do not expose it to the internet.
- `tools/privacycheck` and gitleaks run before each commit and in CI, to keep credentials and details of real networks out of the repository.
