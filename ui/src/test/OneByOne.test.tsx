import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Handler, calls, sent, serve, route, row, search, base, show, searches, media } from "./app";

describe("choosing with each one's diff", () => {
  beforeEach(() => {
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(readonly cb: (es: { isIntersecting: boolean; target: Element }[]) => void) {}
        observe(target: Element) {
          this.cb([{ isIntersecting: true, target }]);
        }
        unobserve() {}
        disconnect() {}
      },
    );
  });
  const A = "a".repeat(40);
  // pulls answers any pull request of the list, with its own description
  const pulls: Handler = (u) => {
    if (u.pathname !== "/api/pull") return undefined;
    const n = Number(u.searchParams.get("number"));
    return [
      200,
      {
        item: row(n).item,
        bodyHTML: `<p>Why change ${n}.</p>`,
        baseRef: "main",
        headRef: `change-${n}`,
        headOid: A,
        merged: false,
        mergeable: "MERGEABLE",
        mergeState: "CLEAN",
        reviewDecision: "REVIEW_REQUIRED",
        additions: 1,
        deletions: 0,
        changedFiles: 1,
        commits: 1,
        checks: { state: "FAILURE", total: 1, runs: [{ name: "test", workflow: "CI", status: "COMPLETED", conclusion: "FAILURE", url: "https://github.com/octo-org/tool/actions/runs/2", required: true }] },
        reviewers: [],
        reactions: [],
        timeline: { total: 0, events: [] },
        fetchedAt: "2030-01-05T00:00:00Z",
        refreshing: false,
        mine: false,
        mergeMethods: ["MERGE"],
        defaultMethod: "MERGE",
        autoMergeAllowed: false,
        can: { update: false, label: false, assign: false, close: false, reopen: false, react: false, merge: false, enableAutoMerge: false, disableAutoMerge: false },
      },
    ];
  };
  const diff: Handler = (u) => (u.pathname === "/api/diff" ? [200, { head: A, base: "main", files: [] }] : undefined);
  const statuses = route("/api/statuses", {
    statuses: { PR_1: { checks: "PENDING", review: "REVIEW_REQUIRED", mergeable: "MERGEABLE", headOid: A }, PR_2: { checks: "SUCCESS", review: "APPROVED", mergeable: "MERGEABLE", headOid: A } },
  });

  it("keeps the description folded when going on to the next", async () => {
    media.add("(pointer: fine) and (min-width: 1012px)");
    serve(...base, search, statuses, pulls, diff);
    show("/views/review-requested");
    const first = await screen.findByLabelText("Preview of octo-org/tool#1");
    await within(first).findByText("Why change 1.");
    const fold = (p: HTMLElement) => p.querySelector<HTMLDetailsElement>("details.preview-sec")!;
    expect(fold(first).open).toBe(true);
    fold(first).open = false;
    fireEvent(fold(first), new Event("toggle"));
    fireEvent.keyDown(document.body, { key: "j" });
    const second = await screen.findByLabelText("Preview of octo-org/tool#2");
    await within(second).findByText("Why change 2.");
    expect(fold(second).open).toBe(false);
  });

  it("shows the focused pull request beside the list, moved and chosen with the keys", async () => {
    media.add("(pointer: fine) and (min-width: 1012px)");
    serve(...base, search, statuses, pulls, diff);
    show("/views/review-requested");
    const preview = await screen.findByLabelText("Preview of octo-org/tool#1");
    expect(await within(preview).findByText("Why change 1.")).toBeTruthy();
    // the failing check, with its log
    expect(within(preview).getByText("1 failing check")).toBeTruthy();
    expect(within(preview).getByText("Log").closest("a")?.getAttribute("href")).toBe("https://github.com/octo-org/tool/actions/runs/2");
    // j goes to the next, and Space chooses it
    fireEvent.keyDown(document.body, { key: "j" });
    expect(await screen.findByLabelText("Preview of octo-org/tool#2")).toBeTruthy();
    fireEvent.keyDown(document.body, { key: " " });
    expect((screen.getByLabelText("Select octo-org/tool#2") as HTMLInputElement).checked).toBe(true);
    expect((screen.getByLabelText("Select octo-org/tool#1") as HTMLInputElement).checked).toBe(false);
    // a click on a title shows it there, instead of opening it
    fireEvent.click(screen.getAllByText("Change 1")[0]);
    expect(await screen.findByLabelText("Preview of octo-org/tool#1")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "PRs · Review requests" })).toBeTruthy();
    // what is chosen can be shown alone
    fireEvent.click(screen.getByRole("button", { name: "1 selected" }));
    expect(screen.queryByLabelText("Select octo-org/tool#1")).toBeNull();
  });

  it("chooses from the preview's buttons, says whether it merges, and switches to the closed ones", async () => {
    media.add("(pointer: fine) and (min-width: 1012px)");
    const counts: Handler = (u) =>
      u.pathname === "/api/counts" && u.searchParams.getAll("q").length
        ? [200, { counts: {}, queries: { "review-requested:@me is:pr is:open": 2, "review-requested:@me is:pr is:closed": 40 } }]
        : undefined;
    serve(...base, search, statuses, pulls, diff, counts);
    show("/views/review-requested?q=is:open+review-requested:@me+is:pr");
    const preview = await screen.findByLabelText("Preview of octo-org/tool#1");
    expect(await within(preview).findByText("Ready to merge")).toBeTruthy();
    expect(within(preview).getByRole("link", { name: "Files" }).getAttribute("href")).toBe("/github.com/octo-org/tool/pull/1/files");
    fireEvent.click(within(preview).getByRole("button", { name: "Select and next" }));
    expect((screen.getByLabelText("Select octo-org/tool#1") as HTMLInputElement).checked).toBe(true);
    expect(await screen.findByLabelText("Preview of octo-org/tool#2")).toBeTruthy();
    // with nothing chosen, Closed asks for the closed ones
    fireEvent.click(screen.getByLabelText("Select octo-org/tool#1"));
    const closed = await screen.findByRole("button", { name: /40 Closed/ });
    expect(screen.getByRole("button", { name: /2 Open/ }).getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(closed);
    await vi.waitFor(() => expect(searches().at(-1)?.searchParams.get("q")).toBe("review-requested:@me is:pr is:closed"));
  });

  it("goes one by one with a finger, then shows what was chosen", async () => {
    media.add("(pointer: coarse)");
    serve(...base, search, statuses, pulls, diff);
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("button", { name: /One by one/ }));
    expect(await screen.findByText("Why change 1.")).toBeTruthy();
    expect(document.querySelector(".step-count")?.textContent).toBe("1 / 2");
    fireEvent.click(screen.getByRole("button", { name: /Select/ }));
    expect(await screen.findByText("Why change 2.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Skip/ }));
    expect(await screen.findByText("1 of 2 selected")).toBeTruthy();
    expect(screen.getByText("Change 1")).toBeTruthy();
    expect(screen.queryByText("Change 2")).toBeNull();
    expect(screen.getByRole("button", { name: "Approve and merge" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Drop octo-org/tool#1" }));
    expect(await screen.findByText("Nothing selected")).toBeTruthy();
  });

  it("reads the next item ahead, so going on to it does not read it again", async () => {
    media.add("(pointer: coarse)");
    serve(...base, search, statuses, pulls, diff);
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("button", { name: /One by one/ }));
    expect(await screen.findByText("Why change 1.")).toBeTruthy();
    const of = (path: string, n: number) => calls.filter((u) => u.pathname === path && u.searchParams.get("number") === String(n));
    await waitFor(() => expect(of("/api/diff", 2).length).toBe(1));
    expect(of("/api/pull", 2).map((u) => u.searchParams.get("ahead"))).toEqual(["1"]);
    expect(of("/api/diff", 2)[0].searchParams.get("ahead")).toBe("1");
    // what is shown is read as shown, not ahead
    expect(of("/api/pull", 1).every((u) => !u.searchParams.has("ahead"))).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: /Skip/ }));
    expect(await screen.findByText("Why change 2.")).toBeTruthy();
    expect(of("/api/pull", 2)).toHaveLength(1);
    expect(of("/api/diff", 2)).toHaveLength(1);
  });

  it("pins what is chosen to the commit whose diff was shown, not a newer one in the list", async () => {
    media.add("(pointer: coarse)");
    const B = "b".repeat(40);
    const newer = route("/api/statuses", { statuses: { PR_1: { checks: "SUCCESS", review: "REVIEW_REQUIRED", mergeable: "MERGEABLE", headOid: B } } });
    const plan: Handler = (u, init) =>
      u.pathname === "/api/bulk/plan" ? [200, { items: JSON.parse(String(init?.body)).items.map((it: object) => ({ ...it, steps: [], state: "skipped", result: "-" })) }] : undefined;
    serve(...base, search, newer, pulls, diff, plan);
    show("/views/review-requested");
    // the list reads the statuses of its rows: the head is B there
    await waitFor(() => expect(calls.some((u) => u.pathname === "/api/statuses")).toBe(true));
    fireEvent.click(await screen.findByRole("button", { name: /One by one/ }));
    expect(await screen.findByText("Why change 1.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Select/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Done · 1" }));
    fireEvent.click(await screen.findByRole("button", { name: "Approve and merge" }));
    await waitFor(() => expect(sent.some((r) => r.path === "/api/bulk/plan")).toBe(true));
    const body = sent.find((r) => r.path === "/api/bulk/plan")!.body as { items: { number: number; head: string }[] };
    expect(body.items).toEqual([expect.objectContaining({ number: 1, head: A })]);
  });

  it("chooses the mergeable ones of the rest, from their checks", async () => {
    media.add("(pointer: coarse)");
    serve(...base, search, statuses, pulls, diff);
    show("/views/review-requested?step=1");
    expect(await screen.findByText("Why change 1.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "The rest" }));
    fireEvent.click(screen.getByRole("menuitem", { name: /^Select the mergeable ones/ }));
    // the first is pending, the second passes
    expect(await screen.findByText("1 of 2 selected")).toBeTruthy();
    expect(screen.getByText("Change 2")).toBeTruthy();
    expect(screen.queryByText("Change 1")).toBeNull();
    // the second was never shown
    expect(screen.getByText(/1 not seen, 1 chosen without looking/)).toBeTruthy();
  });
});
