# shopping

The shopping list service (ADR-0027 in the private notes): the list in SQLite,
an HTTP API (OpenAPI first), an offline-first web app (PWA) for the shop, and
MCP tools so Claude (chat, voice, Code) uses the same list.

Status: domain, SQLite adapter, HTTP API, MCP tools, the web app, the Dockerfile and the release job are in place and the service runs in the home lab. ADR-0029 (households, login, category management) is being added on top.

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
3. Transports (done): `internal/httpapi` from an OpenAPI spec, and
   `internal/mcpserver` with the eight tools.
4. The PWA in `internal/webapp` (done): installable, keeps a local copy and a
   queue of changes, and syncs when there is signal again.
5. Dockerfile, image and release jobs in CI (done); Pocket ID API and gateway
   routes in the lab repos.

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
- **Limits:** 50 items or names per call, 100 operations per sync, 100
  categories. Adding is refused (with what to do) when there are more than 500
  open or 500 bought items; ticking, undoing and removing are never refused
  for size, so a queued tick is not lost.
- **Queued operations match exactly:** an operation from the web app's queue
  (`check`, `uncheck`, `remove` over `POST /api/v1/sync`) names an item the phone
  saw, so it matches the exact name only (ignoring case), never a part of
  another name. The forgiving substring rule is for people and Claude.
- **`clear_bought`** archives (hides) bought items, optionally of one category;
  the history stays in the database.

## Households and members (ADR-0029)

A **household** owns the items and categories; accounts are **members** of
exactly one household (roles `owner` and `member`). Every use case and every
query is scoped to the household (and, for private items, the member) of the
**caller** that the transport puts into the request context after login or
token check; a call without one is refused (`not signed in`). Several households
live side by side and never see each other.

- **Language:** each member has an own language; the household has a default
  (`de`). A call's `language` wins, then the member's, then the household's.
- **`added_by` / `bought_by`** are recorded per item and shown by name.
- **Private items:** an item added with `private` is visible and changeable only
  by the member who added it (lists, counts, MCP, matching by name); only the
  adder can change the flag (`not_yours` otherwise). A private and a public open
  item of one name may exist side by side. Removing a member deletes the private
  items only that member could see.
- **Invites:** a member makes an invite link (single use, 7 days, only the
  SHA-256 of the code is stored). An owner can also make a *household* invite,
  which gives the account a household of its own (seeded with the five default
  categories). The first account to sign in on a migrated or fresh database
  becomes the owner of household 1 ("Zuhause", default language `de`), which holds
  everything that existed before ADR-0029. An owner can remove members (not the
  last owner) and delete the household.
- **Archive retention:** archived items (`clear_bought`) are deleted for good 30
  days after they were archived, by a job in the service (at start, then hourly);
  the count goes into a log line. Open and bought items are never touched.
- Until PR "login" (this branch), `AUTH_MODE=dev` makes every call a fixed
  account (`DEV_SUBJECT`, `DEV_NAME`). It is for local development only and the
  service refuses to start without an `AUTH_MODE`.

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
- Migration 2 (ADR-0029) adds `household`, `member` and `invite`, and
  `household_id` to `category`, `category_name` and `items` (plus `added_by`,
  `bought_by`, `private` on items). Everything that existed moves into
  household 1. Columns are added in place, so no id changes and the AUTOINCREMENT
  counters keep their values (ids are never reused). Triggers keep an item and its
  category in one household; the unique indexes (open item name, category name)
  are per household. A test builds a version-1 database, migrates it and checks
  items, history, ids and the first login claiming household 1. It is not yet
  run on a copy of the real file (that lives only on the cluster, see
  the deployment notes).

**Backup and loss (ADR-0007):** `Backup` writes a consistent snapshot with
`VACUUM INTO`; opening the copy as the database is the restore (tested). The
shared off-node backup is still the open follow-up of ADR-0007, so until it
exists the data lives on one disk. Losing the database loses the open items and
the history, which is accepted as low impact.

## Code layout

