// Package render turns Markdown into HTML that is safe to show on any page.
package render

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// Without the two raw-HTML parsers, tags come out as escaped text; with them,
// goldmark drops tags and loses part of an answer.
var markdown = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(util.PrioritizedSlice(parser.DefaultBlockParsers()).
			Remove(parser.NewHTMLBlockParser())...),
		parser.WithInlineParsers(util.PrioritizedSlice(parser.DefaultInlineParsers()).
			Remove(parser.NewRawHTMLParser())...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
	)),
	goldmark.WithExtensions(extension.GFM, math{}),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

func HTML(src string) template.HTML {
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(src), &buf); err != nil {
		panic(err) // only a failing writer returns an error
	}
	return template.HTML(buf.String())
}
