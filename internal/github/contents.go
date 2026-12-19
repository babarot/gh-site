package github

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Content is a file of a repository's default branch.
type Content struct {
	// Type is file, dir, symlink or submodule; only a file has Data.
	Type string
	Size int
	Data []byte
}

// Contents reads path of repo's default branch. A path that does not exist
// is ErrNotFound.
func (c *Client) Contents(ctx context.Context, repo, path string) (Content, error) {
	var segs []string
	for s := range strings.SplitSeq(path, "/") {
		segs = append(segs, url.PathEscape(s))
	}
	var r struct {
		Type     string `json:"type"`
		Size     int    `json:"size"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	err := c.getJSON(ctx, "repos/"+repo+"/contents/"+strings.Join(segs, "/"), &r)
	if he, ok := errors.AsType[*HTTPError](err); ok && he.Status == http.StatusNotFound {
		return Content{}, fmt.Errorf("%s %s: %w", repo, path, ErrNotFound)
	}
	if err != nil {
		return Content{}, err
	}
	out := Content{Type: r.Type, Size: r.Size}
	if r.Type == "file" && r.Encoding == "base64" {
		out.Data, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(r.Content, "\n", ""))
		if err != nil {
			return Content{}, fmt.Errorf("%s %s: %w", repo, path, err)
		}
	}
	return out, nil
}
