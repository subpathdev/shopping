package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
)

// The category management tools of ADR-0029: they work on the household's
// categories and are idempotent, so a repeated call answers "unchanged".

type renameCategoryArgs struct {
	Category string `json:"category" jsonschema:"The category: a name, alias or ID."`
	Language string `json:"language,omitempty" jsonschema:"The language of the name (de, en …). Empty: the caller's language."`
	From     string `json:"from" jsonschema:"The existing name or alias."`
	To       string `json:"to" jsonschema:"The new name. A name that belongs to another category is refused."`
}

type removeCategoryNameArgs struct {
	Category string `json:"category" jsonschema:"The category: a name, alias or ID."`
	Name     string `json:"name" jsonschema:"The name or alias to remove. The last name of a category cannot be removed."`
}

type deleteCategoryArgs struct {
	Category string `json:"category" jsonschema:"The category: a name, alias or ID."`
	Confirm  bool   `json:"confirm,omitempty" jsonschema:"Set to true to delete. Without it nothing changes and the answer says how many items are affected."`
}

type mergeCategoriesArgs struct {
	From string `json:"from" jsonschema:"The category whose items and names move; it is deleted."`
	Into string `json:"into" jsonschema:"The category that receives them."`
}

type categoryChangeResult struct {
	Outcome  string        `json:"outcome" jsonschema:"renamed, removed, merged or unchanged (it was done already)."`
	Category *categoryInfo `json:"category,omitempty" jsonschema:"The category as it is now."`
}

type deleteCategoryResult struct {
	Outcome  string        `json:"outcome" jsonschema:"preview (nothing deleted), deleted or unchanged (it was gone already)."`
	Category *categoryInfo `json:"category,omitempty" jsonschema:"The category that was or would be deleted."`
	Open     int           `json:"open" jsonschema:"Open items in it that the caller sees; they get no category."`
	Bought   int           `json:"bought" jsonschema:"Bought items in it; they keep their history without a category."`
}

func change(c shopping.CategoryChange) categoryChangeResult {
	out := categoryChangeResult{Outcome: c.Outcome.String()}
	if !c.Category.ID.IsZero() {
		info := outCategory(c.Category)
		out.Category = &info
	}
	return out
}

func (s *Server) renameCategory(ctx context.Context, _ *mcp.CallToolRequest, in renameCategoryArgs) (*mcp.CallToolResult, categoryChangeResult, error) {
	fail := func(err error) (*mcp.CallToolResult, categoryChangeResult, error) {
		return nil, categoryChangeResult{}, s.toolError("rename_category", err)
	}
	var r shopping.RenameCategory
	var err error
	if r.Category, err = shopping.ParseCategoryRef(in.Category); err != nil {
		return fail(err)
	}
	if r.Language, err = optionalLanguage(in.Language); err != nil {
		return fail(err)
	}
	if r.From, err = shopping.ParseLabel(in.From); err != nil {
		return fail(err)
	}
	if r.To, err = shopping.ParseLabel(in.To); err != nil {
		return fail(err)
	}
	res, err := s.shopping.RenameCategory(ctx, r)
	if err != nil {
		return fail(err)
	}
	s.log.Info("category renamed", "outcome", res.Outcome.String())
	return nil, change(res), nil
}

func (s *Server) removeCategoryName(ctx context.Context, _ *mcp.CallToolRequest, in removeCategoryNameArgs) (*mcp.CallToolResult, categoryChangeResult, error) {
	fail := func(err error) (*mcp.CallToolResult, categoryChangeResult, error) {
		return nil, categoryChangeResult{}, s.toolError("remove_category_name", err)
	}
	var r shopping.RemoveCategoryName
	var err error
	if r.Category, err = shopping.ParseCategoryRef(in.Category); err != nil {
		return fail(err)
	}
	if r.Name, err = shopping.ParseLabel(in.Name); err != nil {
		return fail(err)
	}
	res, err := s.shopping.RemoveCategoryName(ctx, r)
	if err != nil {
		return fail(err)
	}
	s.log.Info("category name removed", "outcome", res.Outcome.String())
	return nil, change(res), nil
}

func (s *Server) deleteCategory(ctx context.Context, _ *mcp.CallToolRequest, in deleteCategoryArgs) (*mcp.CallToolResult, deleteCategoryResult, error) {
	fail := func(err error) (*mcp.CallToolResult, deleteCategoryResult, error) {
		return nil, deleteCategoryResult{}, s.toolError("delete_category", err)
	}
	ref, err := shopping.ParseCategoryRef(in.Category)
	if err != nil {
		return fail(err)
	}
	res, err := s.shopping.DeleteCategory(ctx, shopping.DeleteCategory{Category: ref, Confirm: in.Confirm})
	if err != nil {
		return fail(err)
	}
	s.log.Info("category delete", "outcome", res.Outcome.String(), "open", res.Open, "bought", res.Bought)
	out := deleteCategoryResult{Outcome: res.Outcome.String(), Open: res.Open, Bought: res.Bought}
	if !res.Category.ID.IsZero() {
		info := outCategory(res.Category)
		out.Category = &info
	}
	return nil, out, nil
}

func (s *Server) mergeCategories(ctx context.Context, _ *mcp.CallToolRequest, in mergeCategoriesArgs) (*mcp.CallToolResult, categoryChangeResult, error) {
	fail := func(err error) (*mcp.CallToolResult, categoryChangeResult, error) {
		return nil, categoryChangeResult{}, s.toolError("merge_categories", err)
	}
	from, err := shopping.ParseCategoryRef(in.From)
	if err != nil {
		return fail(err)
	}
	into, err := shopping.ParseCategoryRef(in.Into)
	if err != nil {
		return fail(err)
	}
	res, err := s.shopping.MergeCategories(ctx, shopping.MergeCategories{From: from, Into: into})
	if err != nil {
		return fail(err)
	}
	s.log.Info("categories merged", "outcome", res.Outcome.String())
	return nil, change(res), nil
}
