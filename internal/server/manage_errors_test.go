package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

func TestFormError(t *testing.T) {
	s := &Server{}
	for _, tc := range []struct {
		kind    error
		details map[string]any
		status  int
		text    string
		page    bool
	}{
		{service.ErrInvalidPath, nil, 422, "Invalid input.", false},
		{service.ErrInvalidRequest, nil, 422, "Invalid input.", false},
		{service.ErrAlreadyExists, map[string]any{"path": "a"}, 409, "Something already exists at a.", false},
		{service.ErrAlreadyExists, map[string]any{"conflicts": []string{"a"}}, 409, "Something already exists at a.", false},
		{service.ErrAlreadyExists, map[string]any{"conflicts": []string{"a", "b", "c"}}, 409, "Something already exists at a and 2 more places.", false},
		{service.ErrPathConflict, map[string]any{"conflicting_path": "a"}, 409, "A file or directory is in the way at a.", false},
		{service.ErrPathConflict, map[string]any{"conflicts": []string{"a", "b"}}, 409, "A file or directory is in the way at a.", false},
		{service.ErrConflict, map[string]any{"conflicting_policies": []string{"a"}}, 409, "The destination already has directory settings. Remove them or choose another directory.", false},
		{service.ErrConflict, nil, 409, "Invalid input.", false},
		{service.ErrPreconditionFailed, nil, 412, "This entry changed since you opened the form. Check the current values and try again.", false},
		{service.ErrTooLarge, map[string]any{"limit_bytes": int64(1024)}, 413, "The file is larger than the upload limit of 1.0 KiB.", false},
		{service.ErrNotFound, nil, 404, "There is nothing at this address.", true},
		{service.ErrForbidden, nil, 404, "There is nothing at this address.", true},
		{service.ErrUnauthorized, nil, 401, "Your session has ended. Sign in and try again.", true},
		{service.ErrNotText, nil, 500, "Internal error", true},
		{nil, nil, 500, "Internal error", true},
	} {
		var err error = &service.Error{Kind: tc.kind, Details: tc.details, Msg: "invalid input"}
		if tc.kind == nil {
			err = errors.New("private failure")
		}
		status, text, page := s.formError(service.Principal{}, err)
		if status != tc.status || text != tc.text || page != tc.page {
			t.Errorf("%v: got %d %q %t, want %d %q %t", tc.kind, status, text, page, tc.status, tc.text, tc.page)
		}
	}
}

func TestManageConflictOutsidePrefix(t *testing.T) {
	s := &Server{}
	err := &service.Error{Kind: service.ErrPathConflict, Details: map[string]any{"conflicting_path": "private"}}
	status, text, page := s.formError(service.Principal{Prefix: "private/docs/"}, err)
	if status != 404 || !page || text != "There is nothing at this address." {
		t.Fatalf("disclosed ancestor: %d %q", status, text)
	}
}

func TestManageFailurePage(t *testing.T) {
	theme, err := index.Load("")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	s := New(nil, theme, slog.New(slog.NewTextHandler(&log, nil)), Options{WebAuth: true, WebWrite: true})
	for _, tc := range []struct {
		err    error
		status int
		want   string
	}{
		{errors.New("sensitive detail"), 500, "Internal error"},
		{requestError(service.ErrInvalidPath, "sensitive detail"), 404, "There is nothing at this address."},
		{requestError(service.ErrForbidden, "sensitive detail"), 404, "There is nothing at this address."},
		{requestError(service.ErrUnauthorized, "sensitive detail"), 401, "/_vela/login"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/_vela/metadata", nil)
		s.withRequestContext(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ri := info(r)
			ri.route = "manage-metadata"
			ri.sessionChecked = true
			ri.session = &service.Principal{}
			s.manageLookupFailure(&manageRequest{w: w, r: r}, tc.err)
		})).ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "sensitive detail") || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("unexpected response %d %s", w.Code, w.Body)
		}
		if tc.status == 500 {
			id := w.Header().Get("X-Request-ID")
			if id == "" || !strings.Contains(log.String(), id) {
				t.Fatal("missing request ID in internal error log")
			}
		}
	}
}

func TestManagementActions(t *testing.T) {
	for _, tc := range []struct {
		scope                api.Scope
		prefix, path         string
		edit, change, upload bool
	}{
		{api.ScopeRO, "", "docs/", false, false, false},
		{api.ScopeRW, "", "", false, false, true},
		{api.ScopeAdmin, "", "", true, false, true},
		{api.ScopeRW, "docs/", "docs/", true, false, true},
		{api.ScopeRW, "docs/", "docs/a/", true, true, true},
		{api.ScopeAdmin, "docs/", "other/", false, false, false},
	} {
		can := managementActions(&index.Session{Write: true}, &service.Principal{Scope: tc.scope, Prefix: tc.prefix})
		var got index.Actions
		if can != nil {
			got = can(tc.path)
		}
		if got.EditDirectory != tc.edit || got.Rename != tc.change || got.Move != tc.change || got.Trash != tc.change || got.Upload != tc.upload || got.Share {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}
