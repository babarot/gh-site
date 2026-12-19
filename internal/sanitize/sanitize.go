// Package sanitize makes the HTML GitHub draws (bodyHTML) safe to put in
// gh-site's pages. The pages can write to GitHub with the user's token, so
// nothing in an issue or a comment may run there: tags and attributes are
// cut to an allow list. Images are then loaded through the server, which
// adds the token where GitHub needs it, and links to issues open in
// gh-site.
package sanitize

import (
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Options say how to rewrite what is kept.
type Options struct {
	// Host is the GitHub host, whose issue links open in gh-site.
	Host string
	// Proxy turns an image's URL into the one the page loads it from.
	Proxy func(url string) string
}

var safeClass = regexp.MustCompile(`^[A-Za-z0-9_ -]*$`)

// policy is what GitHub's bodyHTML may keep: what Markdown makes, and the
// few elements GitHub adds (task list boxes, emoji, collapsed sections).
func policy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Matching(safeClass).Globally()
	p.AllowElements("details", "summary", "kbd", "picture")
	p.AllowAttrs("open").OnElements("details")
	p.AllowAttrs("alias").OnElements("g-emoji")
	p.AllowElements("g-emoji")
	p.AllowAttrs("srcset", "media").OnElements("source")
	p.AllowElements("source")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowAttrs("aria-label", "aria-hidden").Globally()
	p.AllowAttrs("dir").Matching(regexp.MustCompile(`^(auto|ltr|rtl)$`)).Globally()
	p.AllowURLSchemes("http", "https", "mailto")
	p.RequireParseableURLs(true)
	return p
}

// HTML returns raw with only what policy allows, images loaded through
// o.Proxy, issue links of o.Host made gh-site's own, and other links
// opening in a new tab.
func HTML(raw string, o Options) string {
	safe := policy().Sanitize(raw)
	nodes, err := html.ParseFragment(strings.NewReader(safe), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return ""
	}
	issue := issueLink(o.Host)
	var b strings.Builder
	for _, n := range nodes {
		walk(n, func(n *html.Node) { rewrite(n, o, issue) })
		if err := html.Render(&b, n); err != nil {
			return ""
		}
	}
	return b.String()
}

func walk(n *html.Node, f func(*html.Node)) {
	if n.Type == html.ElementNode {
		f(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}

func issueLink(host string) *regexp.Regexp {
	if host == "" {
		host = "github.com"
	}
	return regexp.MustCompile(`^https://` + regexp.QuoteMeta(host) + `/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/(\d+)(#[A-Za-z0-9_-]*)?$`)
}

func rewrite(n *html.Node, o Options, issue *regexp.Regexp) {
	switch n.DataAtom {
	case atom.Img:
		src := attr(n, "src")
		if !strings.HasPrefix(src, "https://") || o.Proxy == nil {
			n.Attr = without(n.Attr, "src")
			return
		}
		set(n, "src", o.Proxy(src))
		set(n, "loading", "lazy")
	case atom.Source:
		var out []string
		for c := range strings.SplitSeq(attr(n, "srcset"), ",") {
			f := strings.Fields(c)
			if len(f) == 0 || !strings.HasPrefix(f[0], "https://") || o.Proxy == nil {
				continue
			}
			f[0] = o.Proxy(f[0])
			out = append(out, strings.Join(f, " "))
		}
		set(n, "srcset", strings.Join(out, ", "))
	case atom.A:
		href := attr(n, "href")
		n.Attr = without(without(n.Attr, "target"), "rel")
		if m := issue.FindStringSubmatch(href); m != nil {
			set(n, "href", "/github.com/"+m[1]+"/issues/"+m[2]+m[3])
			return
		}
		if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			set(n, "target", "_blank")
			set(n, "rel", "noopener noreferrer")
		}
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

func set(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func without(as []html.Attribute, key string) []html.Attribute {
	out := as[:0]
	for _, a := range as {
		if a.Key != key {
			out = append(out, a)
		}
	}
	return out
}

// privateImage is an image attached to an issue as GitHub draws it: on a
// host that signs the URL for five minutes. The file name holds the ID of
// the attachment.
var privateImage = regexp.MustCompile(`https://private-user-images\.githubusercontent\.com/\d+/\d+-([0-9a-fA-F-]{36})\.[A-Za-z0-9]+\?jwt=[^"'\s<>]*`)

// Attachments rewrites the images attached to an issue to the URL that
// does not expire, github.com/user-attachments/assets/<id>, which GitHub
// answers with the token. HTML kept for later goes through this first.
func Attachments(raw string) string {
	return privateImage.ReplaceAllString(raw, "https://github.com/user-attachments/assets/$1")
}
