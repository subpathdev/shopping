package shopping_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/subpathdev/shopping/internal/shopping"
)

func TestRenameCategory(t *testing.T) {
	e := setup(t)
	rename := func(cat, from, to string) (shopping.CategoryChange, error) {
		return e.svc.RenameCategory(ctx, shopping.RenameCategory{Category: ref(t, cat), Language: lang(t, "de"), From: label(t, from), To: label(t, to)})
	}
	tests := []struct {
		name, cat, from, to string
		outcome             string
		err                 error
		display             string
	}{
		{"display name", "Drogerie", "Drogerie", "Drogeriemarkt", "renamed", nil, "Drogeriemarkt"},
		{"retry changes nothing", "2", "Drogerie", "Drogeriemarkt", "unchanged", nil, "Drogeriemarkt"},
		{"alias by id", "2", "dm", "DM Markt", "renamed", nil, "Drogeriemarkt"},
		{"name of another category", "2", "Rossmann", "Rewe", "", shopping.ErrConflict, ""},
		{"no such name", "2", "Nirgends", "Egal", "", shopping.ErrInvalid, ""},
		{"unknown category", "Gibtsnicht", "a", "b", "", shopping.ErrInvalid, ""},
	}
	for _, tc := range tests {
		got, err := rename(tc.cat, tc.from, tc.to)
		if tc.err != nil {
			if !errors.Is(err, tc.err) {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		if err != nil || got.Outcome.String() != tc.outcome || got.Category.Name.String() != tc.display {
			t.Errorf("%s: %+v %v", tc.name, got, err)
		}
	}
	// Items follow the new name: they hold the id.
	e.add(t, [4]string{"shampoo", "", "DM Markt", ""})
	l, _ := e.svc.List(ctx, shopping.ListQuery{})
	if fmt.Sprint(lines(flat(l))) == "" {
		t.Error("no items")
	}
}

func TestRemoveCategoryName(t *testing.T) {
	e := setup(t)
	remove := func(cat, name string) (shopping.CategoryChange, error) {
		return e.svc.RemoveCategoryName(ctx, shopping.RemoveCategoryName{Category: ref(t, cat), Name: label(t, name)})
	}
	if got, err := remove("Drogerie", "dm"); err != nil || got.Outcome.String() != "removed" {
		t.Fatalf("alias: %+v %v", got, err)
	}
	if got, err := remove("2", "dm"); err != nil || got.Outcome.String() != "unchanged" {
		t.Errorf("retry: %+v %v", got, err)
	}
	// Baumarkt is the only German name: it may not go while it is the household language.
	if _, err := remove("4", "Baumarkt"); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("last name in the default language: %v", err)
	}
	for _, n := range []string{"Rossmann", "drugstore"} {
		if _, err := remove("2", n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	if _, err := remove("2", "Drogerie"); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("last name overall: %v", err)
	}
}

func TestDeleteCategory(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"shampoo", "", "Drogerie", ""}, [4]string{"soap", "", "Drogerie", ""}, [4]string{"milk", "", "Supermarkt", ""})
	if _, err := e.svc.Check(ctx, shopping.ByName{Names: names(t, "soap")}); err != nil {
		t.Fatal(err)
	}
	del := func(confirm bool) (shopping.CategoryDeletion, error) {
		return e.svc.DeleteCategory(ctx, shopping.DeleteCategory{Category: ref(t, "2"), Confirm: confirm})
	}
	got, err := del(false)
	if err != nil || got.Outcome.String() != "preview" || got.Open != 1 || got.Bought != 1 {
		t.Fatalf("preview: %+v %v", got, err)
	}
	if cats, _ := e.svc.Categories(ctx, lang(t, "de")); len(cats) != 5 {
		t.Fatalf("the preview deleted something: %d", len(cats))
	}
	if got, err = del(true); err != nil || got.Outcome.String() != "deleted" || got.Open != 1 || got.Bought != 1 {
		t.Fatalf("delete: %+v %v", got, err)
	}
	if cats, _ := e.svc.Categories(ctx, lang(t, "de")); len(cats) != 4 {
		t.Errorf("categories: %d", len(cats))
	}
	l, _ := e.svc.List(ctx, shopping.ListQuery{})
	for _, g := range l.Groups {
		for _, it := range g.Items {
			if it.Item.Name().String() == "shampoo" && it.Category != "" {
				t.Errorf("the open item kept its category: %q", it.Category)
			}
		}
	}
	// A retry by id answers unchanged; a retry by a name that is gone is an error.
	if got, err = del(true); err != nil || got.Outcome.String() != "unchanged" {
		t.Errorf("retry: %+v %v", got, err)
	}
	if _, err = e.svc.DeleteCategory(ctx, shopping.DeleteCategory{Category: ref(t, "Drogerie"), Confirm: true}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("by a gone name: %v", err)
	}
}

func TestMergeCategories(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"shampoo", "", "Drogerie", ""}, [4]string{"milk", "", "Supermarkt", ""})
	merge := func(from, into string) (shopping.CategoryChange, error) {
		return e.svc.MergeCategories(ctx, shopping.MergeCategories{From: ref(t, from), Into: ref(t, into)})
	}
	if got, err := merge("2", "1"); err != nil || got.Outcome.String() != "merged" || got.Category.ID.Int64() != 1 {
		t.Fatalf("merge: %+v %v", got, err)
	}
	// The names of the merged category now find the other one.
	e.add(t, [4]string{"soap", "", "Rossmann", ""})
	l, _ := e.svc.List(ctx, shopping.ListQuery{})
	if len(l.Groups) != 1 || len(l.Groups[0].Items) != 3 {
		t.Errorf("groups: %+v", l.Groups)
	}
	if got, err := merge("2", "1"); err != nil || got.Outcome.String() != "unchanged" {
		t.Errorf("retry: %+v %v", got, err)
	}
	if _, err := merge("1", "1"); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("into itself: %v", err)
	}
}

func flat(l shopping.Listing) []shopping.ItemView {
	var out []shopping.ItemView
	for _, g := range l.Groups {
		out = append(out, g.Items...)
	}
	return out
}
