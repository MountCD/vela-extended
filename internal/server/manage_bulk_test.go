package server_test

import (
	"bytes"
	"net/url"
	"testing"
)

func TestBulkDispatch(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	h.upload("a", "a")
	values := url.Values{"action": {"metadata"}}
	expectStatus(t, h.postManagement(cookie, "bulk", values), 400)
	values.Set("selected", "a")
	form := h.postManagement(cookie, "bulk", values)
	expectStatus(t, form, 200)
	if !bytes.Contains(form.body, []byte(`name="revision"`)) {
		t.Fatal("missing single form")
	}
	values.Set("action", "trash")
	for _, paths := range [][]string{{"a", "a"}, {"a", "other/b"}, make([]string, 1001)} {
		values["selected"] = paths
		expectStatus(t, h.postManagement(cookie, "bulk", values), 422)
	}
	values["selected"] = []string{"a", "missing"}
	missing := h.postManagement(cookie, "bulk", values)
	expectStatus(t, missing, 404)
	if !bytes.Contains(missing.body, []byte("missing")) {
		t.Fatal("missing path")
	}
	expectStatus(t, h.as(cookie, "GET", "/a"), 200)
}
