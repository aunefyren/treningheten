package controllers

import (
	"testing"

	"github.com/aunefyren/treningheten/middlewares"
)

// Every route a takeover flow allows must exist: a typo in the allowlist would lock the
// flow's own page out of the API (docs/takeover.md).
func TestFlowAllowedRoutesExist(t *testing.T) {
	h := newAPIHarness(t)
	registered := map[string]bool{}
	for _, route := range h.router.Routes() {
		registered[route.Path] = true
	}
	for flow, routes := range middlewares.FlowAllowedRoutes {
		for _, route := range routes {
			if !registered[route] {
				t.Errorf("flow %q allows %s, which is not a registered route", flow, route)
			}
		}
	}
}
