package render

import (
	"strings"
	"testing"
	"time"
)

func inline(tex string) string { return `<span class="math inline">` + tex + `</span>` }
func block(tex string) string  { return `<div class="math display">` + tex + `</div>` }
func displayInText(tex string) string {
	return `<span class="math display">` + tex + `</span>`
}

func TestMath(t *testing.T) {
	const script, escaped = "<script>alert(1)</script>", "&lt;script&gt;alert(1)&lt;/script&gt;"
	for name, c := range map[string]struct{ src, want string }{
		"script inline":           {"$" + script + "$", "<p>" + inline(escaped) + "</p>"},
		"script display":          {"$$" + script + "$$", block(escaped)},
		"script display in text":  {"a $$" + script + "$$ b", "<p>a " + displayInText(escaped) + " b</p>"},
		"script block":            {"$$\n" + script + "\n$$", block(escaped)},
		"no emphasis":             {"$a*b*c$", "<p>" + inline("a*b*c") + "</p>"},
		"no emphasis across math": {"$x_1$ and $x_2$", "<p>" + inline("x_1") + " and " + inline("x_2") + "</p>"},
		"escaped dollar in math":  {`$\$5$`, "<p>" + inline(`\$5`) + "</p>"},

		"prices":              {"$5 and $10", "<p>$5 and $10</p>"},
		"price then math":     {"$5 and $x$", "<p>$5 and " + inline("x") + "</p>"},
		"digit after closing": {"$5 and CA$6", "<p>$5 and CA$6</p>"},
		"space after opening": {"$ x$", "<p>$ x$</p>"},
		"nbsp before closing": {"$5, 10\u00a0$", "<p>$5, 10\u00a0$</p>"},
		"across lines":        {"$a\nb$", "<p>$a<br>\nb$</p>"},
		"escaped opening":     {`\$5`, "<p>$5</p>"},
		"only dollars":        {"$$ $$\n\n$$$$", "<p>$$ $$</p>\n<p>$$$$</p>"},

		"code span":            {"`$x$`", "<p><code>$x$</code></p>"},
		"code span after":      {"$5 `a$`", "<p>$5 <code>a$</code></p>"},
		"fenced code":          {"```\n$$\nx\n$$\n```", "<pre><code>$$\nx\n$$\n</code></pre>"},
		"indented code":        {"    $$x$$", "<pre><code>$$x$$\n</code></pre>"},
		"block, content first": {"$$a\n- b$$", block("a\n- b")},
		"blank line in block":  {"$$ a\n\n*b*\n$$", "<p>$$ a</p>\n<p><em>b</em><br>\n$$</p>"},
		"blank line in quote":  {"> $$ a\n>\n> *b*\n> $$", "<blockquote>\n<p>$$ a</p>\n<p><em>b</em><br>\n$$</p>\n</blockquote>"},
		"list in quote":        {"> $$ a\n> - b\n>\n> $$", "<blockquote>\n<p>$$ a</p>\n<ul>\n<li>b</li>\n</ul>\n<p>$$</p>\n</blockquote>"},
		"lone > in block":      {"$$\nx\n>\ny\n$$", block("x\n&gt;\ny")},
		"lone > in quote":      {"> $$\n> x\n> >\n> y\n> $$", "<blockquote>\n" + block("x\n&gt;\ny") + "\n</blockquote>"},
		"image alt text":       {"![area $x<y$](u)", `<p><img src="u" alt="area x&lt;y"></p>`},
		"block after text":     {"a\n$$\nx\n=\ny\n$$\nb", "<p>a</p>\n" + block("x\n=\ny") + "\n<p>b</p>"},
		"block, CRLF":          {"$$\r\nx\r\n$$\r\n", block("x")},
		"block in quote":       {"> $$\n> x\n> $$", "<blockquote>\n" + block("x") + "\n</blockquote>"},
		"block, never closed":  {"$$ a\n\n*b*", "<p>$$ a</p>\n<p><em>b</em></p>"},
		"quote ends first":     {"> $$ a\n\n$$\nx\n$$", "<blockquote>\n<p>$$ a</p>\n</blockquote>\n" + block("x")},
		"list, quote ends":     {"> $$ a\n> - b\n$$", "<blockquote>\n<p>$$ a</p>\n<ul>\n<li>b<br>\n$$</li>\n</ul>\n</blockquote>"},
		"list, item ends":      {"- $$ a\n  - b\n$$", "<ul>\n<li>$$ a\n<ul>\n<li>b<br>\n$$</li>\n</ul>\n</li>\n</ul>"},
		"list, item ends, tab": {"-\t$$ a\n\t- b\n  $$", "<ul>\n<li>$$ a\n<ul>\n<li>b<br>\n$$</li>\n</ul>\n</li>\n</ul>"},
		"block in item":        {"- $$ a\n  + b\n  $$", "<ul>\n<li>\n" + block("a\n+ b") + "\n</li>\n</ul>"},
		"block in both":        {"> 1. $$\n>    x\n>    $$", "<blockquote>\n<ol>\n<li>\n" + block("x") + "\n</li>\n</ol>\n</blockquote>"},
		"wide tab before $$":   {"1. > \t$$", "<ol>\n<li>\n<blockquote>\n<p>$$</p>\n</blockquote>\n</li>\n</ol>"},
		"two on one line":      {"$$a$$ $$b$$", "<p>" + displayInText("a") + " " + displayInText("b") + "</p>"},
	} {
		t.Run(name, func(t *testing.T) { check(t, c.src, c.want) })
	}
}

// The server accepts 200 KB from anyone on the network.
func TestMathUnclosedIsFast(t *testing.T) {
	for _, s := range []string{"$$a\n", "$$a\n\n", "$a ", "> $$\n\n", "$a` ", "> $$a\n> > $$a\n"} {
		start := time.Now()
		HTML(strings.Repeat(s, 200_000/len(s)))
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%q repeated took %v", s, d)
		}
	}
}
