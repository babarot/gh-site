import { readFileSync } from "node:fs";
import { join } from "node:path";

// What the pages look like is given by tokens: tokens.css says each value,
// and styles.css uses them. This checks that styles.css writes no value of
// how a page looks as it is, so that a look made in tokens.css reaches all
// of it. A value that has to be written as it is says why on its line, or
// the line before, in a comment that starts with "raw:".

// read from the disk, as vitest gives a CSS file imported as text as empty;
// the tests run in ui/
const css = readFileSync(join(process.cwd(), "src/styles.css"), "utf8");

type Decl = { selectors: string[]; media: string; prop: string; value: string; line: number; raw: boolean };

// decls reads each declaration of the CSS with the rule it is in. It knows
// what styles.css has: rules, in @media at most, with no nesting.
function decls(text: string): Decl[] {
  const out: Decl[] = [];
  // the lines that say why a value is raw, and the lines after them
  const rawLines = new Set<number>();
  text.split("\n").forEach((l, i) => {
    if (/\/\*\s*raw:/.test(l)) rawLines.add(i + 1).add(i + 2);
  });
  const blank = text.replace(/\/\*[\s\S]*?\*\//g, (c) => c.replace(/[^\n]/g, " "));
  const lineAt = (i: number) => blank.slice(0, i).split("\n").length;
  const stack: { head: string }[] = [];
  let start = 0;
  for (let i = 0; i < blank.length; i++) {
    const ch = blank[i];
    if (ch === "{") {
      stack.push({ head: blank.slice(start, i).trim() });
      start = i + 1;
    } else if (ch === "}" || ch === ";") {
      const body = blank.slice(start, i);
      const rule = stack.at(-1);
      const colon = body.indexOf(":");
      if (rule && !rule.head.startsWith("@") && colon > 0) {
        const at = start + body.search(/\S/);
        const line = lineAt(at);
        out.push({
          selectors: rule.head.split(",").map((s) => s.trim().replace(/\s+/g, " ")),
          media: stack.find((r) => r.head.startsWith("@"))?.head ?? "",
          prop: body.slice(0, colon).trim(),
          value: body.slice(colon + 1).trim(),
          line,
          raw: rawLines.has(line),
        });
      }
      if (ch === "}") stack.pop();
      start = i + 1;
    }
  }
  return out;
}

// The surfaces, by role: what each is drawn as is its tokens' to say. A new
// surface goes into its role here.
const surfaces = {
  box: [".Box", ".tl-comment", ".diff-file", ".thread", ".inbox-box", ".split-list", ".detail-bar", ".diff-bar", ".sub-bar", ".step-bar"],
  bar: [".hdr", ".bulk-bar", ".step-top", ".step-foot"],
  floating: [".popover-box", ".dialog", ".ai"],
};
const surface = new Set(Object.values(surfaces).flat());

// The surfaces with a layer to blur under their content. Each makes a
// stacking context of its own, by a z-index from a token, so the layer is
// drawn over the page and under the content; one made for the layer would
// shut in the sheets of what is inside.
const blurred = [".hdr", ".bulk-bar", ".step-top", ".step-foot", ".popover-box", ".dialog", ".ai"];

// the class a selector is drawn on: the first class of its last compound,
// what is in parentheses (:has(), :not()) left out
const subject = (sel: string) => {
  let bare = sel;
  while (/\([^()]*\)/.test(bare)) bare = bare.replace(/\([^()]*\)/g, "");
  const last = bare.split(/[\s>+~]+/).at(-1) ?? "";
  return last.match(/^\.[\w-]+/)?.[0] ?? "";
};

const color = /#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/;
// CSS's named colors; transparent and currentColor are not a color of their own
const named = new Set(
  (
    "aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown burlywood cadetblue " +
    "chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan darkgoldenrod darkgray darkgreen darkgrey " +
    "darkkhaki darkmagenta darkolivegreen darkorange darkorchid darkred darksalmon darkseagreen darkslateblue darkslategray " +
    "darkslategrey darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen " +
    "fuchsia gainsboro ghostwhite gold goldenrod gray green greenyellow grey honeydew hotpink indianred indigo ivory khaki " +
    "lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen " +
    "lightgrey lightpink lightsalmon lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow lime " +
    "limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid mediumpurple mediumseagreen mediumslateblue " +
    "mediumspringgreen mediumturquoise mediumvioletred midnightblue mintcream mistyrose moccasin navajowhite navy oldlace olive " +
    "olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum " +
    "powderblue purple rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna silver " +
    "skyblue slateblue slategray slategrey snow springgreen steelblue tan teal thistle tomato turquoise violet wheat white " +
    "whitesmoke yellow yellowgreen canvas canvastext linktext visitedtext activetext buttonface buttontext field fieldtext " +
    "highlight highlighttext graytext mark marktext accentcolor accentcolortext"
  ).split(" "),
);
// a named color written as a word of the value, not inside a var() or a name
const hasNamed = (value: string) =>
  value
    .replace(/var\([^()]*(\([^()]*\))*[^()]*\)/g, " ")
    .split(/[\s,()/]+/)
    .some((w) => named.has(w.toLowerCase()));
const px = /(?<![\w-])\d*\.?\d+px\b/;
const fromToken = /^var\(--[\w-]+\)$/;

const all = decls(css);

// what is wrong with each declaration, as "line: what"
function faults(d: Decl): string[] {
  const f: string[] = [];
  const { prop, value } = d;
  const say = (what: string) => f.push(`${d.line}: ${d.selectors.join(", ")} { ${prop}: ${value} } ${what}`);
  if (d.raw) return f;
  if (prop.startsWith("--")) say("defines a variable outside tokens.css");
  if (/var\(--base-(?!text-weight-)/.test(value)) say("uses a base variable of Primer's, not a functional one");
  if (color.test(value) || (!prop.startsWith("--") && hasNamed(value))) say("has a color as it is");
  if (/^border(-(top|right|bottom|left))?(-(left|right))?-radius$/.test(prop) && px.test(value)) say("has a corner in px");
  if (/^border(-(top|right|bottom|left))?(-width)?$/.test(prop) && px.test(value)) say("has a border width in px");
  if (prop === "outline" || prop === "outline-width") if (px.test(value)) say("has an outline width in px");
  if ((prop === "font-size" || prop === "font-weight" || prop === "font-family") && !value.startsWith("var(") && value !== "inherit") say("is not a token");
  if (prop === "font" && value !== "inherit") say("is not inherit");
  if ((prop === "box-shadow" || prop === "backdrop-filter" || prop === "filter") && value !== "none" && !fromToken.test(value)) say("is not none or a token");
  if (prop === "z-index" && !/^var\(--gs-z-[\w-]+\)$/.test(value)) say("is not a --gs-z- token");
  if (prop === "backdrop-filter" || prop === "filter") {
    for (const s of d.selectors) {
      if (!s.endsWith("::before")) say(`is on ${s}, not on a surface's layer`);
      else if (!blurred.includes(subject(s.slice(0, -"::before".length)))) say(`is on ${s}, which is not a surface that may be blurred`);
    }
  }
  if (prop === "transform" || prop === "isolation") {
    for (const s of d.selectors) if (!s.includes("::") && surface.has(subject(s))) say(`is on ${s}, a surface: what is fixed in it would be placed in it`);
  }
  return f;
}

describe("styles.css", () => {
  it("is read whole", () => {
    // a parse that lost its way would find nothing wrong
    expect(all.length).toBeGreaterThan(1500);
    expect(all.some((d) => d.selectors.includes(".hdr") && d.prop === "z-index")).toBe(true);
  });

  it("writes no value of how a page looks as it is", () => {
    expect(all.flatMap(faults)).toEqual([]);
  });

  it("gives each blurred surface a stacking context from a token", () => {
    const missing = blurred.filter(
      (s) => !all.some((d) => d.selectors.includes(s) && d.prop === "z-index" && d.value.startsWith("var(--gs-z-")),
    );
    expect(missing).toEqual([]);
  });

  it("finds what it is for", () => {
    const one = (text: string) => decls(text).flatMap(faults);
    expect(one(".x { color: #fff; }")).toHaveLength(1);
    expect(one(".x { color: #fff; /* raw: a mask's color */ }")).toHaveLength(0);
    expect(one(".x { border: 1px solid var(--borderColor-default); }")).toHaveLength(1);
    expect(one(".x { border-radius: 0 0 6px 6px; }")).toHaveLength(1);
    expect(one(".x { border-radius: 50%; }")).toHaveLength(0);
    expect(one(".x { font-weight: 600; }")).toHaveLength(1);
    expect(one(".x { z-index: 3; }")).toHaveLength(1);
    expect(one(".x { --y: 1px; }")).toHaveLength(1);
    expect(one(".x { padding: var(--base-size-8); }")).toHaveLength(1);
    expect(one(".hdr { backdrop-filter: var(--gs-header-filter); }")).toHaveLength(1);
    expect(one(".card::before { backdrop-filter: var(--gs-box-filter); }")).toHaveLength(1);
    expect(one(".hdr::before { backdrop-filter: var(--gs-header-filter); }")).toHaveLength(0);
    expect(one(".list > .Box { transform: none; }")).toHaveLength(1);
    expect(one('.hdr:has(.menu > [aria-expanded="true"]) { transform: none; }')).toHaveLength(1);
    expect(one(".x { color: red; }")).toHaveLength(1);
    expect(one(".x { background: White; }")).toHaveLength(1);
    expect(one(".x { border: var(--borderWidth-thin) solid black; }")).toHaveLength(1);
    expect(one(".x { color: var(--fgColor-default, black); }")).toHaveLength(0);
    expect(one(".x { color: transparent; background: currentColor; }")).toHaveLength(0);
    expect(one("@media (x) { .a, .b { box-shadow: 0 1px red; } }")).toHaveLength(2);
  });
});
