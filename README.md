# shopping

The shopping list service (ADR-0027 in the private notes): the list in SQLite,
an HTTP API (OpenAPI first), an offline-first web app (PWA) for the shop, and
MCP tools so Claude (chat, voice, Code) uses the same list.

Status: scaffold only. Nothing here serves a list yet.

## Plan

1. Domain `internal/shopping`: item values, duplicate and matching rules, the
   `Service` use cases and the `ShoppingList` port. Taken from the first version
   in the `notes-mcp` branch `feat/shopping-list-tools`, without its
   Git/Markdown parts.
2. Adapter `internal/sqlite`: the port on a SQLite file, with a backup and a
   tested restore (ADR-0007).
3. Transport `internal/httpapi` from an OpenAPI spec, and `internal/mcp` with
   `add_items`, `list_items`, `check_items`, `remove_items`, `clear_checked`.
4. The PWA in `web/`: installable, keeps a local copy and a queue of ticks and
   adds, and syncs when there is signal again.
5. Dockerfile, image and release jobs in CI, Pocket ID API and gateway routes
   in the lab repos.

## Development

```bash
go vet ./... && go test -race ./...
```
