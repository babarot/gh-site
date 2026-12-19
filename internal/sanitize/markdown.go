package sanitize

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

// Markdown draws text, Markdown an AI wrote, as HTML made safe as HTML
// makes GitHub's. Raw HTML in it is dropped: goldmark leaves it out unless
// told otherwise, and the allow list is applied after all the same.
func Markdown(text string, o Options) string {
	var b bytes.Buffer
	if err := md.Convert([]byte(text), &b); err != nil {
		return ""
	}
	return HTML(b.String(), o)
}
