package config

import "testing"

// TestRenderRawIsVerbatim pins the contract raw syntax exists for: the plugin
// writes the body, so the renderer must not add section headers, quotes or
// key/value padding of its own.
func TestRenderRawIsVerbatim(t *testing.T) {
	body := "<mirror>\n  <id>x</id>\n</mirror>"
	got := Render(FormatRaw, []Entry{{Value: body}})
	if got != body {
		t.Fatalf("Render(raw) = %q, want the body verbatim", got)
	}
}
