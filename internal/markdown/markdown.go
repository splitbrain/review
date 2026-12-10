// Package markdown renders markdown files for review, keeping the source lines
// of each block in the output so that a comment on a rendered block can be
// stored as a comment on the lines it came from.
package markdown

import (
	"bytes"
	"sort"
	"strconv"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"review/internal/highlight"
)

// md is the converter for all markdown files. Raw HTML stays disabled, so the
// content of a file can never run scripts in the page that shows it.
var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(
		parser.WithASTTransformers(util.Prioritized(lineMarker{}, 100)),
	),
	goldmark.WithRendererOptions(
		renderer.WithNodeRenderers(util.Prioritized(codeRenderer{}, 100)),
	),
)

// Render converts markdown source to HTML in which each commentable block
// carries its source lines as data-line and data-line-end attributes.
func Render(source []byte) (string, error) {
	var buf bytes.Buffer
	if err := md.Convert(source, &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// lineMarker is an AST transformer that sets the source lines of each
// commentable block as node attributes.
type lineMarker struct{}

// Transform sets the line attributes on all blocks of the document.
func (lineMarker) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	lines := newLineMap(reader.Source())
	markChildren(doc, lines, lines.trimBlank(1, lines.count()))
}

// markChildren sets the line attributes on the block children of parent and
// on their descendants. The last child ends on parentEnd, the last line of the
// parent.
func markChildren(parent ast.Node, lines lineMap, parentEnd int) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if child.Type() != ast.TypeBlock || child.Pos() < 0 {
			continue
		}
		start := lines.lineOf(child.Pos())
		end := parentEnd
		if next := nextPositioned(child); next != nil {
			end = lines.trimBlank(start, lines.lineOf(next.Pos())-1)
		}
		end = max(start, end)

		if commentable(child) {
			child.SetAttributeString("data-line", strconv.Itoa(start))
			child.SetAttributeString("data-line-end", strconv.Itoa(end))
		}
		markChildren(child, lines, end)
	}
}

// nextPositioned returns the next block sibling of node that knows where it
// starts in the source, or nil when there is none.
func nextPositioned(node ast.Node) ast.Node {
	for next := node.NextSibling(); next != nil; next = next.NextSibling() {
		if next.Type() == ast.TypeBlock && next.Pos() >= 0 {
			return next
		}
	}
	return nil
}

// commentable reports whether a click on the rendered block starts a comment
// on its lines. These are all top level blocks, each list item and each table
// row.
func commentable(node ast.Node) bool {
	if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument {
		return node.Kind() != ast.KindHTMLBlock
	}
	switch node.Kind() {
	case ast.KindListItem, east.KindTableHeader, east.KindTableRow:
		return true
	}
	return false
}

// lineMap finds the line of a byte offset in the source.
type lineMap struct {
	source []byte
	starts []int // byte offset of the start of each line
}

// newLineMap indexes the line starts of source.
func newLineMap(source []byte) lineMap {
	starts := []int{0}
	for i, b := range source {
		if b == '\n' && i+1 < len(source) {
			starts = append(starts, i+1)
		}
	}
	return lineMap{source: source, starts: starts}
}

// count returns the number of lines in the source.
func (m lineMap) count() int {
	return len(m.starts)
}

// lineOf returns the 1-based line that holds the byte at offset.
func (m lineMap) lineOf(offset int) int {
	return sort.Search(len(m.starts), func(i int) bool { return m.starts[i] > offset })
}

// trimBlank returns the last line from start to end that is not blank, or
// start when all of them are blank.
func (m lineMap) trimBlank(start, end int) int {
	for end > start && m.blank(end) {
		end--
	}
	return end
}

// blank reports whether the 1-based line holds only white space.
func (m lineMap) blank(line int) bool {
	from := m.starts[line-1]
	to := len(m.source)
	if line < len(m.starts) {
		to = m.starts[line]
	}
	return len(bytes.TrimSpace(m.source[from:to])) == 0
}

// codeRenderer renders fenced and indented code blocks highlighted, inside a
// wrapper that carries the line attributes.
type codeRenderer struct{}

// RegisterFuncs registers the code block renderer for both kinds of code block.
func (codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, renderCode)
	reg.Register(ast.KindCodeBlock, renderCode)
}

// renderCode writes a code block, highlighted in the language of its fence.
func renderCode(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}

	lang := ""
	if fenced, ok := node.(*ast.FencedCodeBlock); ok {
		lang = string(fenced.Language(source))
	}
	var code bytes.Buffer
	segments := node.Lines()
	for i := range segments.Len() {
		segment := segments.At(i)
		code.Write(segment.Value(source))
	}

	_, _ = w.WriteString(`<div class="md-code"`)
	html.RenderAttributes(w, node, nil)
	_, _ = w.WriteString(">")
	_, _ = w.WriteString(highlight.Block(lang, code.String()))
	_, _ = w.WriteString("</div>\n")
	return ast.WalkSkipChildren, nil
}