| Path | Contents |
| :--- | :--- |
| `internal/shopping` | Domain: values (`Name`, `Quantity`, `Label`, `Language`, `Date`, `CategoryID`, `CategoryRef`, `OpID`), entities (`Item`, `Category`, `Shop`), the `Service`, `Sync`, `Accounts` and `Retention` use cases (`Household`, `Member`, `Caller`, invites) and the `ShoppingList` / `OnceList` / `Directory` / `Archive` ports |
| `internal/auth` | Transport side of identity: puts the `Caller` into the request context (dev mode; login and MCP token follow) |
| `internal/sqlite` | Adapter: the `OnceList`, `Directory` and `Archive` ports on a SQLite file with the tables `items`, `category`, `category_name`, `household`, `member`, `invite`, `applied_ops`; migrations in `migrate.go`; `Backup` writes a consistent copy (`VACUUM INTO`), which opened as the database is the restore |
| `internal/httpapi` | Transport: the HTTP API of `api/openapi.yaml` on the use cases (`Service`, `Sync`); `gen/` is generated by oapi-codegen and never edited |
| `internal/mcpserver` | Transport: the MCP endpoint with the eight tools on `shopping.Service`; `api/mcp-tools.json` is the `tools/list` snapshot (`go test ./cmd/shopping -update`) |
| `internal/webapp` | The web app (PWA), embedded and served at `/` on the API port: `static/` holds the files (no build step), `state.js` the pure list and queue logic, `state.test.js` its tests |
| `internal/config` | Environment configuration |
| `api/openapi.yaml` | The API, spec first |
| `internal/shopping/shoppingtest` | In-memory store and clock for tests |
| `cmd/shopping` | Thin `main` |

## HTTP API

Until ADR-0029 is deployed the service has **no authentication of its own**,
and the web route `shopping.home.subpath.de` has no login either: anyone on the
LAN or VPN can read and change the list. What is checked in the service: a
write must be `application/json` and must not come from another origin
(`Origin` and `Sec-Fetch-Site`), so a web page of another site cannot write to it.

- `GET /api/v1/list?category=&on_or_before=&language=&include_bought=` returns
  the open items grouped by category (display name in `language` plus the ID,
  then by buy-on date, overdue ones marked), and the bought ones on request.
  `category` is a name or alias in any language, or the ID; `on_or_before` also
  returns the undated items.
- `GET /api/v1/categories?language=` returns the categories with ID, display
  name and aliases.
- `POST /api/v1/sync` applies a queue of operations (`add`, `check`, `uncheck`,
  `remove`, `clear`), each with an ID the client chose, and returns one result per
  operation and the list including the bought items. An operation is applied
  at most once, ever (the last 10000 IDs are remembered), so a client that
  lost the answer sends the whole queue again; the repeats come back as
  `duplicate`. A wrong operation is `rejected` and does not stop the others.
  1 to 100 operations per call. `add` takes `{name, quantity?, category?,
  buy_on?}`; an unknown category is reported as `unknown_category` and the item
  gets none. For a changed quantity, category or buy-on date the later
  operation wins: `add` for an open name replaces them. `uncheck` puts
  a bought item back on the list (the undo of `check`; the name is open then, so
  repeating it changes nothing). `update_items` is a tool for Claude and has
  no operation; a phone re-adds the item.
- `GET /healthz` answers `ok`.

