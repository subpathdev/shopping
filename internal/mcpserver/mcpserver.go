// Package mcpserver is the MCP endpoint of the shopping list: five batch
// tools that turn calls into calls on shopping.Service (ADR-0027).
package mcpserver

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
)

const (
	instructions = "The user's shopping list. Use these tools, not tasks or notes, for things to buy. " +
		"Each item has a name, a quantity, a shop category (supermarket, drugstore, furniture store …; never a specific shop) and a buy-on date. " +
		"add_items, list_items, list_categories, save_category, check_items (cross off), update_items (also bought=false to undo a tick), remove_items and clear_bought (after a trip). " +
		"The list belongs to the caller's household: everybody in it sees the same items, except the ones added with private=true. " +
		"Pass several items or names in one call, and pass the language of the conversation as language to list_items and list_categories. " +
		"Read the result: ambiguous and not_found names were not changed, so ask the user which item they meant; unknown_category means the category does not exist, so offer the known ones or create it with save_category."
	maxBody        = 1 << 20
	sessionTimeout = 30 * time.Minute
)

// Server builds the endpoint.
type Server struct {
	shopping shopping.Service
	log      *slog.Logger
	version  string
}

// New returns the endpoint on sh.
func New(sh shopping.Service, version string, log *slog.Logger) *Server {
	return &Server{shopping: sh, version: version, log: log}
}

// Handler serves the endpoint over Streamable HTTP at /mcp, with a liveness
// check at /healthz.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return s.MCP() },
		&mcp.StreamableHTTPOptions{Logger: s.log, SessionTimeout: sessionTimeout, MaxRequestBodyBytes: maxBody},
	))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return mux
}

