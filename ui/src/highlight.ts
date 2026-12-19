// Syntax highlighting of the lines of a diff, with highlight.js. It is
// loaded the first time a diff is shown, apart from the rest of the page.
import { useEffect, useState } from "react";

type HLJS = typeof import("highlight.js/lib/common").default;

let loaded: HLJS | null = null;
let loading: Promise<HLJS> | null = null;

function load(): Promise<HLJS> {
  loading ??= import("highlight.js/lib/common").then((m) => (loaded = m.default));
  return loading;
}

// names are files whose name, not their extension, says the language.
const names: Record<string, string> = { makefile: "makefile", gnumakefile: "makefile", "cmakelists.txt": "cmake" };

// languageOf is the highlight.js language of a path, or "" for none.
export function languageOf(hljs: HLJS, path: string): string {
  const base = path.split("/").pop()?.toLowerCase() ?? "";
  if (names[base]) return hljs.getLanguage(names[base]) ? names[base] : "";
  const dot = base.lastIndexOf(".");
  if (dot < 0) return "";
  const ext = base.slice(dot + 1);
  return hljs.getLanguage(ext) ? ext : "";
}

// Highlighter draws one line of a file as HTML, escaped, or gives null
// when the file's language is not known.
export type Highlighter = (text: string) => string | null;

// useHighlighter is the highlighter of path, once highlight.js is loaded;
// null until then, and for a file of no language it knows.
export function useHighlighter(path: string): Highlighter | null {
  const [hljs, setHljs] = useState<HLJS | null>(loaded);
  useEffect(() => {
    if (hljs) return;
    let live = true;
    load().then(
      (h) => live && setHljs(h),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [hljs]);
  if (!hljs) return null;
  const language = languageOf(hljs, path);
  if (!language) return null;
  // Each line is drawn alone: a comment or string over many lines may be
  // colored as code past its first line.
  return (text) => hljs.highlight(text, { language, ignoreIllegals: true }).value;
}
