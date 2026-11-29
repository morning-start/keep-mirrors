package engine_test

import (
	"testing"

	"keep-mirrors/internal/config"
	"keep-mirrors/internal/engine"
)

// TestPlanCarriesRawBodyAndAnchor locks the Lua -> core mapping for the change
// shape raw-syntax plugins use: a verbatim body plus an anchor, instead of
// key/value entries appended at end-of-file.
func TestPlanCarriesRawBodyAndAnchor(t *testing.T) {
	src := `
local M = {}
M.api = { major = 1, minor = 0 }
M.id = "rawdemo"
M.title = "raw demo"
M.presets = { { id = "a", label = "A", opts = {} } }
M.settings = { { key = "x", type = "string", label = "X", default = "" } }
function M.status(ctx) return { installed = true, current = "", healthy = true } end
function M.plan(ctx, opts)
  return { changes = {
    { kind = "config", file = "~/.m2/settings.xml", format = "xml",
      syntax = "raw", block = "maven", body = "<mirror/>",
      after = "<mirrors>" },
    { kind = "config", file = "~/.gradle/init.d/keep-mirrors.gradle",
      format = "slash", syntax = "raw", block = "gradle",
      body = "def x = 1" },
  } }
end
return M
`

	p, _, err := engine.Load(src, engine.DefaultOptions())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Cleanup(p.Close)

	plan, err := p.Plan(testCtx(), map[string]any{})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Changes) != 2 {
		t.Fatalf("plan has %d changes, want 2", len(plan.Changes))
	}
	anchored := plan.Changes[0]
	if anchored.CF != config.FormatRaw {
		t.Errorf("CF = %q, want raw", anchored.CF)
	}
	if anchored.Body != "<mirror/>" {
		t.Errorf("Body = %q", anchored.Body)
	}
	if anchored.InsertAfter != "<mirrors>" || anchored.InsertBefore != "" {
		t.Errorf("anchors = before %q after %q", anchored.InsertBefore, anchored.InsertAfter)
	}
	if got := plan.Changes[1]; got.Body != "def x = 1" || got.InsertAfter != "" || got.InsertBefore != "" {
		t.Errorf("unanchored change = %+v", got)
	}
}
