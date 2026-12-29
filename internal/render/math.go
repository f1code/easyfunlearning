package render

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// math is a goldmark extension: $…$ and $$…$$ keep their TeX, escaped, for the
// browser to typeset.
type math struct{}

func (math) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, 750)),
		parser.WithInlineParsers(util.Prioritized(mathInlineParser{}, 150)),
	)
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(mathRenderer{}, 500)))
}

var (
	kindMathInline = ast.NewNodeKind("MathInline")
	kindMathBlock  = ast.NewNodeKind("MathBlock")
	dollars        = []byte("$$")
)

// mathInline holds its TeX as a child, so image alt text includes it.
type mathInline struct {
	ast.BaseInline
	display bool
}

func newMathInline(tex []byte, display bool) *mathInline {
	n, s := &mathInline{display: display}, ast.NewString(tex)
	s.SetRaw(true)
	n.AppendChild(n, s)
	return n
}

func (n *mathInline) Kind() ast.NodeKind { return kindMathInline }
func (n *mathInline) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// mathBlock lines include the $$ delimiters.
type mathBlock struct {
	ast.BaseBlock
	closed bool
}

func (n *mathBlock) Kind() ast.NodeKind { return kindMathBlock }
func (n *mathBlock) IsRaw() bool        { return true }
func (n *mathBlock) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// findDelim returns the index of the first delim in line, or -1. It skips
// backslash escapes and code spans.
func findDelim(line, delim []byte) int {
	for i := 0; i < len(line); {
		switch {
		case line[i] == '\\':
			i += 2
		case line[i] == '`':
			run := backticks(line[i:])
			i += run
			for j := i; j < len(line); {
				n := backticks(line[j:])
				if n == run {
					i = j + n
					break
				}
				j += max(n, 1)
			}
		case bytes.HasPrefix(line[i:], delim):
			return i
		default:
			i++
		}
	}
	return -1
}

func backticks(b []byte) int {
	return len(b) - len(bytes.TrimLeft(b, "`"))
}

type mathInlineParser struct{}

func (mathInlineParser) Trigger() []byte { return []byte{'$'} }

func (mathInlineParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if rest, ok := bytes.CutPrefix(line, dollars); ok {
		end := findDelim(rest, dollars)
		if end < 0 || util.IsBlank(rest[:end]) {
			return nil
		}
		block.Advance(end + 4)
		return newMathInline(rest[:end], true)
	}

	// As in pandoc, the next $ closes the math or there is none.
	rest := line[1:]
	end := findDelim(rest, dollars[:1])
	if end < 1 || len(bytes.TrimSpace(rest[:end])) != end ||
		end+1 < len(rest) && util.IsNumeric(rest[end+1]) {
		return nil
	}
	block.Advance(end + 2)
	return newMathInline(rest[:end], false)
}

type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte             { return []byte{'$'} }
func (mathBlockParser) CanInterruptParagraph() bool { return true }
func (mathBlockParser) CanAcceptIndentedLine() bool { return false }

func (mathBlockParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, segment := reader.PeekLine()
	rest, ok := bytes.CutPrefix(line[pc.BlockOffset():], dollars)
	if !ok || bytes.HasPrefix(rest, dollars[:1]) {
		return nil, parser.NoChildren
	}
	end := findDelim(rest, dollars)
	if end < 0 && !closesLater(reader.Source(), segment, pc) ||
		end >= 0 && (util.IsBlank(rest[:end]) || !util.IsBlank(rest[end+2:])) {
		return nil, parser.NoChildren
	}
	n := &mathBlock{closed: end >= 0}
	n.Lines().Append(segment)
	return n, parser.NoChildren
}

func (mathBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	n := node.(*mathBlock)
	line, segment := reader.PeekLine()
	if n.closed || util.IsBlank(line) {
		return parser.Close
	}
	n.Lines().Append(segment)
	n.closed = closes(line)
	return parser.Continue | parser.NoChildren
}

// Close turns the block back into text when a blank line or the end of its
// quote or list item came before the closing $$.
func (mathBlockParser) Close(node ast.Node, reader text.Reader, pc parser.Context) {
	if n := node.(*mathBlock); !n.closed {
		p := ast.NewParagraph()
		p.SetLines(n.Lines())
		n.Parent().ReplaceChild(n.Parent(), n, p)
		parser.NewParagraphParser().Close(p, reader, pc)
	}
}

// closes reports whether the first $$ in line ends it.
func closes(line []byte) bool {
	i := findDelim(line, dollars)
	return i >= 0 && util.IsBlank(line[i+2:])
}

var blockEndKey = parser.NewContextKey()

// blockEnd is the offset of the line that ends a block: a closer, a blank line
// or the end of the source.
type blockEnd struct {
	at     int
	closed bool
}

// closesLater reports whether a line after opener closes a block before a blank
// line. It keeps the last end found, so many unclosed $$ cost one scan.
func closesLater(source []byte, opener text.Segment, pc parser.Context) bool {
	from := opener.Stop
	end, ok := pc.Get(blockEndKey).(blockEnd)
	if !ok || end.at < from {
		end = blockEnd{at: from}
		// source still has the > of each quote around the opener.
		lineStart := bytes.LastIndexByte(source[:opener.Start], '\n') + 1
		quotes := bytes.Count(source[lineStart:opener.Start], []byte(">"))
		for line := range bytes.Lines(source[from:]) {
			blank := util.IsBlank(bytes.TrimLeft(line, "> \t")) && bytes.Count(line, []byte(">")) <= quotes
			if end.closed = closes(line); end.closed || blank {
				break
			}
			end.at += len(line)
		}
		pc.Set(blockEndKey, end)
	}
	return end.closed
}

const displayOpen, displayEnd = `<div class="math display">`, `</div>`

type mathRenderer struct{}

func (mathRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMathInline, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		open, end := `<span class="math inline">`, `</span>`
		if node.(*mathInline).display {
			open, end = displayOpen, displayEnd
		}
		if entering {
			_, _ = w.WriteString(open)
		} else {
			_, _ = w.WriteString(end)
		}
		return ast.WalkContinue, nil
	})
	reg.Register(kindMathBlock, func(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			tex := bytes.TrimSpace(node.Lines().Value(source))
			tex = bytes.TrimSuffix(bytes.TrimPrefix(tex, dollars), dollars)
			_, _ = w.WriteString(displayOpen)
			_, _ = w.Write(util.EscapeHTML(bytes.TrimSpace(tex)))
			_, _ = w.WriteString(displayEnd + "\n")
		}
		return ast.WalkContinue, nil
	})
}
