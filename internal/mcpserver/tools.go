package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
)

type itemArgs struct {
	Name     string `json:"name" jsonschema:"What to buy, e.g. milk. No parentheses or brackets."`
	Quantity string `json:"quantity,omitempty" jsonschema:"Free text such as 2 or 1 kg, never added up. For an item that is already on the list it replaces the old quantity."`
	Category string `json:"category,omitempty" jsonschema:"Group such as Dairy or Drinks. Default Other."`
}

type addItemsArgs struct {
	Items []itemArgs `json:"items" jsonschema:"The items to add, in one call."`
}

type itemOut struct {
	Name     string `json:"name"`
	Quantity string `json:"quantity,omitempty"`
	Category string `json:"category,omitempty" jsonschema:"Absent for bought items, which keep no category."`
}

type addedItem struct {
	Item     itemOut `json:"item" jsonschema:"The item as it is on the list now."`
	Outcome  string  `json:"outcome" jsonschema:"added, already_listed (nothing changed) or updated (its quantity was replaced)."`
	Previous string  `json:"previous_quantity,omitempty" jsonschema:"The replaced quantity, only for updated."`
}

type addItemsResult struct {
	Results []addedItem `json:"results" jsonschema:"One entry per item, in the order given."`
	Changed bool        `json:"changed" jsonschema:"False if nothing changed."`
}

type listItemsArgs struct {
	Category      string `json:"category,omitempty" jsonschema:"Only this category (ignoring case). Empty: all."`
	IncludeBought bool   `json:"include_bought,omitempty" jsonschema:"Also list the bought items. Default false."`
}

type categoryOut struct {
	Category string    `json:"category"`
	Items    []itemOut `json:"items"`
}

type listItemsResult struct {
	Open   []categoryOut `json:"open" jsonschema:"The items still to buy, grouped by category."`
	Bought []itemOut     `json:"bought,omitempty" jsonschema:"Only with include_bought."`
}

type namesArgs struct {
	Names []string `json:"names" jsonschema:"Item names as the user says them, ignoring case. An exact name wins, otherwise the text must be part of exactly one item name."`
}

type matchedName struct {
	Name    string    `json:"name" jsonschema:"The name as passed."`
	Outcome string    `json:"outcome" jsonschema:"checked or removed; already_bought (check_items only); not_found; ambiguous (it fits several items, nothing was changed for it: ask which one)."`
	Items   []itemOut `json:"items,omitempty" jsonschema:"The items changed; for ambiguous the candidates, for already_bought the bought items."`
}

type matchResult struct {
	Results []matchedName `json:"results" jsonschema:"One entry per name, in the order given. The names that matched are applied even if others did not."`
	Changed bool          `json:"changed" jsonschema:"False if nothing changed."`
}

type clearArgs struct{}

type clearResult struct {
	Cleared []itemOut `json:"cleared" jsonschema:"The bought items that were removed."`
	Changed bool      `json:"changed" jsonschema:"False if nothing changed."`
}

// batchSchema is the inferred schema of args with the limits of its list
// property, which is never null.
func batchSchema[T any](list string) *jsonschema.Schema {
	s := schemaFor[T]()
	l := s.Properties[list]
	l.Type, l.Types = "array", nil
	l.MinItems, l.MaxItems = ptr(1), ptr(shopping.MaxBatch)
	return s
}

func outItem(i shopping.Item, withCategory bool) itemOut {
	o := itemOut{Name: i.Name().String(), Quantity: i.Quantity().String()}
	if withCategory {
		o.Category = i.Category().String()
	}
	return o
}

func outItems(items []shopping.Item, withCategory bool) []itemOut {
	out := make([]itemOut, 0, len(items))
	for _, i := range items {
		out = append(out, outItem(i, withCategory))
	}
	return out
}

