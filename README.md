# shopping

The shopping list service (ADR-0027 in the private notes): the list in SQLite,
an HTTP API (OpenAPI first), an offline-first web app (PWA) for the shop, and
MCP tools so Claude (chat, voice, Code) uses the same list.

Status: domain and SQLite adapter are in place; API, MCP tools and the web app are not.

## Plan

The decision is ADR-0027 (accepted; the service, eight tools, categories with
names per language) and ADR-0028 (HTTP API and offline-first PWA).

1. Domain `internal/shopping` (done): item and category values, the rules
   (open names are unique, matching, categories by name, alias or ID in any
   language, buy-on dates), the `Service` use cases for the eight tools, the
   `Sync` use case for queued operations, and the `ShoppingList` port.
2. Adapter `internal/sqlite` (done): the port on a SQLite file (pure Go driver,
   one transaction per change, versioned migrations with the seed categories),
   with `Backup` and a tested restore (ADR-0007).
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

## Storage (ADR-0027, ADR-0007)

One SQLite file, `$DATA_DIR/shopping.db`. Migrations are versioned in
`PRAGMA user_version`; the first creates the tables and seeds the categories
1 supermarket (de: Supermarkt, Aldi, Rewe, Lidl; en: supermarket, grocery
store), 2 drugstore (Drogerie, dm, Rossmann), 3 furniture (Möbelhaus, Ikea;
furniture store, Ikea), 4 hardware (Baumarkt) and 5 pharmacy (Apotheke), with
English names added for the last three. A database from a newer version is
refused. The seed is data, not code: names are changed by voice
(`save_category`), never by a new migration.

- `items`: `name`, `quantity`, `category_id`, `buy_on`, `status` (open, bought,
  archived), `added_at`, `bought_at`, `archived_at`. A unique index allows one
  open item per name (ignoring case); `remove_items` deletes, `clear_bought`
  archives, which keeps the history.
- `category` (integer, AUTOINCREMENT, never reused) and `category_name`
  (language tag, position, display flag, name; a name is unique per language).
- `applied_ops`: the last 10 000 operation IDs of clients (ADR-0028).

**Backup and loss (ADR-0007):** `Backup` writes a consistent snapshot with
`VACUUM INTO`; opening the copy as the database is the restore (tested). The
shared off-node backup is still the open follow-up of ADR-0007, so until it
exists the data lives on one disk. Losing the database loses the open items and
the history, which is accepted as low impact.

## Code layout

| Path | Contents |
| :--- | :--- |
| `internal/shopping` | Domain: values (`Name`, `Quantity`, `Label`, `Language`, `Date`, `CategoryID`, `CategoryRef`, `OpID`), entities (`Item`, `Category`, `Shop`), the `Service` and `Sync` use cases and the `ShoppingList` / `OnceList` ports |
| `internal/sqlite` | Adapter: the `OnceList` port on a SQLite file with the tables `items`, `category`, `category_name`, `applied_ops`; migrations in `migrate.go`; `Backup` writes a consistent copy (`VACUUM INTO`), which opened as the database is the restore |
| `internal/shopping/shoppingtest` | In-memory store and clock for tests |
| `cmd/shopping` | Thin `main` |

## Development

```bash
go vet ./... && go test -race ./...
```
