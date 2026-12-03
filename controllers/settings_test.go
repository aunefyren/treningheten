package controllers

import (
	"net/http"
	"testing"
)

// TestWrappedToggle: Wrapped is on by default; only an admin can switch it, and while it is off
// both Wrapped endpoints answer 404.
func TestWrappedToggle(t *testing.T) {
	h := newAPIHarness(t)
	_, adminToken := h.user("admin@settings.test", true)
	_, token := h.user("user@settings.test", false)

	wrappedEnabled := func() any {
		settings, _ := h.ok("GET", "/api/auth/settings", token, nil)["settings"].(map[string]any)
		return settings["wrapped_enabled"]
	}

	if got := wrappedEnabled(); got != true {
		t.Fatalf("default wrapped_enabled = %v, want true", got)
	}
	h.ok("GET", "/api/auth/wrapped?year=2025", token, nil)

	off := false
	h.expect(http.StatusForbidden, "PUT", "/api/admin/settings", token, map[string]any{"wrapped_enabled": off})
	h.expect(http.StatusBadRequest, "PUT", "/api/admin/settings", adminToken, map[string]any{})
	h.expect(http.StatusBadRequest, "PUT", "/api/admin/settings", adminToken, "{broken")
	if got := wrappedEnabled(); got != true {
		t.Fatalf("rejected updates changed the setting: wrapped_enabled = %v", got)
	}

	result := h.ok("PUT", "/api/admin/settings", adminToken, map[string]any{"wrapped_enabled": off})
	if settings, _ := result["settings"].(map[string]any); settings["wrapped_enabled"] != false {
		t.Errorf("PUT response = %v, want wrapped_enabled false", result)
	}
	if got := wrappedEnabled(); got != false {
		t.Fatalf("after switching off: wrapped_enabled = %v", got)
	}
	h.expect(http.StatusNotFound, "GET", "/api/auth/wrapped?year=2025", token, nil)
	h.expect(http.StatusNotFound, "GET", "/api/auth/wrapped/ai?year=2025", token, nil)
	h.expect(http.StatusNotFound, "GET", "/api/auth/wrapped?year=2025", adminToken, nil)

	h.ok("PUT", "/api/admin/settings", adminToken, map[string]any{"wrapped_enabled": true})
	if got := wrappedEnabled(); got != true {
		t.Fatalf("after switching back on: wrapped_enabled = %v", got)
	}
	h.ok("GET", "/api/auth/wrapped?year=2025", token, nil)
}
