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
   `internal/mcpserver` with the twelve tools.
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
- **Sign out** ends the session on the server and only then shows the signed-out
  screen (if the server does not confirm, the app says it failed). It also sets a
  cookie, so the next login sends `prompt=login&max_age=0` and the identity provider
  asks for the passkey or password again (a shared phone); a first visit or an
  expired session still uses single sign-on. The cookie is cleared by the next
  successful login.
- **Language:** answers use the `language` of the call, else the default
  (`DEFAULT_LANGUAGE`, `de`); a category without a name in it falls back to the
  default, then to any name.
- **Limits:** 50 items or names per call (200 names for `order`), 100 operations per sync, 100
  categories. Adding is refused (with what to do) when there are more than 500
  open or 500 bought items; ticking, undoing and removing are never refused
  for size, so a queued tick is not lost.
- **Queued operations match exactly:** an operation from the web app's queue
  (`check`, `uncheck`, `remove`, `update`, `order` over `POST /api/v1/sync`) names an item the phone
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

### Login (ADR-0029)

`AUTH_MODE=oidc` (the production mode) logs the web app in with an OpenID
Connect provider (Pocket ID): authorization code flow with PKCE (S256), `state`
cookie and nonce, checked with `go-oidc`. Only accounts in the group
`OIDC_GROUP` (default `shopping`, read from the ID token's `OIDC_GROUPS_CLAIM`,
else from userinfo) get a session; others see a refusal page and no session.
Sessions are server-side (cookie `shopping_session`, only the hash is stored,
30 days, table `session`). Writes must be JSON from the same origin
(`auth.WriteGuard`). An account in the group but without a household can only
redeem an invite (`/invite/<code>` in the web app); the first login on an empty
service becomes the owner.

**Signing out.** `POST /auth/logout` deletes the server session and the cookie,
and the web app shows the signed-out screen only after the server confirmed
(204 or 200). Two modes, by `OIDC_POST_LOGOUT_REDIRECT_URL`:

- *Set* (for example `https://shopping.example/`): the provider's session is
  ended too (RP-initiated logout). The service keeps the ID token of the login
  with the session (column `session.id_token`, only used as `id_token_hint`),
  reads `end_session_endpoint` from the provider's discovery document and answers
  the logout with `{"redirect": "<end_session_endpoint>?id_token_hint=…&client_id=…&post_logout_redirect_uri=…"}`;
  the app goes there and the provider sends the browser back to the URL. That
  URL **must be registered at the provider**: in Pocket ID, the client's
  *Logout callback URLs* (General, Advanced, Sign-out), exactly this value. If it is
  not registered, Pocket ID stays on its own "Sign out?" page and the person stays
  signed in at Pocket ID (the app is signed out anyway).
- *Empty* (default), or the provider's discovery has no `end_session_endpoint`:
  only this app's session ends, and a cookie makes the next login send
  `prompt=login&max_age=0`, so the provider asks for the passkey or password again.

After either, a reload shows the signed-out screen until the person taps Sign in;
nothing logs in by itself.

**MCP identity** (`MCP_IDENTITY`): `jwt` (default) checks the Bearer token
against the provider (issuer, signature, audience `MCP_AUDIENCE`) and maps its
subject to the member; `header` trusts the subject in `MCP_SUBJECT_HEADER` set by
a gateway in front (only behind one that strips it from outside); `subject`
treats every MCP call as the fixed `MCP_SUBJECT` (a stop-gap while the gateway
forwards no identity). A subject that is no member gets a tool error telling
the person to ask for an invite link.

`AUTH_MODE=dev` makes every call a fixed account (`DEV_SUBJECT`, `DEV_NAME`)
for local development only. `go run ./cmd/fakeidp -user sub:Name:group` is a
fake provider for local runs and tests (never for production).

### Category management (ADR-0029)

Four calls change a household's categories, as MCP tools and as `POST`
operations of the API (`/api/v1/categories/rename`, `remove-name`, `delete`,
`merge`); all are idempotent (a repeat answers `unchanged`):

- `rename_category`: replace a name or alias in one language; a name that
  belongs to another category is refused.
- `remove_category_name`: the last name of a category, and the last name in the
  household's language, cannot be removed.
- `delete_category`: without `confirm` it only previews (counts of open and
  bought items); with it, open items fall back to no category and bought items
  keep their history without one.
- `merge_categories`: items and names move into the other category, which
  includes private items of other members that the caller cannot see.

The web app manages them in the account screen (category button): names per language, rename, add or remove names, merge, and delete with the count of affected items shown first.

## Code layout

