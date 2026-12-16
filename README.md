# shopping

The shopping list service (ADR-0027 in the private notes): the list in SQLite,
an HTTP API (OpenAPI first), an offline-first web app (PWA) for the shop, and
MCP tools so Claude (chat, voice, Code) uses the same list.

Status: domain and SQLite adapter are in place; API, MCP tools and the web app are not.

## Plan

1. Domain `internal/shopping` (done): item values, duplicate and matching
   rules, the `Service` use cases and the `ShoppingList` port. Taken from the
   first version in the `notes-mcp` branch `feat/shopping-list-tools`, without
   its Git and Markdown parts (no client name, no commit message; a result says
   `Changed`).
2. Adapter `internal/sqlite` (done): the port on a SQLite file (pure Go driver,
   one transaction per change), with `Backup` and a tested restore (ADR-0007).
3. Transport `internal/httpapi` from an OpenAPI spec, and `internal/mcp` with
   `add_items`, `list_items`, `check_items`, `remove_items`, `clear_checked`.
4. The PWA in `web/`: installable, keeps a local copy and a queue of ticks and
   adds, and syncs when there is signal again.
5. Dockerfile, image and release jobs in CI, Pocket ID API and gateway routes
   in the lab repos.

## Code layout

| Path | Contents |
| :--- | :--- |
| `internal/shopping` | Domain: `Name`, `Quantity`, `Category`, `Item`, `List`, the `Service` and the `ShoppingList` port; matching and duplicate rules |
| `internal/sqlite` | Adapter: the `ShoppingList` port on a SQLite file; `Backup` writes a consistent copy (`VACUUM INTO`), which opened as the database is the restore |
| `cmd/shopping` | Thin `main` |

## Development

```bash
go vet ./... && go test -race ./...
```
