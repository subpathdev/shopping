// Package httpapi is the HTTP transport of the shopping list: it turns the
// calls of api/openapi.yaml into calls on the use cases and back. The wire
// types are the generated ones in package gen; they go no further.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/subpathdev/shopping/internal/auth"
	"github.com/subpathdev/shopping/internal/httpapi/gen"
	"github.com/subpathdev/shopping/internal/shopping"
)

const maxBody = 1 << 20

// New returns the HTTP handler: the API, and a liveness check at /healthz.
func New(svc shopping.Service, sync shopping.Sync, acc shopping.Accounts, log *slog.Logger) http.Handler {
	h := &server{svc: svc, sync: sync, acc: acc, log: log}
	strict := gen.NewStrictHandlerWithOptions(h, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeError(w, http.StatusBadRequest, "bad request: "+err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Error("response failed", "err", err.Error())
			writeError(w, http.StatusInternalServerError, errUnavailable.Error())
		},
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return auth.WriteGuard(http.MaxBytesHandler(gen.HandlerFromMux(strict, mux), maxBody))
}

// errUnavailable stands for every failure the caller can't act on; the
// details go to the log only.
var errUnavailable = errors.New("the shopping list is not available, nothing was changed; try again later")

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(gen.Error{Error: msg})
}

type server struct {
	svc  shopping.Service
	sync shopping.Sync
	acc  shopping.Accounts
	log  *slog.Logger
}

// failure is the error response for err: the caller's mistakes say what is
// wrong, anything else is logged and hidden.
func (s *server) failure(op string, err error) (status int, msg string) {
	for _, known := range []struct {
		err    error
		status int
	}{
		{shopping.ErrUnauthenticated, http.StatusUnauthorized},
		{shopping.ErrNoMember, http.StatusForbidden},
		{shopping.ErrForbidden, http.StatusForbidden},
		{shopping.ErrNotFound, http.StatusNotFound},
		{shopping.ErrInvalid, http.StatusBadRequest},
		{shopping.ErrTooLarge, http.StatusBadRequest},
		{shopping.ErrConflict, http.StatusBadRequest},
	} {
		if errors.Is(err, known.err) {
			return known.status, err.Error()
		}
	}
	s.log.Error("call failed", "op", op, "err", err.Error())
	return http.StatusInternalServerError, errUnavailable.Error()
}

func (s *server) GetList(ctx context.Context, req gen.GetListRequestObject) (gen.GetListResponseObject, error) {
	bad := func(msg string) (gen.GetListResponseObject, error) {
		return gen.GetList400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	}
	q, err := listQuery(req.Params)
	if err != nil {
		return bad(err.Error())
	}
	l, err := s.svc.List(ctx, q)
	if err != nil {
		status, msg := s.failure("get_list", err)
		e := gen.ErrorJSONResponse{Error: msg}
		switch status {
		case http.StatusBadRequest:
			return gen.GetList400JSONResponse{ErrorJSONResponse: e}, nil
		case http.StatusUnauthorized:
			return gen.GetList401JSONResponse{Error: msg}, nil
		case http.StatusForbidden:
			return gen.GetList403JSONResponse{Error: msg}, nil
		}
		return gen.GetList500JSONResponse{Error: msg}, nil
	}
	return gen.GetList200JSONResponse(wireList(l, q.IncludeBought)), nil
}

func (s *server) GetCategories(ctx context.Context, req gen.GetCategoriesRequestObject) (gen.GetCategoriesResponseObject, error) {
	l, err := optionalLanguage(req.Params.Language)
	if err == nil {
		var cats []shopping.CategoryView
		if cats, err = s.svc.Categories(ctx, l); err == nil {
			return gen.GetCategories200JSONResponse(wireCategories(cats)), nil
		}
	}
	status, msg := s.failure("get_categories", err)
	e := gen.ErrorJSONResponse{Error: msg}
	switch status {
	case http.StatusBadRequest:
		return gen.GetCategories400JSONResponse{ErrorJSONResponse: e}, nil
	case http.StatusUnauthorized:
		return gen.GetCategories401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.GetCategories403JSONResponse{Error: msg}, nil
	}
	return gen.GetCategories500JSONResponse{Error: msg}, nil
}

func (s *server) Sync(ctx context.Context, req gen.SyncRequestObject) (gen.SyncResponseObject, error) {
	bad := func(msg string) (gen.SyncResponseObject, error) {
		return gen.Sync400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}, nil
	}
	if req.Body == nil {
		return bad("the body is missing")
	}
	lang, err := optionalLanguage(req.Params.Language)
	if err != nil {
		return bad(err.Error())
	}
	var ops []shopping.Operation
	for i, w := range req.Body.Operations {
		op, err := operation(w)
		if err != nil {
			return bad(opError(i, err))
		}
		ops = append(ops, op)
	}
	results, err := s.sync.Apply(ctx, ops)
	if err == nil {
		var l shopping.Listing
		if l, err = s.svc.List(ctx, shopping.ListQuery{IncludeBought: true, Language: lang}); err == nil {
			out := gen.SyncResponse{Results: []gen.OperationResult{}, List: wireList(l, true)}
			for _, r := range results {
				out.Results = append(out.Results, wireResult(r))
			}
			return gen.Sync200JSONResponse(out), nil
		}
	}
	status, msg := s.failure("sync", err)
	switch status {
	case http.StatusBadRequest:
		return bad(msg)
	case http.StatusUnauthorized:
		return gen.Sync401JSONResponse{Error: msg}, nil
	case http.StatusForbidden:
		return gen.Sync403JSONResponse{Error: msg}, nil
	}
	return gen.Sync500JSONResponse{Error: msg}, nil
}