| Path | Contents |
| :--- | :--- |
| `internal/shopping` | Domain: values (`Name`, `Quantity`, `Label`, `Language`, `Date`, `CategoryID`, `CategoryRef`, `OpID`), entities (`Item`, `Category`, `Shop`), the `Service`, `Sync`, `Accounts` and `Retention` use cases (`Household`, `Member`, `Caller`, invites) and the `ShoppingList` / `OnceList` / `Directory` / `Archive` ports |
| `internal/auth` | Transport side of identity: OIDC login and sessions, the write guard, MCP identity modes, dev mode; `fakeidp/` is a fake provider for tests |
| `internal/sqlite` | Adapter: the `OnceList`, `Directory` and `Archive` ports on a SQLite file with the tables `items`, `category`, `category_name`, `household`, `member`, `invite`, `applied_ops`; migrations in `migrate.go`; `Backup` writes a consistent copy (`VACUUM INTO`), which opened as the database is the restore |
| `internal/httpapi` | Transport: the HTTP API of `api/openapi.yaml` on the use cases (`Service`, `Sync`); `gen/` is generated by oapi-codegen and never edited |
| `internal/mcpserver` | Transport: the MCP endpoint with the twelve tools on `shopping.Service`; `api/mcp-tools.json` is the `tools/list` snapshot (`go test ./cmd/shopping -update`) |
| `internal/webapp` | The web app (PWA), embedded and served at `/` on the API port: `static/` holds the files (no build step), `state.js` the pure list, queue, sign-out and language logic, `texts.js` the list screen texts (a test keeps German and English in step), `account.js` the account, member and invite screen; `state.test.js`, `texts.test.js` and `static/account.test.js` test them |
| `internal/config` | Environment configuration |
| `api/openapi.yaml` | The API, spec first |
| `internal/shopping/shoppingtest` | In-memory store and clock for tests |
| `cmd/shopping` | Thin `main` |

## HTTP API

With `AUTH_MODE=oidc` every call needs a session (see Login above); in `dev`
mode there is none. A write must be `application/json` and must not come from another origin
(`Origin` and `Sec-Fetch-Site`), so a web page of another site cannot write to it.

- `GET /api/v1/list?category=&on_or_before=&language=&include_bought=` returns
  the open items grouped by category (display name in `language` plus the ID),
  in the household's own order inside a group (see List order), overdue ones
  marked, and the bought ones on request.
  `category` is a name or alias in any language, or the ID; `on_or_before` also
  returns the undated items.
- `GET /api/v1/categories?language=` returns the categories with ID, display
  name and aliases.
- `POST /api/v1/sync` applies a queue of operations (`add`, `check`, `uncheck`,
  `remove`, `update`, `order`, `clear`), each with an ID the client chose, and returns one result per
  operation and the list including the bought items. An operation is applied
  at most once, ever (the last 10000 IDs are remembered), so a client that
  lost the answer sends the whole queue again; the repeats come back as
  `duplicate`. A wrong operation is `rejected` and does not stop the others.
  1 to 100 operations per call. `add` takes `{name, quantity?, category?,
  buy_on?}`; an unknown category is reported as `unknown_category` and the item
  gets none. For a changed quantity, category or buy-on date the later
  operation wins: `add` for an open name replaces them. `uncheck` puts
  a bought item back on the list (the undo of `check`; the name is open then, so
  repeating it changes nothing). `update` sets `changes` (`category`,
  `buy_on`, `quantity`; a field that is absent stays, an empty one clears) on the
  open items of 1 to 50 exact `names`; the phone uses it to change several items at
  once. `order` puts the open items of 1 to 200 exact `names` in that order (see
  List order).
- `GET /healthz` answers `ok`.

