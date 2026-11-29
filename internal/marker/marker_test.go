package marker

import (
	"strings"
	"testing"
)

// TestReplaceAtInsertsAfterAnchor pins the placement rule Maven needs: the
// mirror block has to land on the line *after* <mirrors> so it is the first
// match (Maven picks the first mirror and never merges them).
func TestReplaceAtInsertsAfterAnchor(t *testing.T) {
	original := "<settings>\n  <mirrors>\n    <mirror><id>corp</id></mirror>\n  </mirrors>\n</settings>\n"
	got, err := ReplaceAt(original,
		Block{Name: "m", Format: XML, Body: "    <mirror><id>keep-mirrors</id></mirror>"},
		"", "<mirrors>")
	if err != nil {
		t.Fatalf("ReplaceAt: %v", err)
	}
	want := "<settings>\n  <mirrors>\n" +
		"<!-- >>> keep-mirrors:m >>> -->\n" +
		"    <mirror><id>keep-mirrors</id></mirror>\n" +
		"<!-- <<< keep-mirrors:m <<< -->\n" +
		"    <mirror><id>corp</id></mirror>\n  </mirrors>\n</settings>\n"
	if got != want {
		t.Fatalf("insert-after produced:\n%q\nwant:\n%q", got, want)
	}
	if back := Remove(got, "m", XML); back != original {
		t.Errorf("removing the inserted block did not restore the original:\n got %q\nwant %q", back, original)
	}
}

// TestReplaceAtInsertsBeforeAnchor covers the other placement: a whole
// <mirrors> element goes before </settings>.
func TestReplaceAtInsertsBeforeAnchor(t *testing.T) {
	original := "<settings>\n</settings>\n"
	got, err := ReplaceAt(original,
		Block{Name: "m", Format: XML, Body: "  <mirrors/>"}, "</settings>", "")
	if err != nil {
		t.Fatalf("ReplaceAt: %v", err)
	}
	if !strings.Contains(got, "  <mirrors/>\n<!-- <<< keep-mirrors:m <<< -->\n</settings>") {
		t.Errorf("block was not placed before the anchor:\n%s", got)
	}
}

// TestReplaceAtMissingAnchorFails: appending at end-of-file would put an XML
// block outside the root element, and the file would still be written. Failing
// is the only safe outcome.
func TestReplaceAtMissingAnchorFails(t *testing.T) {
	if _, err := ReplaceAt("nothing here\n", Block{Name: "m", Format: XML, Body: "x"},
		"</settings>", ""); err == nil {
		t.Fatal("a missing anchor was accepted; the block would have been appended")
	}
}

// TestReplaceAtRejectsTwoAnchors keeps the placement unambiguous.
func TestReplaceAtRejectsTwoAnchors(t *testing.T) {
	if _, err := ReplaceAt("a\n", Block{Name: "m", Format: Hash, Body: "k = v"},
		"a", "a"); err == nil {
		t.Fatal("before and after were both accepted")
	}
}

// TestReplaceAtExistingBlockIgnoresAnchor: once a block exists its position is
// the user's formatting, so an anchor that no longer matches must not turn a
// rewrite into an error.
func TestReplaceAtExistingBlockIgnoresAnchor(t *testing.T) {
	first := Replace("a = 1\n", Block{Name: "t", Format: Hash, Body: "k = v"})
	got, err := ReplaceAt(first, Block{Name: "t", Format: Hash, Body: "k = w"}, "no-such-line", "")
	if err != nil {
		t.Fatalf("ReplaceAt on an existing block: %v", err)
	}
	if !strings.Contains(got, "k = w") {
		t.Errorf("block was not rewritten:\n%s", got)
	}
}

// TestRemoveRoundTrips checks the property that makes "restore default" safe:
// Replace followed by Remove must reproduce the original bytes. A block's
// separator line belongs to the block, not to the file.
func TestRemoveRoundTrips(t *testing.T) {
	cases := []struct{ name, original string }{
		{"no trailing newline", "a = 1\nb = 2"},
		{"trailing newline", "a = 1\nb = 2\n"},
		{"blank line at end", "a = 1\n\n"},
		{"empty file", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rep := Replace(c.original, Block{Name: "t", Format: Hash, Body: "k = v"})
			back := Remove(rep, "t", Hash)
			// Replace normalises the file to end with exactly one newline (a
			// config file should); Remove cannot and should not undo that.
			// The invariant worth pinning is that no *content* is lost.
			want := c.original
			if want != "" && !strings.HasSuffix(want, "\n") {
				want += "\n"
			}
			if back != want {
				t.Errorf("round trip failed:\n original %q\n replace %q\n removed %q\n want    %q",
					c.original, rep, back, want)
			}
		})
	}
}

// TestRemoveLeavesForeignBlankLines is the regression test for a defect that
// collapsed every blank-line run in the whole file, rewriting parts of the
// file the managed block never touched — violating the package invariant that
// content outside the block is byte-identical.
func TestRemoveLeavesForeignBlankLines(t *testing.T) {
	body := "first\n\n\n\nsecond\n" +
		"# >>> keep-mirrors:t >>>\nk = v\n# <<< keep-mirrors:t <<<\n" +
		"third\n\n\n\nfourth\n"

	out := Remove(body, "t", Hash)

	if !strings.HasPrefix(out, "first\n\n\n\nsecond\n") {
		t.Errorf("blank lines BEFORE the block were collapsed:\n%q", out)
	}
	if !strings.HasSuffix(out, "third\n\n\n\nfourth\n") {
		t.Errorf("blank lines AFTER the block were collapsed:\n%q", out)
	}
	if strings.Contains(out, "keep-mirrors") {
		t.Errorf("block was not removed:\n%q", out)
	}
}

// TestRemoveWithoutBlockIsIdentity checks the no-op path.
func TestRemoveWithoutBlockIsIdentity(t *testing.T) {
	body := "just\ncontent\n"
	if got := Remove(body, "t", Hash); got != body {
		t.Errorf("Remove changed a file with no block: %q -> %q", body, got)
	}
}

// TestRemoveIdempotent checks that removing twice is harmless.
func TestRemoveIdempotent(t *testing.T) {
	rep := Replace("a = 1\n", Block{Name: "t", Format: Hash, Body: "k = v"})
	once := Remove(rep, "t", Hash)
	twice := Remove(once, "t", Hash)
	if once != twice {
		t.Errorf("second Remove changed the result: %q -> %q", once, twice)
	}
}

// TestReplaceAndPresent checks the helpers the diff path relies on.
func TestReplaceAndPresent(t *testing.T) {
	original := "a = 1\n"
	rep := Replace(original, Block{Name: "t", Format: Hash, Body: "k = v"})
	if !Present(rep, Block{Name: "t", Format: Hash, Body: "k = v"}) {
		t.Error("Present did not recognise the block Replace just wrote")
	}
	if Present(rep, Block{Name: "t", Format: Hash, Body: "k = other"}) {
		t.Error("Present accepted a different body")
	}
}
