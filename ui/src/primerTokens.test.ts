import { readFileSync } from "node:fs";
import { join } from "node:path";
import { apply, changes } from "../primer-tokens";

// read from the disk, as vitest gives a CSS file imported as text as empty;
// the tests run in ui/
const primer = (file: string) => readFileSync(join(process.cwd(), "node_modules", file), "utf8");

// Each change to Primer's CSS finds the rules it is for, in the Primer this
// UI is built with; one that did not would fail the build.
describe("the sizes Primer writes as they are", () => {
  it.each(Object.keys(changes))("are given from tokens in %s", (file) => {
    const out = apply(primer(file), changes[file]);
    for (const c of changes[file]) expect(out).toContain(c.to);
  });

  it("fails on a rule Primer no longer has", () => {
    expect(() => apply(".btn{font-size:15px}", [{ selector: ".btn", from: "font-size:14px", to: "font-size:var(--gs-text-md)" }])).toThrow(
      "was found 0 times",
    );
  });

  it("leaves a later rule with the same property as it was", () => {
    const css = ".btn{border-radius:6px}.BtnGroup-item{border-radius:0}";
    expect(apply(css, [{ selector: ".btn", from: "border-radius:6px", to: "border-radius:var(--gs-radius-control)" }])).toBe(
      ".btn{border-radius:var(--gs-radius-control)}.BtnGroup-item{border-radius:0}",
    );
  });
});