| Variable | Default | Meaning |
| :--- | :--- | :--- |
| `SHOPPING_ADDR` | `:8080` | Where the HTTP API listens |
| `SHOPPING_MCP_ADDR` | `:8081` | Where the MCP endpoint (`/mcp`) listens; must differ |
| `DATA_DIR` | `data` | The database is `$DATA_DIR/shopping.db` |
| `AUTH_MODE` | required | `oidc` (login) or `dev` (one fixed account, local development only) |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` / `OIDC_CLIENT_SECRET_FILE`, `PUBLIC_URL` | required for `oidc` | The provider and this service's public base URL (callback `PUBLIC_URL/auth/callback`); the secret is never logged |
| `OIDC_POST_LOGOUT_REDIRECT_URL` | empty | Turns on signing out at the provider too; where it sends the browser back to (register it as the client's logout callback URL) |
| `OIDC_GROUP`, `OIDC_GROUPS_CLAIM` | `shopping`, `groups` | The access group and the claim that lists groups |
| `MCP_IDENTITY`, `MCP_AUDIENCE`, `MCP_SUBJECT_HEADER`, `MCP_SUBJECT` | `jwt`, –, `X-Authenticated-Subject`, – | MCP identity mode and its settings (`jwt` needs the audience) |
| `DEV_SUBJECT`, `DEV_NAME` | `dev`, `Dev` | The account of `AUTH_MODE=dev` |
| `DEFAULT_LANGUAGE` | `de` | Language of category names when a call passes none (a household's own default is `de`) |
| `TIMEZONE` | `Europe/Berlin` | Decides what "today" is, for overdue dates |

After changing the spec, run `go generate ./...`; CI fails if the generated
code is out of date.

### List order

The household has one manual order of its open items, the "shop route". Every
item has a `position` (migration 4); only the order of positions means
something and no API ever shows a number.

- A new item gets the next position when it is stored, so it goes to the end of
  its category. Existing items keep what the list showed before the migration
  (category, then date with the undated last).
- Inside a category the list, `list_items` and the web app show items by
  position. The date is shown, but it does not sort.
- `order` takes the names of a group in the order they should have. The named items
  take, in that order, the positions they hold now; every item that is not
  named keeps its position. So repeating it changes nothing (and it is applied
  once per operation ID anyway), a queue sent twice is harmless, and two members
  who sort the same category end in the order of the later operation.
- **Private items:** a member sends and receives only the items they may see.
  `order` can only name those, and the positions of what a member cannot see do
  not move, so nobody learns the position, the existence or the count of a private
  item of someone else. A private item can sit between two shared ones only in
  its owner's view, never as a gap in anyone else's.
- The web app sorts in "Sort" mode (drag by the handle, or up and down buttons
  that work without dragging), plus an A-Z action per group. Taps on up and down
  in a row replace the order not sent yet instead of queueing one operation each.

## Web app

`/` on the API port is a small installable page for use in the shop. Open it
once with signal and add it to the home screen; after that it opens without
signal (a service worker caches the app's files, named by a hash of them, so a
new version replaces the old one).

- It keeps the last list and the categories from the server and a **queue of
  changes** in the phone's local storage. A tap on an item (bought), the ×
  (remove), adding items and "Clear bought" apply at once to what you see and
  join the queue.
- **The list has the whole screen** and scrolls as a normal page; the counts
  are in the tabs and in a line above the list, and the "Bought" section at the
  end opens and closes and can be reached to the last row.
- **Adding:** the + at the top right opens the add sheet (name, quantity,
  category, buy-on day with chips Today, Tomorrow, a date or any day, and "Only
  for me"). Category and day start as the open category tab and the day filter
  (else as last used). The sheet stays open after "Add": name and quantity are
  cleared, category, day and the private flag stay, so several items go in
  one after another. Pasted lines or comma separated names make several items with the
  same settings (the quantity only goes to a single item). "Done" closes it.
- **Select:** the Select button, or a long press on an item, picks several
  items; a bar sets their date, category, bought or deletes them in one go.
  These are the `update`, `check` and `remove` operations in parts of 50, so
  they work offline like everything else.
- **Sort:** the Sort button shows a handle and up/down buttons per item to sort
  the route by hand (see List order), and A-Z.
- **Signed out shows nothing:** when the API answers 401, or after "Sign out",
  the list and the categories are wiped from the phone at once and only the
  sign-in screen is left (no items, counts or names; select and sort mode, the add sheet and the pickers are closed too). The unsent queue stays,
  unseen, and goes out after the next sign-in. The local copy belongs to the
  account (subject and household of `/api/v1/me`): it is checked before anything
  is sent or shown, and a copy of another account, or one from before accounts were
  recorded, is dropped, so a second person on the same browser never sees the
  first one's list. Offline, the app opens from the copy only if a valid session
  was seen on this phone. The service worker never caches `/api/` or `/auth/`.
- **Language:** the screen uses the language the server says (`/api/v1/me`: the
  member's own, else the household's; kept in local storage so the start without
  signal has it). The phone's language is used only for an account with no household
  yet, else German. A newer service worker taking over reloads the page once, so a
  cached old shell does not stay on screen. Changing it reloads the page, so texts, dates and category
  names change at once.
- **Keyboard:** the add sheet is as tall as the room above the on-screen keyboard
  (`interactive-widget=resizes-content` and the visual viewport): its title with
  Done and its Add button stay in view, the fields in between scroll, and Enter on
  the keyboard adds and keeps the sheet open.
- **Hidden by the filter:** when the day filter keeps everything out, the list says "Nothing for today. 3 later." with a big "Show all" button, and the tabs show both numbers (`0/3`: shown / open).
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
| `list_items` | Read-only. Open items by category (name in `language`, plus the ID), in the household's order inside a category, overdue marked; `category`, `on_or_before` (also returns undated items) and `include_bought` |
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

Run locally with one fixed account (never in production). The service exposes no Prometheus metrics.

```bash
AUTH_MODE=dev go run ./cmd/shopping
```

```bash
go vet ./... && go test -race ./...
```

The web app's logic has tests for Node 22 or later (no packages needed):

```bash
node --test internal/webapp/state.test.js internal/webapp/static/account.test.js internal/webapp/static/categories.test.js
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

## License

Apache License 2.0, see [LICENSE](LICENSE).
