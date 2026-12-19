package mcpserver

import (
	"context"
	"sort"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
)

type itemArgs struct {
	Name     string `json:"name" jsonschema:"What to buy, e.g. milk, as the user says it. Not translated."`
	Quantity string `json:"quantity,omitempty" jsonschema:"Free text such as 2 or 1 kg, never added up. For an item that is already on the list it replaces the old quantity."`
	Category string `json:"category,omitempty" jsonschema:"The kind of shop: a category name or alias in any language (Supermarkt, supermarket, Aldi) or its ID. Empty: none yet."`
	BuyOn    string `json:"buy_on,omitempty" jsonschema:"The day to buy it, YYYY-MM-DD. Empty: whenever."`
	Private  bool   `json:"private,omitempty" jsonschema:"true: only the caller sees this item, for example a surprise gift. Default false: the whole household sees it."`
}

type addItemsArgs struct {
	Items []itemArgs `json:"items" jsonschema:"The items to add, in one call."`
}

type itemOut struct {
	Name       string `json:"name"`
	Quantity   string `json:"quantity,omitempty"`
	Category   string `json:"category,omitempty" jsonschema:"Display name of the category, absent if it has none."`
	CategoryID int64  `json:"category_id,omitempty"`
	BuyOn      string `json:"buy_on,omitempty"`
	Overdue    bool   `json:"overdue,omitempty" jsonschema:"An open item whose buy_on date is before today."`
	AddedBy    string `json:"added_by,omitempty" jsonschema:"The household member who added it, if known."`
	BoughtBy   string `json:"bought_by,omitempty" jsonschema:"The household member who ticked it, if known."`
	Private    bool   `json:"private,omitempty" jsonschema:"Only the caller sees this item."`
}

type categoryInfo struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name" jsonschema:"Display name in the language."`
	Language string   `json:"language" jsonschema:"The language name and aliases are in."`
	Aliases  []string `json:"aliases,omitempty"`
}

type addedItem struct {
	Item            itemOut  `json:"item" jsonschema:"The item as it is on the list now."`
	Outcome         string   `json:"outcome" jsonschema:"added, already_listed (nothing changed) or updated (quantity, category or date replaced)."`
	Before          *itemOut `json:"before,omitempty" jsonschema:"The item as it was, only for updated."`
	UnknownCategory string   `json:"unknown_category,omitempty" jsonschema:"The category that was named and does not exist. The item has none (or keeps its old one): see known_categories."`
}

type addItemsResult struct {
	Results         []addedItem    `json:"results" jsonschema:"One entry per item, in the order given."`
	KnownCategories []categoryInfo `json:"known_categories,omitempty" jsonschema:"Only if a category was unknown."`
	Changed         bool           `json:"changed" jsonschema:"False if nothing changed."`
}

type listItemsArgs struct {
	Category      string `json:"category,omitempty" jsonschema:"Only this category (name, alias or ID). Empty: all."`
	OnOrBefore    string `json:"on_or_before,omitempty" jsonschema:"YYYY-MM-DD: only items due up to this day, plus the undated ones."`
	Language      string `json:"language,omitempty" jsonschema:"Language of the category names, such as de or en: the language of the conversation. Empty: the service default."`
	IncludeBought bool   `json:"include_bought,omitempty" jsonschema:"Also list the bought items. Default false."`
}

type groupOut struct {
	Category   string    `json:"category" jsonschema:"Display name, or no category yet."`
	CategoryID int64     `json:"category_id,omitempty" jsonschema:"Absent for the items without a category."`
	Items      []itemOut `json:"items" jsonschema:"In the household's own order, new items last."`
}

type listItemsResult struct {
	Language string     `json:"language" jsonschema:"The language of the category names."`
	Today    string     `json:"today"`
	Open     []groupOut `json:"open" jsonschema:"The items still to buy, by category."`
	Bought   []itemOut  `json:"bought,omitempty" jsonschema:"Only with include_bought."`
}

type listCategoriesArgs struct {
	Language string `json:"language,omitempty" jsonschema:"Language of the names, such as de or en. Empty: the service default."`
}

type listCategoriesResult struct {
	Categories []categoryInfo `json:"categories"`
}

