// Package diff reads git's unified diff, as GitHub's compare answers with
// it: Split cuts it into files, and Parse reads a file into hunks.
package diff

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/babarot/gh-site/internal/model"
)

// File is one file of a diff: what is known of it without reading its
// hunks, and its part of the diff.
type File struct {
	model.DiffFile
	Patch []byte
}

// Split cuts a diff into its files, in order, counting the lines each adds
// and deletes.
func Split(d []byte) []File {
	var files []File
	for len(d) > 0 {
		// each file begins with a line "diff --git a/... b/..."
		start := 0
		if !bytes.HasPrefix(d, []byte("diff --git ")) {
			i := bytes.Index(d, []byte("\ndiff --git "))
			if i < 0 {
				break
			}
			start = i + 1
		}
		d = d[start:]
		end := bytes.Index(d, []byte("\ndiff --git "))
		var part []byte
		if end < 0 {
			part, d = d, nil
		} else {
			part, d = d[:end+1], d[end+1:]
		}
		files = append(files, File{DiffFile: head(part), Patch: part})
	}
	return files
}

// head reads a file's header, and counts its lines.
func head(part []byte) model.DiffFile {
	f := model.DiffFile{Status: "modified"}
	lines := strings.Split(string(part), "\n")
	var a, b string
	if p, ok := strings.CutPrefix(lines[0], "diff --git "); ok {
		a, b = gitPaths(p)
	}
	inHunks := false
	for _, l := range lines[1:] {
		if inHunks {
			switch {
			case strings.HasPrefix(l, "@@"):
			case strings.HasPrefix(l, "+"):
				f.Additions++
			case strings.HasPrefix(l, "-"):
				f.Deletions++
			case l == "":
				continue
			}
			f.Lines++
			continue
		}
		switch {
		case strings.HasPrefix(l, "@@"):
			inHunks = true
			f.Lines++
		case strings.HasPrefix(l, "new file mode"):
			f.Status = "added"
		case strings.HasPrefix(l, "deleted file mode"):
			f.Status = "removed"
		case strings.HasPrefix(l, "rename from "):
			f.Status, a = "renamed", strings.TrimPrefix(l, "rename from ")
		case strings.HasPrefix(l, "rename to "):
			b = strings.TrimPrefix(l, "rename to ")
		case strings.HasPrefix(l, "copy from "):
			f.Status, a = "copied", strings.TrimPrefix(l, "copy from ")
		case strings.HasPrefix(l, "copy to "):
			b = strings.TrimPrefix(l, "copy to ")
		case strings.HasPrefix(l, "--- "):
			if p := strings.TrimPrefix(l, "--- "); p != "/dev/null" {
				a = unquote(strings.TrimPrefix(unquote(p), "a/"))
			}
		case strings.HasPrefix(l, "+++ "):
			if p := strings.TrimPrefix(l, "+++ "); p != "/dev/null" {
				b = unquote(strings.TrimPrefix(unquote(p), "b/"))
			}
		case strings.HasPrefix(l, "Binary files ") || l == "GIT binary patch":
			f.Binary = true
		}
	}
	f.Path = b
	if f.Status == "removed" || b == "" {
		f.Path = a
	}
	if f.Status == "renamed" || f.Status == "copied" {
		f.OldPath = a
	}
	return f
}

// gitPaths reads the paths of "a/x b/y", which may be quoted.
func gitPaths(p string) (a, b string) {
	if strings.HasPrefix(p, `"`) {
		if s, rest, ok := quoted(p); ok {
			return strings.TrimPrefix(s, "a/"), strings.TrimPrefix(unquote(strings.TrimSpace(rest)), "b/")
		}
	}
	// a path with no quotes and the same on both sides: "a/x b/x"
	if n := len(p); n > 4 && (n-3)%2 == 0 {
		h := (n - 3) / 2
		if p[:2] == "a/" && p[h+1:h+3] == "b/" && p[2:h] == p[h+3:] {
			return p[2:h], p[h+3:]
		}
	}
	if x, y, ok := strings.Cut(p, " b/"); ok {
		return strings.TrimPrefix(x, "a/"), y
	}
	return p, p
}

func quoted(p string) (s, rest string, ok bool) {
	for i := 1; i < len(p); i++ {
		switch p[i] {
		case '\\':
			i++
		case '"':
			u, err := strconv.Unquote(p[:i+1])
			if err != nil {
				return "", "", false
			}
			return u, p[i+1:], true
		}
	}
	return "", "", false
}

// unquote reads a path git quoted for its unusual bytes.
func unquote(p string) string {
	if !strings.HasPrefix(p, `"`) {
		return p
	}
	if s, _, ok := quoted(p); ok {
		return s
	}
	return p
}

// Parse reads a file's part of a diff into its hunks.
func Parse(patch []byte) []model.Hunk {
	var hunks []model.Hunk
	var h *model.Hunk
	old, nw := 0, 0
	lines := strings.Split(string(patch), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "@@ ") {
			hunks = append(hunks, hunkHead(l))
			h = &hunks[len(hunks)-1]
			old, nw = h.OldStart, h.NewStart
			continue
		}
		if h == nil || l == "" {
			continue
		}
		switch l[0] {
		case ' ':
			h.Lines = append(h.Lines, model.DiffLine{Kind: ' ', Old: old, New: nw, Text: l[1:]})
			old++
			nw++
		case '-':
			h.Lines = append(h.Lines, model.DiffLine{Kind: '-', Old: old, Text: l[1:]})
			old++
		case '+':
			h.Lines = append(h.Lines, model.DiffLine{Kind: '+', New: nw, Text: l[1:]})
			nw++
		case '\\':
			h.Lines = append(h.Lines, model.DiffLine{Kind: '\\', Text: strings.TrimSpace(l[1:])})
		}
	}
	return hunks
}

// hunkHead reads "@@ -a,b +c,d @@ section".
func hunkHead(l string) model.Hunk {
	var h model.Hunk
	rest := strings.TrimPrefix(l, "@@ ")
	ranges, section, _ := strings.Cut(rest, " @@")
	h.Section = strings.TrimSpace(section)
	for r := range strings.FieldsSeq(ranges) {
		start, count := span(r[1:])
		switch r[0] {
		case '-':
			h.OldStart, h.OldLines = start, count
		case '+':
			h.NewStart, h.NewLines = start, count
		}
	}
	return h
}

// span reads "a,b" or "a", where b is 1 when left out.
func span(s string) (start, count int) {
	a, b, ok := strings.Cut(s, ",")
	start, _ = strconv.Atoi(a)
	count = 1
	if ok {
		count, _ = strconv.Atoi(b)
	}
	return start, count
}
