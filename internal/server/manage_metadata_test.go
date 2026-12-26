package server_test

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func TestMetadataChangesOnly(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	original := h.upload("note", "text")
	admin := service.Principal{Scope: api.ScopeAdmin}
	expiry := h.ts.Clock.Now().Truncate(time.Minute).Add(116 * time.Second)
	description := strings.Repeat("x", api.MaxDescriptionRunes-1) + "\n"
	obj, err := h.ts.Service.Patch(t.Context(), admin, "note", api.ObjectPatch{Description: api.Some(description), ExpiresAt: api.Some(expiry), Tags: api.Some([]string{"one"})}, original.Revision)
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{"description": {strings.ReplaceAll(description, "\n", "\r\n")}, "csrf": {manageToken(cookie)}, "apply": {"1"}, "path": {"note"}, "id": {obj.ID}, "revision": {fmt.Sprint(obj.Revision)}, "tags": {" ONE, one "}, "expires_at": {expiry.Format("2006-01-02T15:04")}}
	post := func() {
		page := h.do("POST", "/_vela/metadata", "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
		expectStatus(t, page, 303)
	}
	post()
	h.ts.Clock.Advance(2 * time.Minute)
	values.Set("title", "Updated")
	post()
	stored, err := h.ts.Service.Stat(t.Context(), admin, "note")
	if err != nil || stored.Revision != obj.Revision+1 || stored.Description != obj.Description || stored.Title != "Updated" || stored.ExpiresAt == nil || !stored.ExpiresAt.Equal(expiry) {
		t.Fatalf("stored %+v, %v", stored, err)
	}

	values.Set("revision", fmt.Sprint(stored.Revision))
	values.Set("expires_at", "")
	values.Set("content_type", "")
	post()
	stored, err = h.ts.Service.Stat(t.Context(), admin, "note")
	if err != nil || stored.ExpiresAt != nil || !strings.HasPrefix(stored.ContentType, "text/plain") {
		t.Fatalf("clear expiry: %+v, %v", stored, err)
	}
}

func TestMetadataFormRestrictions(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	h.upload("note", "text")
	link := h.symlink(`{"source":"note","path":"link"}`)
	form := h.as(cookie, "GET", "/_vela/metadata?path=link")
	if bytes.Contains(form.body, []byte(`name="content_type"`)) {
		t.Fatal("symlink content type")
	}
	values := url.Values{"csrf": {manageToken(cookie)}, "apply": {"1"}, "path": {"link"}, "id": {link.ID}, "revision": {fmt.Sprint(link.Revision)}, "content_type": {"text/plain"}}
	post := func() resp {
		return h.do("POST", "/_vela/metadata", "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
	}
	expectStatus(t, post(), 422)
	values.Del("content_type")
	tags := make([]string, 33)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	values.Set("tags", strings.Join(tags, ","))
	page := post()
	expectStatus(t, page, 422)
	if !bytes.Contains(page.body, []byte(values.Get("tags"))) || !bytes.Contains(page.body, []byte("tags-message")) {
		t.Fatal("missing tags or error")
	}
}

func TestBulkMetadata(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	h.upload("a", "a")
	h.upload("b", "b")
	values := url.Values{"selected": {"a", "b"}, "apply": {"1"}}
	post := func(status int) resp {
		r := h.postManagement(cookie, "metadata", values)
		expectStatus(t, r, status)
		return r
	}
	if !strings.Contains(string(post(422).body), "Choose at least one change.") {
		t.Fatal("missing neutral error")
	}
	values.Set("expires_action", "set")
	values.Set("expires_at", h.ts.Clock.Now().Add(time.Hour).Format("2006-01-02T15:04"))
	values.Set("tag_action", "add")
	values.Set("tags", "one")
	values.Set("disposition", "attachment")
	post(303)
	values.Set("expires_action", "clear")
	values.Set("tag_action", "remove")
	values.Set("disposition", "")
	post(303)
	for _, path := range values["selected"] {
		obj, err := h.ts.Service.Stat(t.Context(), service.Principal{Scope: api.ScopeAdmin}, path)
		if err != nil || obj.ExpiresAt != nil || len(obj.Tags) != 0 || obj.Disposition != "attachment" {
			t.Fatalf("unexpected metadata: %+v %v", obj, err)
		}
	}
	tags := make([]string, 32)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	values.Set("tag_action", "replace")
	values.Set("tags", strings.Join(tags, ","))
	values.Set("selected", "b")
	post(303)
	values["selected"] = []string{"a", "b"}
	values.Set("tag_action", "add")
	values.Set("tags", "extra")
	post(422)
	obj, err := h.ts.Service.Stat(t.Context(), service.Principal{Scope: api.ScopeAdmin}, "a")
	if err != nil || len(obj.Tags) != 0 {
		t.Fatal("partial update")
	}
	values.Set("tag_action", "replace")
	values.Set("tags", "")
	post(303)
}
