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
	instructions = "The user's shopping list. Use these tools, not tasks or notes, for things to buy: add_items, check_items (cross off), " +
		"remove_items, clear_checked (after a trip) and list_items. Pass several items or names in one call. " +
		"Read the result: ambiguous and not_found names were not changed, so ask the user which item they meant."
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
		Description: "Add items to the shopping list, several in one call (name, optional quantity and category). " +
			"An item that is already open is never added twice: it is reported as already_listed, and a quantity passed for it replaces the old one (updated). " +
			"Quantities are free text and never added up; the category defaults to Other. The list is not the task list: use this, not add_task, for things to buy."}, s.addItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_items", Annotations: reads.annotations(),
		Description: "List the shopping list: the open items grouped by category, optionally only one category, and the bought items with include_bought. Read-only."}, s.listItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "check_items", InputSchema: batchSchema[namesArgs]("names"), Annotations: edits.annotations(),
		Description: "Tick items off the shopping list as bought, several names in one call. A name matches an open item by its exact name (ignoring case) or as part of exactly one item name. " +
			"A name that fits several items or none is reported (ambiguous with its candidates, or not_found) and changes nothing; the other names still apply."}, s.checkItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "remove_items", InputSchema: batchSchema[namesArgs]("names"), Annotations: replaces.annotations(),
		Description: "Delete items from the shopping list, open or bought, several names in one call; the names match as in check_items. " +
			"Ambiguous or unknown names are reported and change nothing; the others still apply."}, s.removeItems)
	mcp.AddTool(srv, &mcp.Tool{Name: "clear_checked", Annotations: replaces.annotations(),
		Description: "Empty the bought items of the shopping list after a shopping trip. Returns what was removed."}, s.clearChecked)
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
	for _, known := range []error{shopping.ErrInvalid, shopping.ErrTooLarge, shopping.ErrBusy} {
		if errors.Is(err, known) {
			s.log.Info("tool call rejected", "tool", tool, "reason", known.Error())
			return err
		}
	}
	s.log.Error("tool call failed", "tool", tool, "err", err.Error())
	return errUnavailable
}

var errUnavailable = errors.New("the shopping list is not available, nothing was changed; try again later")
