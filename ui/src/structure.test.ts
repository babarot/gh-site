import { parseAst } from "vite";

// The pages are in pages/, and only App.tsx, which routes to them, imports
// one. A page that imported another, or a shared file that imported a page,
// would tie the page to code it does not own: what more than one file uses
// lives outside pages/. There is no list of exceptions.

// sources are the UI's own files, read as text, keyed by their path from
// here ("./pages/Home.tsx").
const sources = import.meta.glob<string>("./**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });

// resolve is the path from here that a relative specifier in file names;
// null for a package.
function resolve(file: string, spec: string): string | null {
  if (!spec.startsWith(".")) return null;
  const parts = file.split("/").slice(0, -1);
  for (const p of spec.split("/")) {
    if (p === "..") parts.pop();
    else if (p !== ".") parts.push(p);
  }
  return parts.join("/");
}

const isTest = (file: string) => /\.test\.tsx?$/.test(file) || file.startsWith("./test/");

type Node = { type: string; [key: string]: unknown };

const isNode = (v: unknown): v is Node => typeof v === "object" && v !== null && typeof (v as Node).type === "string";

// literal is a string written as it is, and null for anything else.
function literal(n: unknown): string | null {
  if (!isNode(n)) return null;
  if (n.type === "Literal" && typeof n.value === "string") return n.value;
  if (n.type === "TemplateLiteral" && (n.expressions as unknown[]).length === 0) {
    return ((n.quasis as Node[])[0].value as { cooked: string }).cooked;
  }
  return null;
}

// named are the files a file names, as the parser reads it: import and
// export with from, a bare import and import(). What cannot be checked is
// given as null: an import() of a computed name, and import.meta.glob,
// whose pattern can match a page however it starts ("./**/*.tsx"). Only
// the tests glob.
function named(file: string, text: string): (string | null)[] {
  const found: (string | null)[] = [];
  const walk = (v: unknown) => {
    if (Array.isArray(v)) return v.forEach(walk);
    if (!isNode(v)) return;
    switch (v.type) {
      case "ImportDeclaration":
      case "ExportNamedDeclaration":
      case "ExportAllDeclaration":
        if (v.source) found.push(literal(v.source));
        break;
      case "ImportExpression":
        found.push(literal(v.source));
        break;
      case "CallExpression": {
        const c = v.callee as Node;
        const meta = c.type === "MemberExpression" && (c.object as Node).type === "MetaProperty";
        if (meta && (c.property as Node).name === "glob") found.push(null);
        break;
      }
    }
    for (const [k, child] of Object.entries(v)) if (k !== "type") walk(child);
  };
  walk(parseAst(text, { lang: file.endsWith(".tsx") ? "tsx" : "ts" }));
  return found;
}

// pageImports are the ways a file other than App.tsx names a page, as
// "importer -> imported", and the imports that cannot be checked.
export function pageImports(files: Record<string, string>): string[] {
  const found: string[] = [];
  for (const [file, text] of Object.entries(files)) {
    if (file === "./App.tsx" || isTest(file)) continue;
    for (const spec of named(file, text)) {
      if (spec === null) found.push(`${file} -> an import that cannot be checked`);
      else if (resolve(file, spec)?.startsWith("./pages/")) found.push(`${file} -> ${spec}`);
    }
  }
  return [...new Set(found)].sort();
}

describe("the pages", () => {
  it("are imported by App.tsx alone", () => {
    expect(Object.keys(sources)).toContain("./pages/IssuePage.tsx");
    expect(pageImports(sources)).toEqual([]);
  });

  it("are found however a file imports one", () => {
    const files = {
      "./App.tsx": 'import { Home } from "./pages/Home";',
      "./pages/PullPage.tsx": 'import { Comment } from "../item/Comment";\nimport {\n  Title,\n} from "./IssuePage";',
      "./Sidebar.tsx": 'export { useThing } from "./pages/Proposals";\nexport * from "./pages/Inbox";',
      "./item/Comment.tsx": 'import type { X } from /* page */ "../pages/IssuePage.tsx";\nconst el = <div>{"x"}</div>;',
      "./Lazy.tsx": 'const p = import("./pages/Inbox",);\nconst q = import(/* page */ `./pages/Home`);',
      "./Side.tsx": 'import "./pages/Repos";',
      "./Glob.ts": 'const all = import.meta.glob("./**/*.tsx", { eager: true });',
      "./Computed.ts": "const m = (n: string) => import(`./x/${n}`);",
      "./Fine.ts": 'import { api } from "./api";\nimport { useQuery } from "@tanstack/react-query";\nconst h = import("highlight.js/lib/common");',
      "./App.test.tsx": 'import { Home } from "./pages/Home";',
    };
    expect(pageImports(files)).toEqual([
      "./Computed.ts -> an import that cannot be checked",
      "./Glob.ts -> an import that cannot be checked",
      "./Lazy.tsx -> ./pages/Home",
      "./Lazy.tsx -> ./pages/Inbox",
      "./Side.tsx -> ./pages/Repos",
      "./Sidebar.tsx -> ./pages/Inbox",
      "./Sidebar.tsx -> ./pages/Proposals",
      "./item/Comment.tsx -> ../pages/IssuePage.tsx",
      "./pages/PullPage.tsx -> ./IssuePage",
    ]);
  });
});