// MCP returns an MCP server for one session.
func (s *Server) MCP() *mcp.Server {
	srv := mcp.NewServer(
		&mcp.Implementation{Name: "shopping", Title: "Shopping List", Version: s.version},
		&mcp.ServerOptions{Instructions: instructions},
	)
	mcp.AddTool(srv, &mcp.Tool{Name: "add_items", InputSchema: batchSchema[addItemsArgs]("items"), Annotations: edits.annotations(),
		Description: "Add items to the shopping list, several in one call: name, optional quantity, category and buy_on date (YYYY-MM-DD). " +
			"The category is a name or alias in any language (\"Supermarkt\", \"supermarket\", \"Aldi\") or its ID. An unknown category does not lose the item: it is added without a category and reported as unknown_category together with the known categories; fix it with update_items. " +
			"An item that is already open is never added twice: it is reported as already_listed, and a quantity, category or date passed for it replaces the old one (updated). " +
			"Quantities are free text and never added up. The list is not the task list: use this, not add_task, for things to buy."}, s.addItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_items", Annotations: reads.annotations(),
		Description: "List the shopping list: the open items grouped by category (name in language, plus the ID), in the household's own order inside a category (new items last, the date does not sort); items without a category come last; overdue dates are marked. " +
			"on_or_before limits it to items due up to that day plus the undated ones; category limits it to one category. include_bought adds the bought items. Read-only."}, s.listItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_categories", Annotations: reads.annotations(),
		Description: "List the known shop categories with ID, display name and aliases in language, so you can say what exists. Read-only."}, s.listCategories)
	mcp.AddTool(srv, &mcp.Tool{Name: "save_category", InputSchema: saveCategorySchema(), Annotations: edits.annotations(),
		Description: "Create a shop category, or add names to one. names maps a language tag (de, en …) to names; the first name of a language is its display name, the others are aliases (a shop brand is an alias). " +
			"Without category a new category is created; with category (a name, alias or ID) the names, aliases or a language are added to that one. A name that already belongs to another category is refused. This is the only way a category comes into being."}, s.saveCategory)
	mcp.AddTool(srv, &mcp.Tool{Name: "rename_category", Annotations: edits.annotations(),
		Description: "Rename one name or alias of a category in one language (language empty: yours). A name that belongs to another category is refused; repeating the call changes nothing."}, s.renameCategory)
	mcp.AddTool(srv, &mcp.Tool{Name: "remove_category_name", Annotations: replaces.annotations(),
		Description: "Remove a name or alias from a category. The last name of a category, and the last name in the household's language, cannot be removed; delete the category instead."}, s.removeCategoryName)
	mcp.AddTool(srv, &mcp.Tool{Name: "delete_category", Annotations: replaces.annotations(),
		Description: "Delete a category. Call it without confirm first: nothing is deleted and the answer says how many open and bought items are in it. Tell the person, and call again with confirm=true only after they agree. Open items then have no category; bought items keep their history without one."}, s.deleteCategory)
	mcp.AddTool(srv, &mcp.Tool{Name: "merge_categories", Annotations: replaces.annotations(),
		Description: "Merge the category from into the category into: its items and names move over and it is deleted. Repeating the call changes nothing."}, s.mergeCategories)
	mcp.AddTool(srv, &mcp.Tool{Name: "check_items", InputSchema: batchSchema[namesArgs]("names"), Annotations: edits.annotations(),
		Description: "Tick items off the shopping list as bought, several names in one call. A name matches an open item by its exact name (ignoring case) or as part of exactly one item name. " +
			"A name that fits several items or none is reported (ambiguous with its candidates, or not_found) and changes nothing; the other names still apply."}, s.checkItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "update_items", InputSchema: batchSchema[updateItemsArgs]("names"), Annotations: edits.annotations(),
		Description: "Change the category, buy_on date, quantity or private flag of open items, or put bought items back on the list with bought=false (undo a tick), several names in one call (\"put the lamp under furniture\", \"do the noodles on Tuesday\"). Names match as in check_items. " +
			"Leave a field out to keep it; an empty string clears category or buy_on. An unknown category changes nothing for that item and is reported."}, s.updateItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "remove_items", InputSchema: batchSchema[namesArgs]("names"), Annotations: replaces.annotations(),
		Description: "Delete items from the shopping list, open or bought, several names in one call; the names match as in check_items. " +
			"Ambiguous or unknown names are reported and change nothing; the others still apply."}, s.removeItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "clear_bought", Annotations: edits.annotations(),
		Description: "After a shopping trip, archive the bought items of one category or of all categories. They disappear from the list; the history is kept. Returns what was cleared."}, s.clearBought)
	return srv
}

// effect is what a tool does to the list. It alone decides the tool's
// annotations, so tools with the same effect are treated the same by clients.
type effect int

const (
	// reads changes nothing.
	reads effect = iota
	// edits changes the list but removes nothing a second call would not
	// remove; calling it again with the same arguments changes nothing more.
	edits
	// replaces may delete items.
	replaces
)

func (e effect) annotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    e == reads,
		DestructiveHint: ptr(e == replaces),
		IdempotentHint:  e == reads || e == edits,
		OpenWorldHint:   ptr(false),
	}
}

func ptr[T any](v T) *T { return &v }

func schemaFor[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err) // a static type; the tests would catch it
	}
	return s
}

// toolError logs a failed call and returns the error the caller gets: its own
// mistakes as they are, anything else hidden.
func (s *Server) toolError(tool string, err error) error {
	for _, known := range []error{shopping.ErrInvalid, shopping.ErrTooLarge, shopping.ErrConflict, shopping.ErrNoMember, shopping.ErrUnauthenticated, shopping.ErrForbidden, shopping.ErrNotFound} {
		if errors.Is(err, known) {
			s.log.Info("tool call rejected", "tool", tool, "reason", known.Error())
			return err
		}
	}
	s.log.Error("tool call failed", "tool", tool, "err", err.Error())
	return errUnavailable
}

var errUnavailable = errors.New("the shopping list is not available, nothing was changed; try again later")