type saveCategoryArgs struct {
	Names    map[string][]string `json:"names" jsonschema:"Language tag to names, e.g. {\"de\": [\"Tierbedarf\", \"Fressnapf\"], \"en\": [\"pet shop\"]}. The first name of a language is its display name, the others are aliases."`
	Category string              `json:"category,omitempty" jsonschema:"An existing category (name, alias or ID) to add the names to. Empty: create a new category."`
}

type saveCategoryResult struct {
	Category categoryInfo `json:"category" jsonschema:"The category in the default language."`
	Outcome  string       `json:"outcome" jsonschema:"created, extended or unchanged (all names were there already)."`
	Added    []string     `json:"added,omitempty" jsonschema:"The names that were added."`
}

type namesArgs struct {
	Names []string `json:"names" jsonschema:"Item names as the user says them, ignoring case. An exact name wins, otherwise the text must be part of exactly one item name."`
}

// Category, BuyOn and Quantity are pointers: left out keeps the old value,
// while "" clears it.
type updateItemsArgs struct {
	Names    []string `json:"names" jsonschema:"Item names as the user says them (open items, or bought ones with bought=false); matched as in check_items."`
	Category *string  `json:"category,omitempty" jsonschema:"New category (name, alias or ID); \"\" clears it. Leave out to keep it."`
	BuyOn    *string  `json:"buy_on,omitempty" jsonschema:"New date YYYY-MM-DD; \"\" clears it. Leave out to keep it."`
	Quantity *string  `json:"quantity,omitempty" jsonschema:"New quantity; \"\" clears it. Leave out to keep it."`
	Private  *bool    `json:"private,omitempty" jsonschema:"true makes the items visible to the caller only, false shares them with the household; only for items the caller added. Leave out to keep it."`
	Bought   *bool    `json:"bought,omitempty" jsonschema:"false puts bought items back on the list (undo a tick; names then match the bought items); true marks open items as bought. Leave out to keep the status."`
}

type matchedName struct {
	Name    string    `json:"name" jsonschema:"The name as passed."`
	Outcome string    `json:"outcome" jsonschema:"checked, reopened (update_items bought=false), removed, updated or unchanged; already_open (reopen: the name is on the list already); already_bought (check_items); not_found; ambiguous (it fits several items, nothing was changed for it: ask which one); unknown_category (update_items: nothing was changed for it); not_yours (update_items private: the item was added by another member)."`
	Items   []itemOut `json:"items,omitempty" jsonschema:"The items changed; for ambiguous the candidates, for already_bought the bought items."`
}

type matchResult struct {
	Results         []matchedName  `json:"results" jsonschema:"One entry per name, in the order given. The names that matched are applied even if others did not."`
	KnownCategories []categoryInfo `json:"known_categories,omitempty" jsonschema:"Only if a category was unknown."`
	Changed         bool           `json:"changed" jsonschema:"False if nothing changed."`
}

type clearArgs struct {
	Category string `json:"category,omitempty" jsonschema:"Only the bought items of this category (name, alias or ID). Empty: all."`
}

