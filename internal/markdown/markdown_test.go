package markdown

import (
	"regexp"
	"strings"
	"testing"
)

// blockRe finds the opening tag of each element with line attributes.
var blockRe = regexp.MustCompile(`<(\w+)[^>]* data-line="(\d+)" data-line-end="(\d+)"`)

// blocks renders source and returns each element with line attributes as
// "tag start-end", in document order.
func blocks(t *testing.T, source string) []string {
	t.Helper()
	out, err := Render([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, m := range blockRe.FindAllStringSubmatch(out, -1) {
		found = append(found, m[1]+" "+m[2]+"-"+m[3])
	}
	return found
}

// expectBlocks fails the test when the blocks of source differ from want.
func expectBlocks(t *testing.T, source string, want ...string) {
	t.Helper()
	got := blocks(t, source)
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("blocks:\n got: %v\nwant: %v", got, want)
	}
}

func TestRender_Headings(t *testing.T) {
	expectBlocks(t, "# ATX\n\nSetext\n======\n\n## Second\n",
		"h1 1-1", "h1 3-4", "h2 6-6")
}

func TestRender_ParagraphWithLazyLines(t *testing.T) {
	expectBlocks(t, "First line\nlazy line\n\n\n> quoted\nlazy\n\nlast\n",
		"p 1-2", "blockquote 5-6", "p 8-8")
}

func TestRender_ThematicBreak(t *testing.T) {
	expectBlocks(t, "above\n\n---\n\nbelow\n", "p 1-1", "hr 3-3", "p 5-5")
}

func TestRender_NestedLists(t *testing.T) {
	source := "- a\n- b\n  - nested\n  - nested two\n\n  more b\n- c\n"
	expectBlocks(t, source,
		"ul 1-7", "li 1-1", "li 2-6", "li 3-3", "li 4-4", "li 7-7")
}

func TestRender_Table(t *testing.T) {
	source := "| h1 | h2 |\n|----|----|\n| a | b |\n| c | d |\n\nafter\n"
	expectBlocks(t, source,
		"table 1-4", "thead 1-2", "tr 3-3", "tr 4-4", "p 6-6")
}

func TestRender_CodeBlocks(t *testing.T) {
	source := "```go\nfunc x() {}\n```\n\n    indented\n\nafter\n"
	expectBlocks(t, source, "div 1-3", "div 5-5", "p 7-7")
}

// TestRender_OpenFenceAtEnd checks that a fence that is never closed runs to
// the last line of the file that is not blank.
func TestRender_OpenFenceAtEnd(t *testing.T) {
	expectBlocks(t, "text\n\n```\ncode\nmore\n\n\n", "p 1-1", "div 3-5")
}

func TestRender_HighlightsByLanguage(t *testing.T) {
	cases := map[string]struct {
		source      string
		highlighted bool
	}{
		"known language":   {"```go\nfunc x() {}\n```\n", true},
		"unknown language": {"```nosuchlang\nfunc x() {}\n```\n", false},
		"no language":      {"```\nfunc x() {}\n```\n", false},
		"indented":         {"    func x() {}\n", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := Render([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, `class="chroma"`) {
				t.Errorf("expected a chroma block, got: %s", out)
			}
			if got := strings.Contains(out, `class="kd"`); got != tc.highlighted {
				t.Errorf("expected highlighted=%v, got: %s", tc.highlighted, out)
			}
			if strings.Contains(out, `id="L`) {
				t.Errorf("code block must not carry line anchors: %s", out)
			}
		})
	}
}

func TestRender_RemovesRawHTML(t *testing.T) {
	source := "<script>alert(1)</script>\n\nText with <b onclick=\"x()\">inline</b> HTML.\n\n[link](javascript:alert(1))\n"
	out, err := Render([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "onclick", "javascript:"} {
		if strings.Contains(out, bad) {
			t.Errorf("found %q in output: %s", bad, out)
		}
	}
}
