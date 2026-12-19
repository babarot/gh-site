package diff

import (
	"testing"

	"github.com/babarot/gh-site/internal/model"
)

const sample = `diff --git a/README.md b/README.md
index 1111111..2222222 100644
--- a/README.md
+++ b/README.md
@@ -1,3 +1,4 @@ # Tool
 # Tool
-A tool.
+A tool for octocat.
+
 Use it.
diff --git a/old.go b/new.go
similarity index 90%
rename from old.go
rename to new.go
index 3333333..4444444 100644
--- a/old.go
+++ b/new.go
@@ -10 +10 @@ func main() {
-	println("hi")
+	println("hello")
\ No newline at end of file
diff --git a/logo.png b/logo.png
new file mode 100644
index 0000000..5555555
Binary files /dev/null and b/logo.png differ
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index 6666666..0000000
--- a/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
-bye
diff --git "a/sp ace\tx.txt" "b/sp ace\tx.txt"
new file mode 100644
--- /dev/null
+++ "b/sp ace\tx.txt"
@@ -0,0 +1 @@
+x
`

func TestSplit(t *testing.T) {
	files := Split([]byte(sample))
	want := []model.DiffFile{
		{Path: "README.md", Status: "modified", Additions: 2, Deletions: 1, Lines: 6},
		{Path: "new.go", OldPath: "old.go", Status: "renamed", Additions: 1, Deletions: 1, Lines: 4},
		{Path: "logo.png", Status: "added", Binary: true},
		{Path: "gone.txt", Status: "removed", Deletions: 1, Lines: 2},
		{Path: "sp ace\tx.txt", Status: "added", Additions: 1, Lines: 2},
	}
	if len(files) != len(want) {
		t.Fatalf("%d files", len(files))
	}
	for i, f := range files {
		if f.Path != want[i].Path || f.OldPath != want[i].OldPath || f.Status != want[i].Status || f.Binary != want[i].Binary ||
			f.Additions != want[i].Additions || f.Deletions != want[i].Deletions || f.Lines != want[i].Lines {
			t.Errorf("file %d: %+v, want %+v", i, f.DiffFile, want[i])
		}
	}
	if string(files[3].Patch[:len("diff --git a/gone")]) != "diff --git a/gone" {
		t.Errorf("patch %q", files[3].Patch)
	}
}

func TestParse(t *testing.T) {
	files := Split([]byte(sample))
	hs := Parse(files[0].Patch)
	if len(hs) != 1 || hs[0].Section != "# Tool" || hs[0].NewLines != 4 {
		t.Fatalf("%+v", hs)
	}
	got := hs[0].Lines
	want := []model.DiffLine{
		{Kind: ' ', Old: 1, New: 1, Text: "# Tool"},
		{Kind: '-', Old: 2, Text: "A tool."},
		{Kind: '+', New: 2, Text: "A tool for octocat."},
		{Kind: '+', New: 3, Text: ""},
		{Kind: ' ', Old: 3, New: 4, Text: "Use it."},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	hs = Parse(files[1].Patch)
	if l := hs[0].Lines; len(l) != 3 || l[0].Old != 10 || l[1].New != 10 || l[2].Kind != '\\' || l[2].Text != "No newline at end of file" {
		t.Errorf("%+v", l)
	}
}