type clearResult struct {
	Cleared []itemOut `json:"cleared" jsonschema:"The bought items that were archived."`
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

// saveCategorySchema is the inferred schema where names must have a name.
func saveCategorySchema() *jsonschema.Schema {
	s := schemaFor[saveCategoryArgs]()
	s.Properties["names"].MinProperties = ptr(1)
	return s
}

func outItem(v shopping.ItemView) itemOut {
	it := v.Item
	return itemOut{
		Name: it.Name().String(), Quantity: it.Quantity().String(), Category: v.Category, CategoryID: it.Category().Int64(),
		BuyOn: it.BuyOn().String(), Overdue: v.Overdue, AddedBy: v.AddedBy, BoughtBy: v.BoughtBy, Private: it.Private(),
	}
}

func outItems(items []shopping.ItemView) []itemOut {
	out := make([]itemOut, 0, len(items))
	for _, i := range items {
		out = append(out, outItem(i))
	}
	return out
}

func outCategories(cats []shopping.CategoryView) []categoryInfo {
	var out []categoryInfo
	for _, c := range cats {
		out = append(out, outCategory(c))
	}
	return out
}

func outCategory(c shopping.CategoryView) categoryInfo {
	info := categoryInfo{ID: c.ID.Int64(), Name: c.Name.String(), Language: c.Language.String()}
	for _, a := range c.Aliases {
		info.Aliases = append(info.Aliases, a.String())
	}
	return info
}

func optionalLanguage(s string) (shopping.Language, error) {
	if s == "" {
		return shopping.Language{}, nil
	}
	return shopping.ParseLanguage(s)
}

func optionalDate(s string) (shopping.Date, error) {
	if s == "" {
		return shopping.Date{}, nil
	}
	return shopping.ParseDate(s)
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
	out := addItemsResult{Results: []addedItem{}, KnownCategories: outCategories(res.Known), Changed: res.Changed}
	for _, e := range res.Entries {
		ai := addedItem{Item: outItem(e.Item), Outcome: e.Outcome.String(), UnknownCategory: e.UnknownCategory.String()}
		if e.Before.Item != nil {
			b := outItem(e.Before)
			ai.Before = &b
		}
		out.Results = append(out.Results, ai)
	}
	return nil, out, nil
}

// newShoppingItem checks the parts of an item.
func newShoppingItem(in itemArgs) (shopping.NewItem, error) {
	var it shopping.NewItem
	var err error
	if it.Name, err = shopping.ParseName(in.Name); err != nil {
		return it, err
	}
	if it.Quantity, err = shopping.ParseQuantity(in.Quantity); err != nil {
		return it, err
	}
	if it.Category, err = shopping.ParseCategoryRef(in.Category); err != nil {
		return it, err
	}
	it.Private = in.Private
	it.BuyOn, err = optionalDate(in.BuyOn)
	return it, err
}

func (s *Server) listItems(ctx context.Context, _ *mcp.CallToolRequest, in listItemsArgs) (*mcp.CallToolResult, listItemsResult, error) {
	fail := func(err error) (*mcp.CallToolResult, listItemsResult, error) {
		return nil, listItemsResult{}, s.toolError("list_items", err)
	}
	q := shopping.ListQuery{IncludeBought: in.IncludeBought}
	var err error
	if q.Category, err = shopping.ParseCategoryRef(in.Category); err != nil {
		return fail(err)
	}
	if q.OnOrBefore, err = optionalDate(in.OnOrBefore); err != nil {
		return fail(err)
	}
	if q.Language, err = optionalLanguage(in.Language); err != nil {
		return fail(err)
	}
	l, err := s.shopping.List(ctx, q)
	if err != nil {
		return fail(err)
	}
	out := listItemsResult{Language: l.Language.String(), Today: l.Today.String(), Open: []groupOut{}}
	for _, g := range l.Groups {
		out.Open = append(out.Open, groupOut{Category: g.Name, CategoryID: g.Category.Int64(), Items: outItems(g.Items)})
	}
	if len(l.Bought) > 0 {
		out.Bought = outItems(l.Bought)
	}
	return nil, out, nil
}

func (s *Server) listCategories(ctx context.Context, _ *mcp.CallToolRequest, in listCategoriesArgs) (*mcp.CallToolResult, listCategoriesResult, error) {
	lang, err := optionalLanguage(in.Language)
	if err != nil {
		return nil, listCategoriesResult{}, s.toolError("list_categories", err)
	}
	cats, err := s.shopping.Categories(ctx, lang)
	if err != nil {
		return nil, listCategoriesResult{}, s.toolError("list_categories", err)
	}
	return nil, listCategoriesResult{Categories: outCategories(cats)}, nil
}

func (s *Server) saveCategory(ctx context.Context, _ *mcp.CallToolRequest, in saveCategoryArgs) (*mcp.CallToolResult, saveCategoryResult, error) {
	fail := func(err error) (*mcp.CallToolResult, saveCategoryResult, error) {
		return nil, saveCategoryResult{}, s.toolError("save_category", err)
	}
	sc := shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{}}
	var err error
	if sc.Category, err = shopping.ParseCategoryRef(in.Category); err != nil {
		return fail(err)
	}
	for tag, names := range in.Names {
		lang, err := shopping.ParseLanguage(tag)
		if err != nil {
			return fail(err)
		}
		for _, n := range names {
			label, err := shopping.ParseLabel(n)
			if err != nil {
				return fail(err)
			}
			sc.Names[lang] = append(sc.Names[lang], label)
		}
	}
	saved, err := s.shopping.SaveCategory(ctx, sc)
	if err != nil {
		return fail(err)
	}
	s.log.Info("category saved", "category", saved.Category.ID.Int64(), "outcome", saved.Outcome.String(), "names", len(saved.Added))
	out := saveCategoryResult{Category: outCategory(saved.Category), Outcome: saved.Outcome.String()}
	for _, l := range saved.Added {
		out.Added = append(out.Added, l.String())
	}
	sort.Strings(out.Added)
	return nil, out, nil
}

