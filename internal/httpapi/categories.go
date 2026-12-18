package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/subpathdev/shopping/internal/httpapi/gen"
	"github.com/subpathdev/shopping/internal/shopping"
)

var errBody = fmt.Errorf("%w: the body is missing", shopping.ErrInvalid)

// The category management operations. Each maps the request to a use case of
// shopping.Service and the result back to wire types.

func wireChange(c shopping.CategoryChange) gen.CategoryChange {
	out := gen.CategoryChange{Outcome: gen.CategoryChangeOutcome(c.Outcome.String())}
	if !c.Category.ID.IsZero() {
		w := wireCategories([]shopping.CategoryView{c.Category}).Categories[0]
		out.Category = &w
	}
	return out
}

func (s *server) RenameCategory(ctx context.Context, req gen.RenameCategoryRequestObject) (gen.RenameCategoryResponseObject, error) {
	res, err := s.renameCategory(ctx, req.Body)
	if err == nil {
		return gen.RenameCategory200JSONResponse(wireChange(res)), nil
	}
	status, msg := s.failure("rename_category", err)
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return gen.RenameCategory400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	case http.StatusUnauthorized:
		return gen.RenameCategory401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.RenameCategory403JSONResponse{Error: msg}, nil
	}
	return gen.RenameCategory500JSONResponse{Error: msg}, nil
}

func (s *server) renameCategory(ctx context.Context, b *gen.RenameCategoryRequest) (shopping.CategoryChange, error) {
	var in shopping.RenameCategory
	if b == nil {
		return shopping.CategoryChange{}, errBody
	}
	var err error
	if in.Category, err = shopping.ParseCategoryRef(b.Category); err != nil {
		return shopping.CategoryChange{}, err
	}
	if in.Language, err = optionalLanguage(b.Language); err != nil {
		return shopping.CategoryChange{}, err
	}
	if in.From, err = shopping.ParseLabel(b.From); err != nil {
		return shopping.CategoryChange{}, err
	}
	if in.To, err = shopping.ParseLabel(b.To); err != nil {
		return shopping.CategoryChange{}, err
	}
	return s.svc.RenameCategory(ctx, in)
}

func (s *server) RemoveCategoryName(ctx context.Context, req gen.RemoveCategoryNameRequestObject) (gen.RemoveCategoryNameResponseObject, error) {
	res, err := s.removeCategoryName(ctx, req.Body)
	if err == nil {
		return gen.RemoveCategoryName200JSONResponse(wireChange(res)), nil
	}
	status, msg := s.failure("remove_category_name", err)
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return gen.RemoveCategoryName400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	case http.StatusUnauthorized:
		return gen.RemoveCategoryName401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.RemoveCategoryName403JSONResponse{Error: msg}, nil
	}
	return gen.RemoveCategoryName500JSONResponse{Error: msg}, nil
}

func (s *server) removeCategoryName(ctx context.Context, b *gen.RemoveCategoryNameRequest) (shopping.CategoryChange, error) {
	var in shopping.RemoveCategoryName
	if b == nil {
		return shopping.CategoryChange{}, errBody
	}
	var err error
	if in.Category, err = shopping.ParseCategoryRef(b.Category); err != nil {
		return shopping.CategoryChange{}, err
	}
	if in.Name, err = shopping.ParseLabel(b.Name); err != nil {
		return shopping.CategoryChange{}, err
	}
	return s.svc.RemoveCategoryName(ctx, in)
}

func (s *server) DeleteCategory(ctx context.Context, req gen.DeleteCategoryRequestObject) (gen.DeleteCategoryResponseObject, error) {
	res, err := s.deleteCategory(ctx, req.Body)
	if err == nil {
		out := gen.CategoryDeletion{Outcome: gen.CategoryDeletionOutcome(res.Outcome.String()), Open: res.Open, Bought: res.Bought}
		if !res.Category.ID.IsZero() {
			w := wireCategories([]shopping.CategoryView{res.Category}).Categories[0]
			out.Category = &w
		}
		return gen.DeleteCategory200JSONResponse(out), nil
	}
	status, msg := s.failure("delete_category", err)
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return gen.DeleteCategory400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	case http.StatusUnauthorized:
		return gen.DeleteCategory401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.DeleteCategory403JSONResponse{Error: msg}, nil
	}
	return gen.DeleteCategory500JSONResponse{Error: msg}, nil
}

