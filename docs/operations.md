# Running it

## Configuration

Environment variables; the table is under **HTTP API** in the [README](https://github.com/subpathdev/shopping/blob/main/README.md). `AUTH_MODE` is required.

| Port | Serves |
| :--- | :--- |
| 8080 | Web app, HTTP API, login, `/healthz` |
| 8081 | MCP at `/mcp` |

## Login

`AUTH_MODE=oidc` signs web users in with an OpenID Connect provider; only members of the group `OIDC_GROUP` get a session. `MCP_IDENTITY` decides how an MCP call's account is found (`jwt` checks the bearer token itself). `AUTH_MODE=dev` is one fixed account for local development only. Details: **Login** in the [README](https://github.com/subpathdev/shopping/blob/main/README.md).

## State, health and metrics

The database is `$DATA_DIR/shopping.db`. A backup is a consistent copy (`VACUUM INTO`); opening it as the database is the restore. `/healthz` answers `ok`. The service exposes no Prometheus metrics.

## Run and test locally

```bash
AUTH_MODE=dev go run ./cmd/shopping
```

```bash
go vet ./... && go test -race ./...
```

```bash
node --test internal/webapp/state.test.js internal/webapp/static/account.test.js internal/webapp/static/categories.test.js
```
