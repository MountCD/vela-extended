package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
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
	if !s.sameOrigin(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Invalid upload", 400)
		return
	}
	fields := url.Values{}
	fields.Set("csrf", r.Header.Get("X-Vela-CSRF"))
	var results []uploadResult
	var directory string
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			http.Error(w, "Incomplete upload", 400)
			return
		}
		if part.FormName() != "file" {
			data, err := io.ReadAll(io.LimitReader(part, 8193))
			if err != nil || len(data) > 8192 || len(results) > 0 {
				http.Error(w, "Invalid form", 400)
				return
			}
			fields.Set(part.FormName(), string(data))
			continue
		}
		if !s.validWebPost(r, fields.Get("csrf")) {
			http.Error(w, "Invalid form", http.StatusForbidden)
			return
		}
		directory, err = api.CleanPrefix(fields.Get("directory"))
		if err != nil || !api.IsWithin(directory, p.Prefix) {
			http.Error(w, "Invalid directory", 400)
			return
		}
		visibility, err := api.ParseVisibility(fields.Get("visibility"))
		if err != nil {
			http.Error(w, "Invalid visibility", 400)
			return
		}
		name := part.FileName()
		if name == "" || len(results) >= 1000 {
			http.Error(w, "Invalid file", 400)
			return
		}
		_, _, err = s.svc.Upload(r.Context(), p, service.UploadInput{Path: directory + name, Body: part, ContentLength: -1, Visibility: &visibility, IfNoneMatch: true})
		result := uploadResult{Name: name, Success: err == nil}
		if err != nil {
			result.Error = "Upload failed. Check the name, size and destination."
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		http.Error(w, "Select a file.", 400)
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
			failures = append(failures, result.Name)
		}
	}
	if len(failures) == 0 {
		// #nosec G710 -- local path with escaped query and validated segments.
		http.Redirect(w, r, "/"+api.EscapePath(directory)+"?result=saved", http.StatusSeeOther)
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view), Action: "upload", Error: "Failed: " + strings.Join(failures, ", ")}
	page.Title = "Upload"
	page.Path = folderURL(directory)
	_ = s.managementFields(r, p, &page, directory)
	s.renderManagement(w, page)
}
