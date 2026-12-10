package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// boxesReview is a review file with a block comment as the boxes tool writes it.
const boxesReview = "# Code Review\n\n_Started: 2026-12-01_\n\n---\n\n## `docs/setup.md`\n\n" +
	"#### Line 2\n\nA line comment.\n\n```markdown context\n1: ## Install\n2: \n3: Run the installer.\n4: The installer needs root rights,\n5: but you can also use the user mode\n```\n\n" +
	"#### Line 3 to 5 (outdated)\n\nThis paragraph contradicts the install section.\n\n```markdown context\n1: ## Install\n2: \n3: Run the installer.\n4: The installer needs root rights,\n5: but you can also use the user mode\n6: with the --user flag.\n7: \n8: ## Configure\n```\n"

// TestParse_BlockHeading checks that the range and the outdated mark of a block
// comment heading are both read.
func TestParse_BlockHeading(t *testing.T) {
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "REVIEW.md")
	os.WriteFile(mdPath, []byte(boxesReview), 0644)

	data, _, err := parse(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	line := data["docs/setup.md"][2]
	if line == nil || line.EndLine != 0 || line.Outdated {
		t.Errorf("line comment: got %+v", line)
	}
	block := data["docs/setup.md"][3]
	if block == nil {
		t.Fatal("expected a block comment on line 3")
	}
	if block.EndLine != 5 {
		t.Errorf("expected EndLine=5, got %d", block.EndLine)
	}
	if !block.Outdated {
		t.Error("expected the block comment to be outdated")
	}
	if block.Comment != "This paragraph contradicts the install section." {
		t.Errorf("comment: got %q", block.Comment)
	}
	if block.ContextFrom != 1 || len(block.Context) != 8 {
		t.Errorf("context: got from=%d lines=%v", block.ContextFrom, block.Context)
	}
}

// TestParse_BlockHeadingOfOneLine checks that a range which does not end after
// its first line is read as a line comment.
func TestParse_BlockHeadingOfOneLine(t *testing.T) {
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "REVIEW.md")
	content := "# Code Review\n\n_Started: 2026-12-01_\n\n---\n\n## `a.go`\n\n" +
		"#### Line 4 to 4\n\nsame line\n\n#### Line 9 to 7\n\nbackwards\n"
	os.WriteFile(mdPath, []byte(content), 0644)

	data, _, err := parse(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []int{4, 9} {
		ann := data["a.go"][line]
		if ann == nil || ann.EndLine != 0 {
			t.Errorf("line %d: got %+v", line, ann)
		}
	}
}

// TestRoundTrip_BoxesFile checks that a review file the boxes tool wrote stays
// unchanged when it is read and written again.
func TestRoundTrip_BoxesFile(t *testing.T) {
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "REVIEW.md")
	os.WriteFile(mdPath, []byte(boxesReview), 0644)

	st, err := Load(mdPath, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	if written := mustRead(t, mdPath); written != boxesReview {
		t.Errorf("file changed:\n got: %q\nwant: %q", written, boxesReview)
	}
}

// TestSet_BlockComment checks the heading and the context written for a block
// comment, and that both are read back.
func TestSet_BlockComment(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\nl11\nl12\n"), 0644)
	mdPath := filepath.Join(dir, "REVIEW.md")

	st, _ := Load(mdPath, dir)
	if err := st.Set("a.go", 5, 8, "a block"); err != nil {
		t.Fatal(err)
	}

	written := mustRead(t, mdPath)
	if !strings.Contains(written, "\n#### Line 5 to 8\n") {
		t.Errorf("expected a range heading, file is:\n%s", written)
	}

	reloaded, _ := Load(mdPath, dir)
	ann := reloaded.data["a.go"][5]
	if ann == nil {
		t.Fatalf("annotation lost, file was:\n%s", written)
	}
	if ann.EndLine != 8 {
		t.Errorf("expected EndLine=8, got %d", ann.EndLine)
	}
	if want := []string{"l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9", "l10", "l11"}; ann.ContextFrom != 2 || !slices.Equal(ann.Context, want) {
		t.Errorf("context: got from=%d lines=%v", ann.ContextFrom, ann.Context)
	}
}

