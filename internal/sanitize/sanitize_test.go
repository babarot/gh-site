package sanitize

import (
	"net/url"
	"strings"
	"testing"
)

var opts = Options{Host: "github.com", Proxy: func(u string) string { return "/proxy?u=" + url.QueryEscape(u) }}

func TestNothingRuns(t *testing.T) {
	for _, in := range []string{
		`<script>alert(1)</script>`,
		`<img src="https://camo.githubusercontent.com/x" onerror="alert(1)">`,
		`<a href="javascript:alert(1)">x</a>`,
		`<iframe src="https://example.com"></iframe>`,
		`<p style="background:url(javascript:alert(1))">x</p>`,
		`<svg onload="alert(1)"></svg>`,
		`<object data="x"></object><embed src="x">`,
		`<form action="/api/favorites" method="post"><button>go</button></form>`,
		`<a href="https://example.com" onclick="alert(1)">x</a>`,
		`<input type="text" value="x" onfocus="alert(1)" autofocus>`,
		`<img src="data:image/svg+xml;base64,PHN2Zz4=">`,
		`<meta http-equiv="refresh" content="0;url=https://example.com">`,
		`<base href="https://example.com/">`,
		`<math><mi xlink:href="javascript:alert(1)">x</mi></math>`,
	} {
		out := HTML(in, opts)
		for _, bad := range []string{"<script", "onerror", "javascript:", "<iframe", "style=", "<svg", "onload", "<object", "<embed", "<form", "onclick", "onfocus", `type="text"`, "data:", "<meta", "<base", "xlink"} {
			if strings.Contains(strings.ToLower(out), bad) {
				t.Errorf("%s\n-> %s keeps %s", in, out, bad)
			}
		}
	}
}

func TestWhatGitHubDrawsIsKept(t *testing.T) {
	in := `<h2 dir="auto">Steps</h2>
<ul class="contains-task-list"><li class="task-list-item"><input type="checkbox" class="task-list-item-checkbox" checked disabled> done</li></ul>
<div class="highlight highlight-source-go"><pre><span class="pl-k">func</span> main()</pre></div>
<details><summary>More</summary><p>Hidden <g-emoji class="g-emoji" alias="tada">🎉</g-emoji> <kbd>Ctrl</kbd></p></details>
<table><thead><tr><th align="left">a</th></tr></thead><tbody><tr><td>b</td></tr></tbody></table>
<a class="user-mention notranslate" href="https://github.com/octocat">@octocat</a>`
	out := HTML(in, opts)
	for _, want := range []string{`<h2 dir="auto">`, `<input type="checkbox" class="task-list-item-checkbox" checked="" disabled=""/>`,
		`<span class="pl-k">func</span>`, `<details><summary>More</summary>`, `<g-emoji class="g-emoji" alias="tada">`, `<kbd>Ctrl</kbd>`,
		`<th align="left">`, `class="user-mention notranslate"`} {
		if !strings.Contains(out, want) {
			t.Errorf("lost %s:\n%s", want, out)
		}
	}
}

func TestImagesGoThroughTheProxy(t *testing.T) {
	out := HTML(`<p><a target="_blank" rel="noopener noreferrer" href="https://github.com/user-attachments/assets/5f3e"><img src="https://github.com/user-attachments/assets/5f3e" alt="shot" style="max-width:100%"></a></p>
<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/octo-org/tool/main/dark.png 2x"><img src="https://raw.githubusercontent.com/octo-org/tool/main/light.png"></picture>
<img src="/relative.png">`, opts)
	for _, want := range []string{
		`<img src="/proxy?u=https%3A%2F%2Fgithub.com%2Fuser-attachments%2Fassets%2F5f3e" alt="shot" loading="lazy"/>`,
		`srcset="/proxy?u=https%3A%2F%2Fraw.githubusercontent.com%2Focto-org%2Ftool%2Fmain%2Fdark.png 2x"`,
		// a relative image has nothing to load
		`<img/>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s:\n%s", want, out)
		}
	}
}

func TestLinks(t *testing.T) {
	out := HTML(`<a href="https://github.com/octo-org/tool/issues/12#issuecomment-3">#12</a>
<a href="https://github.com/octo-org/tool/pull/14" target="_self">#14</a>
<a href="https://example.com/docs">docs</a>
<a href="#user-content-steps">Steps</a>
<a href="https://ghe.example.com/octo-org/tool/issues/1">other host</a>`, opts)
	for _, want := range []string{
		`<a href="/github.com/octo-org/tool/issues/12#issuecomment-3">#12</a>`,
		`<a href="https://github.com/octo-org/tool/pull/14" target="_blank" rel="noopener noreferrer">#14</a>`,
		`<a href="https://example.com/docs" target="_blank" rel="noopener noreferrer">docs</a>`,
		`<a href="#user-content-steps">Steps</a>`,
		`<a href="https://ghe.example.com/octo-org/tool/issues/1" target="_blank"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s:\n%s", want, out)
		}
	}
}

func TestAttachments(t *testing.T) {
	in := `<img src="https://private-user-images.githubusercontent.com/583231/402011456-5f3e2b1a-7c4d-4e8f-9a0b-1c2d3e4f5a6b.png?jwt=eyJ0eXAi.eyJpc3Mi.sig&amp;x=1" alt="a">`
	want := `<img src="https://github.com/user-attachments/assets/5f3e2b1a-7c4d-4e8f-9a0b-1c2d3e4f5a6b" alt="a">`
	if got := Attachments(in); got != want {
		t.Errorf("got %s", got)
	}
}

func TestMarkdown(t *testing.T) {
	got := Markdown("**Merge** [#2](https://github.com/octo-org/tool/issues/2) <script>alert(1)</script>\n\n| a |\n|---|\n| b |\n\n[x](javascript:alert(1))", Options{Host: "github.com"})
	for _, want := range []string{"<strong>Merge</strong>", `href="/github.com/octo-org/tool/issues/2"`, "<table>"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	for _, bad := range []string{"<script", "javascript:", "alert(1)</script>"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s in %s", bad, got)
		}
	}
}