func (s *Server) addItems(ctx context.Context, _ *mcp.CallToolRequest, in addItemsArgs) (*mcp.CallToolResult, addItemsResult, error) {
	fail := func(err error) (*mcp.CallToolResult, addItemsResult, error) {
		return nil, addItemsResult{}, s.toolError("add_items", err)
	}
	a := shopping.NewItems{}
	for _, it := range in.Items {
		item, err := newShoppingItem(it)
		if err != nil {
			return fail(err)
		}
		a.Items = append(a.Items, item)
	}
	res, err := s.shopping.Add(ctx, a)
	if err != nil {
		return fail(err)
	}
	s.log.Info("items added", "items", len(res.Entries), "changed", res.Changed)
	out := addItemsResult{Results: []addedItem{}, Changed: res.Changed}
	for _, e := range res.Entries {
		out.Results = append(out.Results, addedItem{Item: outItem(e.Item, true), Outcome: e.Outcome.String(), Previous: e.Previous.String()})
	}
	return nil, out, nil
}

// newShoppingItem checks the three parts of an item.
func newShoppingItem(in itemArgs) (shopping.Item, error) {
	n, err := shopping.ParseName(in.Name)
	if err != nil {
		return shopping.Item{}, err
	}
	q, err := shopping.ParseQuantity(in.Quantity)
	if err != nil {
		return shopping.Item{}, err
	}
	c, err := shopping.ParseCategory(in.Category)
	if err != nil {
		return shopping.Item{}, err
	}
	return shopping.NewItem(n, q, c), nil
}

func (s *Server) listItems(ctx context.Context, _ *mcp.CallToolRequest, in listItemsArgs) (*mcp.CallToolResult, listItemsResult, error) {
	fail := func(err error) (*mcp.CallToolResult, listItemsResult, error) {
		return nil, listItemsResult{}, s.toolError("list_items", err)
	}
	q := shopping.ListQuery{IncludeBought: in.IncludeBought}
	if in.Category != "" {
		c, err := shopping.ParseCategory(in.Category)
		if err != nil {
			return fail(err)
		}
		q.Category, q.ByCategory = c, true
	}
	l, err := s.shopping.List(ctx, q)
	if err != nil {
		return fail(err)
	}
	out := listItemsResult{Open: []categoryOut{}}
	for _, g := range l.Groups {
		out.Open = append(out.Open, categoryOut{Category: g.Category.String(), Items: outItems(g.Items, false)})
	}
	if len(l.Bought) > 0 {
		out.Bought = outItems(l.Bought, false)
	}
	return nil, out, nil
}

func (s *Server) checkItems(ctx context.Context, _ *mcp.CallToolRequest, in namesArgs) (*mcp.CallToolResult, matchResult, error) {
	return s.byName(ctx, "check_items", in, s.shopping.Check)
}

func (s *Server) removeItems(ctx context.Context, _ *mcp.CallToolRequest, in namesArgs) (*mcp.CallToolResult, matchResult, error) {
	return s.byName(ctx, "remove_items", in, s.shopping.Remove)
}

func (s *Server) byName(ctx context.Context, tool string, in namesArgs,
	apply func(context.Context, shopping.ByName) (shopping.MatchResult, error)) (*mcp.CallToolResult, matchResult, error) {
	fail := func(err error) (*mcp.CallToolResult, matchResult, error) {
		return nil, matchResult{}, s.toolError(tool, err)
	}
	m := shopping.ByName{}
	for _, n := range in.Names {
		name, err := shopping.ParseName(n)
		if err != nil {
			return fail(err)
		}
		m.Names = append(m.Names, name)
	}
	res, err := apply(ctx, m)
	if err != nil {
		return fail(err)
	}
	s.log.Info("items matched", "tool", tool, "names", len(res.Entries), "changed", res.Changed)
	out := matchResult{Results: []matchedName{}, Changed: res.Changed}
	for _, e := range res.Entries {
		out.Results = append(out.Results, matchedName{Name: e.Name.String(), Outcome: e.Outcome.String(), Items: outItems(e.Items, false)})
	}
	return nil, out, nil
}

func (s *Server) clearChecked(ctx context.Context, _ *mcp.CallToolRequest, _ clearArgs) (*mcp.CallToolResult, clearResult, error) {
	res, err := s.shopping.ClearChecked(ctx)
	if err != nil {
		return nil, clearResult{}, s.toolError("clear_checked", err)
	}
	s.log.Info("checked items cleared", "items", len(res.Items), "changed", res.Changed)
	return nil, clearResult{Cleared: outItems(res.Items, false), Changed: res.Changed}, nil
}