func (s *server) deleteCategory(ctx context.Context, b *gen.DeleteCategoryRequest) (shopping.CategoryDeletion, error) {
	if b == nil {
		return shopping.CategoryDeletion{}, errBody
	}
	ref, err := shopping.ParseCategoryRef(b.Category)
	if err != nil {
		return shopping.CategoryDeletion{}, err
	}
	return s.svc.DeleteCategory(ctx, shopping.DeleteCategory{Category: ref, Confirm: b.Confirm != nil && *b.Confirm})
}

func (s *server) MergeCategories(ctx context.Context, req gen.MergeCategoriesRequestObject) (gen.MergeCategoriesResponseObject, error) {
	res, err := s.mergeCategories(ctx, req.Body)
	if err == nil {
		return gen.MergeCategories200JSONResponse(wireChange(res)), nil
	}
	status, msg := s.failure("merge_categories", err)
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return gen.MergeCategories400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	case http.StatusUnauthorized:
		return gen.MergeCategories401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.MergeCategories403JSONResponse{Error: msg}, nil
	}
	return gen.MergeCategories500JSONResponse{Error: msg}, nil
}

func (s *server) mergeCategories(ctx context.Context, b *gen.MergeCategoriesRequest) (shopping.CategoryChange, error) {
	if b == nil {
		return shopping.CategoryChange{}, errBody
	}
	from, err := shopping.ParseCategoryRef(b.From)
	if err != nil {
		return shopping.CategoryChange{}, err
	}
	into, err := shopping.ParseCategoryRef(b.Into)
	if err != nil {
		return shopping.CategoryChange{}, err
	}
	return s.svc.MergeCategories(ctx, shopping.MergeCategories{From: from, Into: into})
}

func (s *server) SaveCategory(ctx context.Context, req gen.SaveCategoryRequestObject) (gen.SaveCategoryResponseObject, error) {
	res, err := s.saveCategory(ctx, req.Body)
	if err == nil {
		out := gen.SavedCategory{Outcome: gen.SavedCategoryOutcome(res.Outcome.String())}
		if !res.Category.ID.IsZero() {
			w := wireCategories([]shopping.CategoryView{res.Category}).Categories[0]
			out.Category = &w
		}
		added := make([]string, len(res.Added))
		for i, l := range res.Added {
			added[i] = l.String()
		}
		out.Added = &added
		return gen.SaveCategory200JSONResponse(out), nil
	}
	status, msg := s.failure("save_category", err)
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return gen.SaveCategory400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	case http.StatusUnauthorized:
		return gen.SaveCategory401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.SaveCategory403JSONResponse{Error: msg}, nil
	}
	return gen.SaveCategory500JSONResponse{Error: msg}, nil
}

func (s *server) saveCategory(ctx context.Context, b *gen.SaveCategoryRequest) (shopping.SavedCategory, error) {
	if b == nil {
		return shopping.SavedCategory{}, errBody
	}
	in := shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{}}
	var err error
	if b.Category != nil {
		if in.Category, err = shopping.ParseCategoryRef(*b.Category); err != nil {
			return shopping.SavedCategory{}, err
		}
	}
	for tag, names := range b.Names {
		lang, err := shopping.ParseLanguage(tag)
		if err != nil {
			return shopping.SavedCategory{}, err
		}
		for _, n := range names {
			l, err := shopping.ParseLabel(n)
			if err != nil {
				return shopping.SavedCategory{}, err
			}
			in.Names[lang] = append(in.Names[lang], l)
		}
	}
	return s.svc.SaveCategory(ctx, in)
}