// TestSet_EndLineRules checks how Set treats end lines that do not describe a
// block inside the file.
func TestSet_EndLineRules(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("l1\nl2\nl3\nl4\nl5\n"), 0644)
	mdPath := filepath.Join(dir, "REVIEW.md")
	st, _ := Load(mdPath, dir)

	for name, tc := range map[string]struct{ line, endLine, want int }{
		"no end line":       {2, 0, 0},
		"same line":         {2, 2, 0},
		"before the line":   {3, 1, 0},
		"inside the file":   {2, 4, 4},
		"after the file":    {2, 99, 5},
		"last line onwards": {5, 9, 0},
	} {
		t.Run(name, func(t *testing.T) {
			if err := st.Set("a.go", tc.line, tc.endLine, "note"); err != nil {
				t.Fatal(err)
			}
			if got := st.data["a.go"][tc.line].EndLine; got != tc.want {
				t.Errorf("expected EndLine=%d, got %d", tc.want, got)
			}
		})
	}
}

// TestCheckDrift_BlockRelocated checks that a moved block comment keeps the
// size of its range.
func TestCheckDrift_BlockRelocated(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "a.go")
	os.WriteFile(srcFile, []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), 0644)
	mdPath := filepath.Join(dir, "REVIEW.md")

	st, _ := Load(mdPath, dir)
	if err := st.Set("a.go", 4, 6, "a block"); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(srcFile, []byte("new1\nnew2\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), 0644)
	if !checkDrift(t, st, "a.go") {
		t.Fatal("expected the block comment to move")
	}
	ann := st.data["a.go"][6]
	if ann == nil {
		t.Fatalf("expected the block comment on line 6, got lines %v", keys(st.data["a.go"]))
	}
	if ann.EndLine != 8 {
		t.Errorf("expected EndLine=8, got %d", ann.EndLine)
	}
	if ann.Outdated {
		t.Error("expected the block comment to not be outdated")
	}
}

// TestCheckDrift_BlockOutdated checks that a change inside the block, outside
// the radius of its first line, makes a block comment outdated.
func TestCheckDrift_BlockOutdated(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "a.go")
	os.WriteFile(srcFile, []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\nl11\nl12\n"), 0644)
	mdPath := filepath.Join(dir, "REVIEW.md")

	st, _ := Load(mdPath, dir)
	if err := st.Set("a.go", 2, 10, "a long block"); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(srcFile, []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nCHANGED\nl10\nl11\nl12\n"), 0644)
	if !checkDrift(t, st, "a.go") {
		t.Fatal("expected drift to be detected")
	}
	ann := st.data["a.go"][2]
	if ann == nil || !ann.Outdated {
		t.Errorf("expected an outdated block comment on line 2, got %+v", ann)
	}
	if ann != nil && ann.EndLine != 10 {
		t.Errorf("expected EndLine=10, got %d", ann.EndLine)
	}
}

// TestCheckDrift_BlockWithoutContext checks that a block comment without
// context adopts the current source of its full block.
func TestCheckDrift_BlockWithoutContext(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\nl11\nl12\n"), 0644)
	mdPath := filepath.Join(dir, "REVIEW.md")

	st, _ := Load(mdPath, dir)
	st.data["a.go"] = map[int]*Annotation{1: {Comment: "no context", EndLine: 6}}

	if !checkDrift(t, st, "a.go") {
		t.Fatal("expected the annotation to adopt the current source")
	}
	ann := st.data["a.go"][1]
	if ann.ContextFrom != 1 || len(ann.Context) != 9 {
		t.Errorf("context: got from=%d lines=%v", ann.ContextFrom, ann.Context)
	}
}

// TestReload_DetectsChangedRange checks that a review file that only changes
// the range of a comment counts as changed.
func TestReload_DetectsChangedRange(t *testing.T) {
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "REVIEW.md")
	os.WriteFile(mdPath, []byte(boxesReview), 0644)

	st, _ := Load(mdPath, dir)
	os.WriteFile(mdPath, []byte(strings.Replace(boxesReview, "Line 3 to 5", "Line 3 to 6", 1)), 0644)

	changed, err := st.Reload()
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Error("expected the changed range to be detected")
	}
}
