package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

type uploadResult struct {
	Name    string `json:"name"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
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
			if _, err := s.svc.ShowDir(r.Context(), p, directory); err != nil {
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
		_, _, err = s.svc.Upload(r.Context(), p, service.UploadInput{Path: directory + name, Body: part, ContentLength: -1, Visibility: &visibility, IfNoneMatch: true})
		result := uploadResult{Name: name, Success: err == nil}
		if err != nil {
			_, text, handled := s.manageFailure(m, err)
			if handled {
				return
			}
			result.Error = text
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		s.badForm(m)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		return
	}
	var failures []string
	for _, result := range results {
		if !result.Success {
			failures = append(failures, result.Name+": "+result.Error)
		}
	}
	if len(failures) == 0 {
		s.redirectResult(m, directory, "uploaded", len(results), "")
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view), Action: "upload", Error: "Failed: " + strings.Join(failures, ", ")}
	page.Title = "Upload"
	page.Path = folderURL(directory)
	_ = s.managementFields(r, p, &page, directory)
	s.renderManagement(w, page)
}
