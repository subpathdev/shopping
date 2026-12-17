# shopping

The shopping list service (ADR-0027 in the private notes): the list in SQLite,
an HTTP API (OpenAPI first), an offline-first web app (PWA) for the shop, and
MCP tools so Claude (chat, voice, Code) uses the same list.

Status: the domain is in place; storage, API, MCP tools and the web app are not.

## Plan

The decision is ADR-0027 (accepted; the service, eight tools, categories with
names per language) and ADR-0028 (HTTP API and offline-first PWA).

1. Domain `internal/shopping` (done): item and category values, the rules
   (open names are unique, matching, categories by name, alias or ID in any
   language, buy-on dates), the `Service` use cases for the eight tools, the
   `Sync` use case for queued operations, and the `ShoppingList` port.
2. Adapter `internal/sqlite`: the port on a SQLite file with a seed migration,
   a backup and a tested restore (ADR-0007).
3. Transports: `internal/httpapi` from an OpenAPI spec, and `internal/mcpserver`
   with the eight tools.
4. The PWA in `internal/webapp`: installable, keeps a local copy and a queue of
   changes, and syncs when there is signal again.
5. Dockerfile, image and release jobs in CI, Pocket ID API and gateway routes
   in the lab repos.

## Domain rules (ADR-0027)

- **One items table:** an item has a name, a quantity (free text), a category
  (or none yet), a buy-on date (or none) and a status: open, bought, archived.
  A list is a view: the open items of a category, optionally due by a day.
- **Duplicates:** an open name (ignoring case and spacing) exists once. Adding
  it again reports `already_listed`; a quantity, category or date passed with it
  replaces the old one (`updated`). Bought and archived items don't count.
- **Matching** of item names for `check_items`, `update_items`, `remove_items`:
  an exact name wins, otherwise a unique substring. A name that fits several
  items (`ambiguous`, with the candidates) or none (`not_found`) changes
  nothing; the other names of the call still apply. Names are matched against
  the list as it was at the start of the call, so their order does not matter.
- **Categories** are integer IDs (never reused) with names per language tag;
  the first name of a language is its display name, the others are aliases. A
  category is given by a name or alias in any language (exact, ignoring case)
  or by its ID. A name belongs to one category only; `save_category` refuses a
  collision. Item names are not translated.
- **Unknown category:** `add_items` still adds the item, without a category,
  and reports `unknown_category` with the known ones; `update_items` changes
  nothing for that item. Only `save_category` creates a category.
- **Language:** answers use the `language` of the call, else the default
  (`DEFAULT_LANGUAGE`, `de`); a category without a name in it falls back to the
  default, then to any name.
- **Limits:** 50 items or names per call, 100 operations per sync, 500 open and
  500 bought items, 100 categories.
- **`clear_bought`** archives (hides) bought items, optionally of one category;
  the history stays in the database.

## Code layout

| Path | Contents |
| :--- | :--- |
| `internal/shopping` | Domain: values (`Name`, `Quantity`, `Label`, `Language`, `Date`, `CategoryID`, `CategoryRef`, `OpID`), entities (`Item`, `Category`, `Shop`), the `Service` and `Sync` use cases and the `ShoppingList` / `OnceList` ports |
| `internal/shopping/shoppingtest` | In-memory store and clock for tests |
| `cmd/shopping` | Thin `main` |

## Development

```bash
go vet ./... && go test -race ./...
```
