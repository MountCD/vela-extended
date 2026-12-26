package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

type uploadResult struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Code    string `json:"code"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
}

func (s *Server) webUpload(m *manageRequest) {
	w, r, p, view := m.w, m.r, m.p, m.view
	reader, err := r.MultipartReader()
	if err != nil {
		s.badForm(m)
		return
	}
	fields := url.Values{}
	fields.Set("csrf", r.Header.Get("X-Vela-CSRF"))
	var results []uploadResult
	fieldCount := 0
	var directory string
	jsonResponse := r.Header.Get("Accept") == "application/json"
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			s.badForm(m)
			return
		}
		if part.FormName() != "file" {
			fieldCount++
			if fieldCount > 8 {
				s.badForm(m)
				return
			}
			data, err := io.ReadAll(io.LimitReader(part, 8193))
			if err != nil || len(data) > 8192 || len(results) > 0 {
				s.badForm(m)
				return
			}
			fields.Set(part.FormName(), string(data))
			continue
		}
		if !s.validWebPost(r, fields.Get("csrf")) {
			s.manageForbidden(m)
			return
		}
		directory, err = api.CleanPrefix(fields.Get("directory"))
		if err != nil {
			s.manageMissing(w, r)
			return
		}
		if len(results) == 0 {
			if err := s.svc.CheckDirectoryWrite(p, directory); err != nil {
				s.manageLookupFailure(m, err)
				return
			}
		}
		visibility, err := api.ParseVisibility(fields.Get("visibility"))
		if err != nil {
			s.badForm(m)
			return
		}
		name := part.FileName()
		if name == "" || len(results) >= 1000 {
			s.badForm(m)
			return
		}
		object, _, err := s.svc.Upload(r.Context(), p, service.UploadInput{Path: directory + name, Body: part, ContentLength: -1, Visibility: &visibility, IfNoneMatch: true})
		result := uploadResult{Name: name, Path: directory + name, Success: err == nil}
		if err != nil {
			if !jsonResponse && errors.Is(err, service.ErrPathConflict) {
				if _, _, handled := s.manageFailure(m, err); handled {
					return
				}
			}
			result.Code, result.Error = s.uploadFailure(m, err)
		} else {
			result.Path = object.Path
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		s.badForm(m)
		return
	}
	if jsonResponse {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		return
	}
	failures := 0
	for _, result := range results {
		if !result.Success {
			failures++
		}
	}
	if failures == 0 {
		s.redirectResult(m, directory, "uploaded", len(results), "")
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view, managementActions(view, &p)), Action: "upload", Error: fmt.Sprintf("%d of %d files were not uploaded.", failures, len(results))}
	for _, result := range results {
		page.Results = append(page.Results, index.UploadRow{Name: result.Name, Error: result.Error})
	}
	page.Title = "Upload"
	page.Path = folderURL(directory)
	page.Submit, page.Cancel = page.Title, page.Path
	_ = s.managementFields(r, p, &page, directory, fields)
	applySubmittedFields(page.Fields, fields)
	s.renderManagement(w, page)
}

// A rejected file must not prevent the remaining parts from being processed.
func (s *Server) uploadFailure(m *manageRequest, err error) (string, string) {
	switch {
	case errors.Is(err, service.ErrAlreadyExists), errors.Is(err, service.ErrIsSymlink):
		return "exists", "A file with this name already exists."
	case errors.Is(err, service.ErrPathConflict):
		return "conflict", "A file or directory is in the way."
	case errors.Is(err, service.ErrInvalidPath):
		return "invalid_name", "This name cannot be used."
	case errors.Is(err, service.ErrTooLarge):
		_, text, _ := s.formError(m.p, err)
		return "too_large", text
	case errors.Is(err, service.ErrUploadInterrupted):
		return "interrupted", "The upload was interrupted."
	case errors.Is(err, service.ErrForbidden), errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrUnauthorized):
		return "forbidden", "You can no longer write here."
	default:
		s.log.Error("web upload failed", "request_id", info(m.r).id, "error_type", fmt.Sprintf("%T", err))
		return "failed", "The upload failed. Try again."
	}
}
