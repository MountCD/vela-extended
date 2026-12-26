package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/units"
)

func fieldError(name, message string) error {
	return &service.Error{Kind: service.ErrInvalidRequest, Msg: message, Details: map[string]any{"field": name}}
}

func formErrorField(err error) string {
	var e *service.Error
	if !errors.As(err, &e) {
		return ""
	}
	name, _ := e.Details["field"].(string)
	return name
}

// Only service errors carry messages intended for clients. Keep the mapping
// independent of the REST error envelope and of the form being rendered.
func (s *Server) formError(p service.Principal, err error) (status int, text string, page bool) {
	var e *service.Error
	if !errors.As(err, &e) {
		return http.StatusInternalServerError, "Internal error", true
	}
	switch {
	case errors.Is(e.Kind, service.ErrInvalidPath) || errors.Is(e.Kind, service.ErrInvalidRequest):
		return http.StatusUnprocessableEntity, formSentence(e.Msg), false
	case errors.Is(e.Kind, service.ErrAlreadyExists) || errors.Is(e.Kind, service.ErrPathConflict):
		path, _ := e.Details["path"].(string)
		if path == "" {
			path, _ = e.Details["conflicting_path"].(string)
		}
		paths, _ := e.Details["conflicts"].([]string)
		if path == "" && len(paths) > 0 {
			path = paths[0]
		}
		// A file blocking an authorized destination can be an ancestor
		// outside the key's prefix. Hide it like any other inaccessible path.
		if !p.Covers(path) {
			return http.StatusNotFound, "There is nothing at this address.", true
		}
		if errors.Is(e.Kind, service.ErrPathConflict) {
			return http.StatusConflict, "A file or directory is in the way at " + path + ".", false
		}
		if len(paths) > 1 {
			return http.StatusConflict, fmt.Sprintf("Something already exists at %s and %d more places.", path, len(paths)-1), false
		}
		return http.StatusConflict, "Something already exists at " + path + ".", false
	case errors.Is(e.Kind, service.ErrConflict):
		if _, ok := e.Details["conflicting_policies"]; ok {
			return http.StatusConflict, "The destination already has directory settings. Remove them or choose another directory.", false
		}
		return http.StatusConflict, formSentence(e.Msg), false
	case errors.Is(e.Kind, service.ErrPreconditionFailed):
		return http.StatusPreconditionFailed, "This entry changed since you opened the form. Check the current values and try again.", false
	case errors.Is(e.Kind, service.ErrTooLarge):
		limit, _ := e.Details["limit_bytes"].(int64)
		return http.StatusRequestEntityTooLarge, "The file is larger than the upload limit of " + units.FormatSize(limit) + ".", false
	case errors.Is(e.Kind, service.ErrNotFound):
		if path, ok := e.Details["missing_selection"].(string); ok && p.Covers(path) {
			return http.StatusNotFound, "This entry is no longer available: " + path, true
		}
		return http.StatusNotFound, "There is nothing at this address.", true
	case errors.Is(e.Kind, service.ErrForbidden):
		return http.StatusNotFound, "There is nothing at this address.", true
	case errors.Is(e.Kind, service.ErrUnauthorized):
		return http.StatusUnauthorized, "Your session has ended. Sign in and try again.", true
	default:
		return http.StatusInternalServerError, "Internal error", true
	}
}

func formSentence(msg string) string {
	first, n := utf8.DecodeRuneInString(msg)
	if n == 0 {
		return ""
	}
	return strings.TrimSuffix(string(unicode.ToUpper(first))+msg[n:], ".") + "."
}

// Management errors must never log submitted paths or credentials. The request
// ID and concrete error type let operators correlate internal failures.
func (s *Server) manageFailure(m *manageRequest, err error) (int, string, bool) {
	status, text, page := s.formError(m.p, err)
	if !page {
		if m.r.URL.Path == "/_vela/trash/restore" && errors.Is(err, service.ErrAlreadyExists) {
			text += " Choose another directory."
		}
		return status, text, false
	}
	title := http.StatusText(status)
	switch status {
	case http.StatusNotFound:
		title = "Not found"
	case http.StatusUnauthorized:
		title = "Signed out"
		// The transaction invalidated the authority cached by the request.
		info(m.r).session = nil
	case http.StatusInternalServerError:
		s.log.Error("web management failed", "request_id", info(m.r).id, "error_type", fmt.Sprintf("%T", err))
		title, text = "Internal error", "Something went wrong on our side."
	}
	s.publicError(m.w, m.r, status, title, text)
	return status, text, true
}

// A lookup has no form to redisplay. Hide invalid targets like missing ones,
// but preserve session and storage errors from the service.
func (s *Server) manageLookupFailure(m *manageRequest, err error) {
	if _, _, handled := s.manageFailure(m, err); !handled {
		s.manageMissing(m.w, m.r)
	}
}
