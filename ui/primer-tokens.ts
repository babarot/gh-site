// What gh-site changes in Primer's CSS as it is loaded. Primer writes some
// sizes as they are in the rules of the parts the pages use: the corners of
// a button, the size of an input's text, the width of a label's border.
// Here each is given from a token instead, so a look made in
// src/tokens.css reaches it too. Each token has Primer's value, so nothing
// changes on screen.
//
// The rules stay where they are in Primer's files, so which rule wins is as
// Primer has it: a rule written after Primer's, with the same selector,
// would win over Primer's later rules too (.BtnGroup-item's corners over
// .btn's). Should Primer change one of these rules, the build fails here
// rather than leave it as it was.
//
// Focus rings, and sizes in em that follow the text around them, are left
// as Primer has them.

// A change to the rules with a selector, as Primer's file writes it: each
// declaration (from) is replaced (to), in every rule with that selector
// that has it. times is how many such rules there are.
type Change = { selector: string; from: string; to: string; times?: number };

const thin = "var(--borderWidth-thin)";
const thick = "var(--borderWidth-thick)";
const control = "var(--gs-radius-control)";
const button = "var(--gs-radius-button)";

const markdown: Change[] = [
  { selector: ".markdown-body", from: "font-size:16px", to: "font-size:var(--gs-text-xl)" },
  { selector: ".markdown-body h1", from: "border-bottom:1px solid", to: `border-bottom:${thin} solid` },
  { selector: ".markdown-body h2", from: "border-bottom:1px solid", to: `border-bottom:${thin} solid` },
  { selector: ".markdown-body table th,.markdown-body table td", from: "border:1px solid", to: `border:${thin} solid` },
  { selector: ".markdown-body table tr", from: "border-top:1px solid", to: `border-top:${thin} solid` },
  { selector: ".markdown-body span.frame>span", from: "border:1px solid", to: `border:${thin} solid` },
  { selector: ".markdown-body code,.markdown-body tt", from: "border-radius:6px", to: `border-radius:${control}` },
  { selector: ".markdown-body .highlight pre,.markdown-body pre", from: "border-radius:6px", to: "border-radius:var(--gs-box-radius)" },
  { selector: ".markdown-body .csv-data td,.markdown-body .csv-data th", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
  { selector: ".markdown-body .footnotes", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
  { selector: ".markdown-body .footnotes", from: "border-top:1px solid", to: `border-top:${thin} solid` },
  { selector: ".markdown-body .footnotes li:target::before", from: "border:2px solid", to: `border:${thick} solid` },
  { selector: ".markdown-body .footnotes li:target::before", from: "border-radius:6px", to: `border-radius:${control}` },
];

// changes are what each of Primer's files the pages load changes, by the
// end of the file's path.
export const changes: Record<string, Change[]> = {
  "@primer/css/dist/core.css": [
    { selector: ".btn", from: "font-size:14px", to: "font-size:var(--gs-text-md)" },
    { selector: ".btn", from: "border:1px solid", to: `border:${thin} solid` },
    { selector: ".btn", from: "border-radius:6px", to: `border-radius:${button}` },
    { selector: ".btn-sm", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
    { selector: ".BtnGroup-item:first-child", from: "border-top-left-radius:6px", to: `border-top-left-radius:${button}` },
    { selector: ".BtnGroup-item:first-child", from: "border-bottom-left-radius:6px", to: `border-bottom-left-radius:${button}` },
    { selector: ".BtnGroup-item:last-child", from: "border-right-width:1px", to: `border-right-width:${thin}` },
    { selector: ".BtnGroup-item:last-child", from: "border-top-right-radius:6px", to: `border-top-right-radius:${button}` },
    { selector: ".BtnGroup-item:last-child", from: "border-bottom-right-radius:6px", to: `border-bottom-right-radius:${button}` },
    {
      selector: ".BtnGroup-item.selected,.BtnGroup-item[aria-selected=true],.BtnGroup-item:focus,.BtnGroup-item:active,.BtnGroup-item:hover",
      from: "border-right-width:1px",
      to: `border-right-width:${thin}`,
    },
    { selector: ".BtnGroup-parent:first-child .BtnGroup-item", from: "border-top-left-radius:6px", to: `border-top-left-radius:${button}` },
    { selector: ".BtnGroup-parent:first-child .BtnGroup-item", from: "border-bottom-left-radius:6px", to: `border-bottom-left-radius:${button}` },
    { selector: ".BtnGroup-parent:last-child .BtnGroup-item", from: "border-right-width:1px", to: `border-right-width:${thin}` },
    { selector: ".BtnGroup-parent:last-child .BtnGroup-item", from: "border-top-right-radius:6px", to: `border-top-right-radius:${button}` },
    { selector: ".BtnGroup-parent:last-child .BtnGroup-item", from: "border-bottom-right-radius:6px", to: `border-bottom-right-radius:${button}` },
    {
      selector: ".btn-link:not(.dropdown-item):focus,.btn-link:not(.dropdown-item):focus-visible",
      from: "border-radius:6px",
      to: `border-radius:${button}`,
    },
    { selector: ".btn-invisible", from: "border-radius:6px", to: `border-radius:${button}` },
    { selector: ".btn-octicon:focus,.btn-octicon:focus-visible", from: "border-radius:6px", to: `border-radius:${button}` },
    { selector: ".form-control,.form-select", from: "font-size:14px", to: "font-size:var(--gs-text-md)", times: 2 },
    { selector: ".form-control,.form-select", from: "border:1px solid", to: `border:${thin} solid` },
    { selector: ".form-control,.form-select", from: "border-radius:6px", to: `border-radius:${control}` },
    // an input is 16px on a phone, so the browser does not zoom in on it
    { selector: ".form-control,.form-select", from: "font-size:16px", to: "font-size:var(--gs-text-xl)" },
    { selector: ".input-sm", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
    { selector: ".select-sm", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
  ],
  "@primer/css/dist/product.css": [
    { selector: ".IssueLabel", from: "font-size:12px", to: "font-size:var(--gs-text-xs)" },
    { selector: ".IssueLabel", from: "border:1px solid", to: `border:${thin} solid` },
    // 2em is more than half the label's height: round at both ends
    { selector: ".IssueLabel", from: "border-radius:2em", to: "border-radius:var(--gs-radius-pill)" },
    ...markdown,
  ],
  "@primer/css/dist/markdown.css": markdown,
};

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

// apply makes the changes in a file's CSS, as Primer's build writes it: each
// rule is selector{declaration;...}. It throws when a change is not found
// as many times as it says.
export function apply(css: string, list: Change[]): string {
  for (const c of list) {
    // a rule with the selector, after the end of another rule or at-rule
    const rule = new RegExp(`(^|[{}])(${escape(c.selector)})\\{([^{}]*)\\}`, "g");
    // the declaration, or the start of it when its value goes on ("border:1px solid var(...)")
    const decl = new RegExp(`(^|;)${escape(c.from)}(?=[; ]|$)`);
    let n = 0;
    css = css.replace(rule, (all, before: string, sel: string, body: string) => {
      if (!decl.test(body)) return all;
      n++;
      return `${before}${sel}{${body.replace(decl, `$1${c.to}`)}}`;
    });
    if (n !== (c.times ?? 1)) {
      throw new Error(`primer-tokens: ${c.selector} { ${c.from} } was found ${n} times, not ${c.times ?? 1}`);
    }
  }
  return css;
}
