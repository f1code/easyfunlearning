package render

import (
	"strings"
	"testing"
)

func check(t *testing.T, src, want string) {
	t.Helper()
	if got := strings.TrimSpace(string(HTML(src))); got != want {
		t.Errorf("HTML(%q)\n got %s\nwant %s", src, got, want)
	}
}

func TestHTMLShowsTagsAsText(t *testing.T) {
	check(t, "<script>alert(1)</script>", "<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>")
	check(t, "a<b>c", "<p>a&lt;b&gt;c</p>")
}

func TestHTMLDropsScriptLinks(t *testing.T) {
	check(t, "[x](javascript:alert(1))", `<p><a href="">x</a></p>`)
}

func TestHTMLGFM(t *testing.T) {
	check(t, "a\nb", "<p>a<br>\nb</p>")
	check(t, "~~x~~", "<p><del>x</del></p>")
	for src, want := range map[string]string{
		"|a|b|\n|-|-|\n|1|2|": "<td>1</td>",
		"- [x] done":          `<input checked="" disabled="" type="checkbox"> done`,
	} {
		if got := string(HTML(src)); !strings.Contains(got, want) {
			t.Errorf("HTML(%q) = %s, want it to contain %s", src, got, want)
		}
	}
}