func (s *Server) checkItems(ctx context.Context, _ *mcp.CallToolRequest, in namesArgs) (*mcp.CallToolResult, matchResult, error) {
	return s.byName(ctx, "check_items", in, s.shopping.Check)
}

func (s *Server) removeItems(ctx context.Context, _ *mcp.CallToolRequest, in namesArgs) (*mcp.CallToolResult, matchResult, error) {
	return s.byName(ctx, "remove_items", in, s.shopping.Remove)
}

func parseNames(in []string) ([]shopping.Name, error) {
	var names []shopping.Name
	for _, n := range in {
		name, err := shopping.ParseName(n)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

func (s *Server) byName(ctx context.Context, tool string, in namesArgs,
	apply func(context.Context, shopping.ByName) (shopping.MatchResult, error)) (*mcp.CallToolResult, matchResult, error) {
	names, err := parseNames(in.Names)
	if err != nil {
		return nil, matchResult{}, s.toolError(tool, err)
	}
	res, err := apply(ctx, shopping.ByName{Names: names})
	return s.matched(tool, res, err)
}

func (s *Server) updateItems(ctx context.Context, _ *mcp.CallToolRequest, in updateItemsArgs) (*mcp.CallToolResult, matchResult, error) {
	fail := func(err error) (*mcp.CallToolResult, matchResult, error) {
		return nil, matchResult{}, s.toolError("update_items", err)
	}
	var u shopping.ItemChanges
	var err error
	if u.Names, err = parseNames(in.Names); err != nil {
		return fail(err)
	}
	if in.Category != nil {
		c, err := shopping.ParseCategoryRef(*in.Category)
		if err != nil {
			return fail(err)
		}
		u.Category = &c
	}
	if in.BuyOn != nil {
		d, err := optionalDate(*in.BuyOn)
		if err != nil {
			return fail(err)
		}
		u.BuyOn = &d
	}
	if in.Quantity != nil {
		q, err := shopping.ParseQuantity(*in.Quantity)
		if err != nil {
			return fail(err)
		}
		u.Quantity = &q
	}
	u.Bought = in.Bought
	u.Private = in.Private
	res, err := s.shopping.Update(ctx, u)
	return s.matched("update_items", res, err)
}

func (s *Server) matched(tool string, res shopping.MatchResult, err error) (*mcp.CallToolResult, matchResult, error) {
	if err != nil {
		return nil, matchResult{}, s.toolError(tool, err)
	}
	s.log.Info("items matched", "tool", tool, "names", len(res.Entries), "changed", res.Changed)
	out := matchResult{Results: []matchedName{}, KnownCategories: outCategories(res.Known), Changed: res.Changed}
	for _, e := range res.Entries {
		out.Results = append(out.Results, matchedName{Name: e.Name.String(), Outcome: e.Outcome.String(), Items: outItems(e.Items)})
	}
	return nil, out, nil
}

func (s *Server) clearBought(ctx context.Context, _ *mcp.CallToolRequest, in clearArgs) (*mcp.CallToolResult, clearResult, error) {
	fail := func(err error) (*mcp.CallToolResult, clearResult, error) {
		return nil, clearResult{}, s.toolError("clear_bought", err)
	}
	c, err := shopping.ParseCategoryRef(in.Category)
	if err != nil {
		return fail(err)
	}
	res, err := s.shopping.ClearBought(ctx, shopping.ClearQuery{Category: c})
	if err != nil {
		return fail(err)
	}
	s.log.Info("bought items cleared", "items", len(res.Items), "changed", res.Changed)
	return nil, clearResult{Cleared: outItems(res.Items), Changed: res.Changed}, nil
}