| Variable | Default | Meaning |
| :--- | :--- | :--- |
| `SHOPPING_ADDR` | `:8080` | Where the HTTP API listens |
| `SHOPPING_MCP_ADDR` | `:8081` | Where the MCP endpoint (`/mcp`) listens; must differ |
| `DATA_DIR` | `data` | The database is `$DATA_DIR/shopping.db` |
| `AUTH_MODE` | required | `dev`: every call is made as one fixed account (local development only) |
| `DEV_SUBJECT`, `DEV_NAME` | `dev`, `Dev` | The account of `AUTH_MODE=dev` |
| `DEFAULT_LANGUAGE` | `de` | Language of category names when a call passes none (a household's own default is `de`) |
| `TIMEZONE` | `Europe/Berlin` | Decides what "today" is, for overdue dates |

After changing the spec, run `go generate ./...`; CI fails if the generated
code is out of date.

## Web app

`/` on the API port is a small installable page for use in the shop. Open it
once with signal and add it to the home screen; after that it opens without
signal (a service worker caches the app's files, named by a hash of them, so a
new version replaces the old one).

- It keeps the last list and the categories from the server and a **queue of
  changes** in the phone's local storage. A tap on an item (bought), the ×
  (remove), adding an item (name, quantity, category, buy-on date) and "Clear
  bought" apply at once to what you see and join the queue.
- **Day filter:** Today (the default each time the app opens: items due today or
  earlier, plus the undated), Tomorrow, a date (due up to it) or All, so what is
  planned for next week stays out of the shop trip. A line says how many items
  the filter hides.
- **Category tabs:** one tab per category (names in the language of the phone,
  else the default `de`) plus All and None, each with the count of open items
  that the day filter shows. Tap a tab or swipe the list sideways. On a category
  tab, new items start in that category.
- **Undo:** after a tick a toast offers "Undo", and a bought item (under the list)
  goes back with a tap; both are the `uncheck` operation and work offline. The
  × (remove) has an undo as well, which adds the item again.
- Dates are on the rows with overdue ones marked. The category select offers the
  categories the service knows; the server has the last word: an unknown
  category leaves the item without one and shows a message.
- The queue is sent to `POST /api/v1/sync` whenever there is a chance: at
  start, when the page becomes visible, when the phone goes online, after each
  change, and by tapping the status chip. Without signal it retries after 3,
  10, 30 and 60 s. Every change has an ID, so a lost answer is harmless.
- The server's list replaces the local copy after a sync, and the queue is
  laid on top, so a change made while syncing is not lost. A change the server
  refuses for good is dropped with a message.
- A bought item can be put back with a tap (it is added again as an open
  item; "Clear bought" archives the list below).
- No inline script or style: the content security policy allows only the
  app's own files and the service's own API.

Offline-first means a missing connection is harmless, but the first load and
every sync need one. The route has no login yet (see HTTP API).

## MCP tools

On `SHOPPING_MCP_ADDR`, Streamable HTTP at `/mcp`, the same rules as the API
and no authentication of its own (the gateway checks callers, and the two
ports can be routed to different clients). The eight tools of ADR-0027, all
batch calls (1 to 50 items or names):

| Tool | What it does |
| :--- | :--- |
| `add_items` | Adds `{name, quantity?, category?, buy_on?}`. An item already open is `already_listed`; a quantity, category or date passed for it replaces the old one (`updated`). An unknown category still adds the item, without one, and reports `unknown_category` with the known categories |
| `list_items` | Read-only. Open items by category (name in `language`, plus the ID), then by buy-on date, overdue marked; `category`, `on_or_before` (also returns undated items) and `include_bought` |
| `list_categories` | Read-only. The categories with ID, display name and aliases in `language` |
| `save_category` | Creates a category from `names` (language tag to names, first is the display name), or with `category` adds names, aliases or a language. A name of another category is refused |
| `check_items` | Marks matching open items as bought |
| `update_items` | Changes `category`, `buy_on` or `quantity` of matching open items; `""` clears category or date; an unknown category changes nothing and is reported. `bought: false` is the undo of `check_items`: matching bought items go back on the list (the last one bought of a name; `already_open` if the name is open); `bought: true` ticks them (`bought` is an extension of the ADR-0027 table, added for the undo) |
| `remove_items` | Deletes matching items, open or bought |
| `clear_bought` | Archives the bought items of one category or all, keeping the history |

A name for `check_items`, `update_items` and `remove_items` matches an item by
its exact name (ignoring case), otherwise as a part of exactly one item name,
against the list as it was when the call started. A name that fits several
items is `ambiguous` (with its candidates), one that fits none is `not_found`;
neither changes anything, the other names still apply. Every answer says per
item or name what happened, and `changed`.

## Development

```bash
go vet ./... && go test -race ./...
```

The web app's logic has tests for Node 22 or later (no packages needed):

```bash
node --test internal/webapp/state.test.js
```

## Image and release

`Dockerfile`: a static binary (no cgo; SQLite and time zone data are compiled
in) on alpine, running as user 65532, database in the volume `/data`, ports
8080 (API and web app) and 8081 (MCP), healthcheck on `/healthz`.

```bash
podman build -t shopping .
podman run --rm -p 8080:8080 -p 8081:8081 -v shopping-data:/data:U shopping
```

CI (`.github/workflows/ci.yaml`) tests, lints and scans every PR, and builds
the image without pushing. A push to `main` also releases: `svu` works out the
next version from the conventional commits (`feat:` minor, `fix:` patch,
`docs:`, `ci:`, `chore:` none; breaking changes are minor while 0.x), the
image `ghcr.io/subpathdev/shopping:<version>` is pushed, then the tag and the
GitHub release are created. The image goes first, so a failed push leaves no
tag and the next push retries.

## Catalog

`catalog-info.yaml` describes the service and its two APIs (MCP tools from the `api/mcp-tools.json` snapshot, HTTP from `api/openapi.yaml`) for the lab catalog (Backstage). Where it runs and its data are set in the catalog repo, not here.
