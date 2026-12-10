package highlight

import (
	"strings"
	"testing"
)

// TestHighlight_EscapesMarkup ensures file content can never reach the browser
// as markup, whatever the file contains.
func TestHighlight_EscapesMarkup(t *testing.T) {
	for _, name := range []string{"page.html", "notes.txt", "weird.unknownext"} {
		t.Run(name, func(t *testing.T) {
			res := Highlight(name, `<script>alert("x")</script>`)
			if strings.Contains(res.HTML, "<script>") {
				t.Errorf("unescaped markup in output: %s", res.HTML)
			}
			if !strings.Contains(res.HTML, "&lt;") {
				t.Errorf("expected escaped markup, got: %s", res.HTML)
			}
		})
	}
}

// TestPlainResult covers the fallback used when highlighting fails.
func TestPlainResult(t *testing.T) {
	res := plainResult("<b>&</b>")
	if strings.Contains(res.HTML, "<b>") {
		t.Errorf("unescaped markup in fallback: %s", res.HTML)
	}
	if res.Language != "plaintext" {
		t.Errorf("expected plaintext, got %q", res.Language)
	}
}

// TestBlock checks that a code sample is highlighted without line anchors, and
// that a sample in an unknown language is still escaped.
func TestBlock(t *testing.T) {
	res := Block("go", "func x() {}")
	if !strings.Contains(res, `class="kd"`) {
		t.Errorf("expected highlighted go code, got: %s", res)
	}
	if strings.Contains(res, `id="L`) || strings.Contains(res, `class="ln"`) {
		t.Errorf("expected no line numbers, got: %s", res)
	}

	for _, lang := range []string{"", "nosuchlang"} {
		res := Block(lang, `<script>alert("x")</script>`)
		if strings.Contains(res, "<script>") {
			t.Errorf("unescaped markup for language %q: %s", lang, res)
		}
	}
}
