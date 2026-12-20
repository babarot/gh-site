import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, calls, sent, serve, route, FakeEventSource, row, search, base, show, media } from "./app";

describe("a pull request", () => {
  // every file is on screen: happy-dom's IntersectionObserver never says so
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
  const A = "a".repeat(40),
    B = "b".repeat(40);
  const ev = (id: string, kind: string, extra: object = {}) => ({ id, kind, actor: "hubot", at: "2030-01-02T00:00:00Z", ...extra });
  const pull = (head = A) => ({
    item: { ...row(7).item, id: "PR_7", title: "Add a timeout", author: "octocat" },
    bodyHTML: "<p>Waits no more.</p>",
    baseRef: "main",
    headRef: "timeout",
    headRepo: "octo-org/tool",
    headOid: head,
    merged: false,
    mergeable: "MERGEABLE",
    mergeState: "BLOCKED",
    reviewDecision: "CHANGES_REQUESTED",
    additions: 12,
    deletions: 3,
    changedFiles: 3,
    commits: 2,
    checks: {
      state: "FAILURE",
      total: 2,
      runs: [
        { name: "lint", workflow: "CI", status: "COMPLETED", conclusion: "SUCCESS", url: "https://github.com/octo-org/tool/actions/runs/1", required: false },
        { name: "test", workflow: "CI", status: "COMPLETED", conclusion: "FAILURE", url: "https://github.com/octo-org/tool/actions/runs/2", required: true },
      ],
    },
    reviewers: [
      { login: "hubot", state: "CHANGES_REQUESTED" },
      { login: "core", team: true, state: "REQUESTED" },
    ],
    reactions: [],
    timeline: {
      total: 3,
      events: [
        ev("PRC_1", "PullRequestCommit", { actor: "octocat", commit: "abc1234", commitTitle: "Wait less" }),
        ev("R_1", "PullRequestReview", { state: "CHANGES_REQUESTED", bodyHTML: "<p>Almost.</p>", threads: 1 }),
        ev("F_1", "HeadRefForcePushedEvent", { actor: "octocat", from: "1111111", to: "2222222" }),
      ],
    },
    fetchedAt: "2030-01-05T00:00:00Z",
    refreshing: false,
    mine: false,
    mergeMethods: ["MERGE", "SQUASH"],
    defaultMethod: "SQUASH",
    autoMergeAllowed: true,
    can: { update: true, label: true, assign: true, close: true, reopen: false, react: true, merge: true, enableAutoMerge: true, disableAutoMerge: false },
  });
  const thread = {
    id: "T_1",
    path: "main.go",
    side: "RIGHT",
    line: 2,
    outdated: false,
    resolved: false,
    diffHunk: "@@ -1 +1,2 @@\n package main\n+// waits",
    review: "R_1",
    total: 1,
    comments: [ev("C_1", "PullRequestReviewComment", { bodyHTML: "<p>Why wait?</p>" })],
  };
  const threads = route("/api/threads", { threads: [thread], total: 1, fetchedAt: "2030-01-05T00:00:00Z", refreshing: false });
  const files = (head: string) => ({
    head,
    base: "main",
    files: [
      { path: "main.go", status: "modified", additions: 1, deletions: 1, lines: 4 },
      { path: "logo.png", status: "added", binary: true, additions: 0, deletions: 0, lines: 0 },
      { path: "big.txt", status: "added", additions: 900, deletions: 0, lines: 901 },
    ],
  });
  const diff: Handler = (u) => (u.pathname === "/api/diff" ? [200, files(u.searchParams.get("head")!)] : undefined);
  const file: Handler = (u) => {
    if (u.pathname !== "/api/diff/file") return undefined;
    const head = u.searchParams.get("head")!;
    return [
      200,
      {
        ...files(head).files[Number(u.searchParams.get("index"))],
        hunks: [
          {
            oldStart: 1,
            oldLines: 2,
            newStart: 1,
            newLines: 2,
            section: "",
            lines: [
              { k: " ", o: 1, n: 1, t: "package main" },
              { k: "-", o: 2, t: "// old" },
              { k: "+", n: 2, t: `// at ${head.slice(0, 7)}` },
            ],
          },
        ],
      },
    ];
  };
  const asked = (path: string) => calls.filter((u) => u.pathname === path);

  it("opens from a list, and from an issue's address, in gh-site", async () => {
    serve(...base, search, route("/api/issue", { item: { ...row(7).item }, timeline: { events: [], total: 0 } }), route("/api/pull", pull()), threads);
    show();
    expect((await screen.findByText("Change 1")).closest("a")?.getAttribute("href")).toBe("/github.com/octo-org/tool/pull/1");
    show("/github.com/octo-org/tool/issues/7");
    expect((await screen.findAllByRole("heading", { name: /Add a timeout/ })).length).toBeGreaterThan(0);
  });

  it("shows what the list knew of it at once, and bars where the rest will be, while it is read", async () => {
    serve(...base, search);
    // the pull request does not come
    const served = vi.mocked(globalThis.fetch).getMockImplementation()!;
    vi.mocked(globalThis.fetch).mockImplementation((input, init) =>
      String(input).startsWith("/api/pull?") || String(input).startsWith("/api/threads?") ? new Promise<Response>(() => {}) : served(input, init),
    );
    const { container } = show("/views/review-requested");
    fireEvent.click(await screen.findByText("Change 1"));
    expect(await screen.findByRole("heading", { name: /Change 1/ })).toBeTruthy();
    expect(screen.getByText("Open", { selector: ".state" })).toBeTruthy();
    expect(screen.getByText("hubot", { selector: "b" })).toBeTruthy();
    const pending = screen.getByRole("status", { name: "Reading octo-org/tool#1" });
    expect(pending.getAttribute("aria-busy")).toBe("true");
    // the bars wait a moment, so what comes at once shows none
    expect(container.querySelector(".skel")).toBeNull();
    await vi.waitFor(() => expect(pending.querySelector(".skel-box")).toBeTruthy());
  });

  it("links its branches and people to GitHub", async () => {
    serve(...base, route("/api/pull", pull()), threads);
    show("/github.com/octo-org/tool/pull/7");
    await screen.findByText("Waits no more.");
    const href = (name: string) => screen.getAllByRole("link", { name }).map((a) => a.getAttribute("href"));
    expect(href("main")).toContain("https://github.com/octo-org/tool/tree/main");
    expect(href("timeout")).toContain("https://github.com/octo-org/tool/tree/timeout");
    // a team's page is its organization's
    expect(href("@octo-org/core")).toEqual(["https://github.com/orgs/octo-org/teams/core"]);
    expect(href("octocat")).toContain("https://github.com/octocat");
  });

  it("shows the conversation: reviews with their comments on lines, and whether it can be merged", async () => {
    serve(...base, route("/api/pull", pull()), threads);
    show("/github.com/octo-org/tool/pull/7");
    expect(await screen.findByRole("heading", { name: /Add a timeout/ })).toBeTruthy();
    expect(screen.getByText("Waits no more.")).toBeTruthy();
    expect(screen.getByText("Wait less")).toBeTruthy();
    expect(screen.getByText("requested changes", { exact: false })).toBeTruthy();
    expect(screen.getByText("Almost.")).toBeTruthy();
    expect(await screen.findByText("Why wait?")).toBeTruthy();
    expect(screen.getByText("force-pushed the branch from", { exact: false })).toBeTruthy();
    const merge = screen.getByLabelText("Merge status");
    expect(merge.textContent).toContain("Changes requested");
    expect(merge.textContent).toContain("1 failing");
    expect(merge.textContent).toContain("No conflicts");
    expect(screen.getByText("@octo-org/core")).toBeTruthy();
  });

  it("lists the checks, failing first", async () => {
    serve(...base, route("/api/pull", pull()), threads);
    show("/github.com/octo-org/tool/pull/7/checks");
    const rows = await screen.findAllByRole("listitem");
    expect(rows[0].textContent).toContain("test");
    expect(rows[0].textContent).toContain("Required");
    expect(rows[1].textContent).toContain("lint");
  });

  it("lists the commits by day, with their checks", async () => {
    const commit = (oid: string, at: string, checks?: string) => ({ oid, headline: `Commit ${oid.slice(0, 1)}`, author: "octocat", at, url: "", checks });
    serve(
      ...base,
      route("/api/pull", pull()),
      threads,
      route("/api/commits", { commits: [commit("1".repeat(40), "2030-01-01T10:00:00Z", "FAILURE"), commit(A, "2030-01-03T10:00:00Z", "SUCCESS")], total: 2 }),
    );
    show("/github.com/octo-org/tool/pull/7/commits");
    expect(await screen.findByText("Commit 1")).toBeTruthy();
    expect(screen.getAllByRole("heading", { name: /^Commits on / })).toHaveLength(2);
    expect(screen.getByLabelText("Checks failed")).toBeTruthy();
    expect(screen.getByRole("button", { name: `Copy ${A.slice(0, 7)}` })).toBeTruthy();
    expect(sent).toEqual([]);
  });

  it("shows the diff file by file, unified or split, with comments on their lines", async () => {
    serve(...base, route("/api/pull", pull()), threads, diff, file);
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    expect(asked("/api/diff")[0].searchParams.get("head")).toBe(A);
    expect(screen.getByText("Binary file not shown.")).toBeTruthy();
    // a large file is read only when asked for
    expect(asked("/api/diff/file").map((u) => u.searchParams.get("index"))).toEqual(["0"]);
    expect(await screen.findByText("Why wait?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Load diff" }));
    await vi.waitFor(() => expect(asked("/api/diff/file").map((u) => u.searchParams.get("index"))).toEqual(["0", "2"]));
    fireEvent.click(screen.getByRole("button", { name: "Split" }));
    // the deleted line and the added one are side by side
    const added = screen.getAllByText(`// at ${A.slice(0, 7)}`)[0].closest("tr")!;
    expect(added.textContent).toContain("// old");
    expect(localStorage.getItem("gh-site:diff-view")).toBe("split");
  });

  it("names the page in a phone's header, and keeps the scope and the search in its menu", async () => {
    media.add("(max-width: 767.98px)");
    serve(...base, route("/api/pull", pull()), threads, search);
    show("/github.com/octo-org/tool/pull/7");
    expect(await screen.findByText("octo-org/tool #7")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Back" })).toBeTruthy();
    expect(screen.queryByRole("combobox", { name: "Scope" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Menu" }));
    expect(screen.getByRole("combobox", { name: "Scope" })).toBeTruthy();
    const field = screen.getByRole("searchbox", { name: "Search issues and pull requests" });
    fireEvent.change(field, { target: { value: "is:open label:bug" } });
    fireEvent.submit(field.closest("form")!);
    expect(await screen.findByText("is:open label:bug", { selector: ".hdr-title" })).toBeTruthy();
  });

  it("folds the side and keeps Comment, Review and Merge at the bottom of a phone", async () => {
    media.add("(max-width: 767.98px)");
    serve(...base, route("/api/pull", pull()), threads);
    show("/github.com/octo-org/tool/pull/7");
    const fold = (await screen.findByText("Reviewers", { selector: "h3 span" })).closest("details")!;
    expect(fold.open).toBe(false);
    // a team reviewer is named in full, with no avatar: its slug alone
    // would fetch the avatar of the user of that name
    const people = fold.querySelector('summary [aria-label^="Reviewers"]')!;
    expect(people.getAttribute("aria-label")).toBe("Reviewers hubot, @octo-org/core");
    expect([...people.querySelectorAll("img")].map((i) => decodeURIComponent(i.getAttribute("src")!))).not.toContainEqual(expect.stringContaining("/core"));
    expect(people.querySelector('[title="@octo-org/core"]')).toBeTruthy();
    // the side is only in the fold
    expect(screen.getAllByRole("heading", { name: /Reviewers/ })).toHaveLength(1);
    const bar = document.querySelector(".detail-bar") as HTMLElement;
    expect(within(bar).getAllByRole("button").map((b) => b.textContent?.trim())).toEqual(["Comment", "Review changes", "Merge"]);
  });

  it("shows a team reviewer by the picture GitHub gives for it", async () => {
    media.add("(max-width: 767.98px)");
    const url = "https://avatars.githubusercontent.com/t/1?s=80&v=4";
    const p = pull();
    serve(...base, route("/api/pull", { ...p, reviewers: [{ login: "core", team: true, state: "REQUESTED", avatarUrl: url }] }), threads);
    show("/github.com/octo-org/tool/pull/7");
    const fold = (await screen.findByText("Reviewers", { selector: "h3 span" })).closest("details")!;
    const team = fold.querySelector('summary [title="@octo-org/core"] img')!;
    expect(new URLSearchParams(team.getAttribute("src")!.split("?")[1]).get("u")).toBe(url);
  });

  it("marks files viewed on GitHub, folds them and counts them", async () => {
    serve(
      ...base,
      route("/api/pull", pull()),
      threads,
      diff,
      file,
      route("/api/viewed", { paths: ["logo.png"] }),
      (u, init) => (u.pathname === "/api/viewed" && init?.method === "POST" ? [204, undefined] : undefined),
    );
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText("1 / 3 viewed")).toBeTruthy();
    // viewed: folded
    expect(screen.queryByText("Binary file not shown.")).toBeNull();
    expect(screen.getByRole("navigation", { name: "Files" }).textContent).toContain("main.go");
    expect(screen.getByRole("button", { name: /Review changes/ })).toBeTruthy();
    const main = screen.getAllByRole("checkbox", { name: "Viewed" })[0];
    fireEvent.click(main);
    expect(await screen.findByText("2 / 3 viewed")).toBeTruthy();
    await vi.waitFor(() => expect(sent.at(-1)).toMatchObject({ path: "/api/viewed", body: { path: "main.go", viewed: true, id: "PR_7" } }));
  });

  it("keeps the diff of the head it was read at when a push comes in", async () => {
    let head = A;
    serve(...base, (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined), threads, diff, file, route("/api/viewed", { paths: [] }));
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    expect((await screen.findAllByRole("checkbox", { name: "Viewed" })).length).toBe(3);
    head = B;
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#7" }));
    expect(await screen.findByText("New commits were pushed", { exact: false })).toBeTruthy();
    expect(screen.getByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    expect(asked("/api/diff").every((u) => u.searchParams.get("head") === A)).toBe(true);
    // what is viewed is of the new head: not offered on the old diff
    expect(screen.queryByRole("checkbox", { name: "Viewed" })).toBeNull();
    // the comments are on the new head's lines: not on the old diff
    expect(screen.queryByText("Why wait?")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Show the new diff/ }));
    expect(await screen.findByText(`// at ${B.slice(0, 7)}`)).toBeTruthy();
    expect(asked("/api/diff").at(-1)?.searchParams.get("head")).toBe(B);
  });

  // writes is the server's /api/pull/write: a review or merge of a head
  // the pull request is no longer at is refused, as the server does
  const writes = (now: () => string): Handler => (u, init) => {
    if (u.pathname !== "/api/pull/write") return undefined;
    const w = JSON.parse(String(init?.body));
    if (w.head && w.head !== now()) return [409, { error: "new commits were pushed after you looked: nothing was sent", headMoved: true }];
    return [200, { ...pull(now()), viewerReview: w.op === "review" ? "APPROVED" : undefined }];
  };
  const pullWrites = () => sent.filter((x) => x.path === "/api/pull/write").map((x) => x.body as Record<string, unknown>);

  it("approves and merges as of the head it shows, and asks to look again after a push", async () => {
    let head = A;
    serve(...base, (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined), threads, writes(() => head));
    show("/github.com/octo-org/tool/pull/7");
    expect(await screen.findByRole("heading", { name: /Add a timeout/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Review changes/ }));
    fireEvent.click(screen.getByRole("radio", { name: /Approve/ }));
    fireEvent.click(screen.getByRole("button", { name: "Submit review" }));
    await vi.waitFor(() => expect(pullWrites()).toEqual([{ repo: "octo-org/tool", number: 7, id: "PR_7", op: "review", event: "APPROVE", head: A }]));
    expect(screen.queryByRole("alert")).toBeNull();
    // pushed to, and the page does not know yet: the merge is not made
    head = B;
    fireEvent.click(screen.getByRole("button", { name: /Squash and merge/ }));
    expect(screen.getByText(/as of/).textContent).toContain(A.slice(0, 7));
    fireEvent.click(screen.getByRole("button", { name: "Confirm merge" }));
    expect((await screen.findByRole("alert")).textContent).toContain("New commits were pushed after this page read the pull request, so nothing was sent");
    expect(pullWrites()[1]).toMatchObject({ op: "merge", method: "SQUASH", head: A });
    // the page reads it again, and a merge asked now is of the new head
    await vi.waitFor(() => expect(screen.getByText(/wants to merge/)).toBeTruthy());
    await vi.waitFor(() => {
      fireEvent.click(screen.getByRole("button", { name: /Squash and merge/ }));
      expect(screen.getByText(/as of/).textContent).toContain(B.slice(0, 7));
    });
    fireEvent.click(screen.getByRole("button", { name: "Confirm merge" }));
    await vi.waitFor(() => expect(pullWrites()[2]).toMatchObject({ op: "merge", head: B }));
  });

  it("keeps a merge or review to the head shown when it was chosen, when a push comes in", async () => {
    let head = A;
    serve(...base, (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined), threads, writes(() => head));
    show("/github.com/octo-org/tool/pull/7");
    fireEvent.click(await screen.findByRole("button", { name: /Squash and merge/ }));
    fireEvent.click(screen.getByRole("button", { name: /Review changes/ }));
    fireEvent.click(screen.getByRole("radio", { name: /Approve/ }));
    head = B;
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#7" }));
    // the merge is not to be confirmed for the new head unseen
    expect(await screen.findByText(/is no longer the head/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull();
    // the review stays of the head the form was opened at, and is refused
    expect(screen.getByText(/New commits were pushed since this form was opened/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Submit review" }));
    expect((await screen.findByRole("alert")).textContent).toContain("nothing was sent");
    expect(pullWrites()).toEqual([expect.objectContaining({ op: "review", event: "APPROVE", head: A })]);
  });

  it("comments on a range of lines with a suggestion, beginning a review", async () => {
    let pending: { id: string; commit: string; comments: number } | undefined;
    const live: Handler = (u) =>
      u.pathname === "/api/threads" ? [200, { threads: [thread], total: 1, fetchedAt: "2030-01-05T00:00:00Z", refreshing: false, pending }] : undefined;
    const write: Handler = (u, init) => {
      if (u.pathname !== "/api/pull/write") return undefined;
      if (JSON.parse(String(init?.body)).op === "thread") pending = { id: "PRR_1", commit: A, comments: 1 };
      return [200, pull(A)];
    };
    serve(...base, route("/api/pull", pull()), live, diff, file, write);
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Comment on new line 1" }));
    fireEvent.click(screen.getByRole("button", { name: "Comment on new line 2" }));
    expect(screen.getByText(/Comment on new lines 1–2/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Suggest a change" }));
    const box = screen.getByRole("textbox", { name: "Comment on lines" }) as HTMLTextAreaElement;
    expect(box.value).toBe("```suggestion\npackage main\n// at " + A.slice(0, 7) + "\n```\n");
    fireEvent.click(screen.getByRole("button", { name: "Start a review" }));
    await vi.waitFor(() =>
      expect(pullWrites()).toEqual([
        { repo: "octo-org/tool", number: 7, id: "PR_7", op: "thread", head: A, path: "main.go", line: 2, side: "RIGHT", startLine: 1, startSide: "RIGHT", body: box.value },
      ]),
    );
    // the threads are read again: the review is pending, and goes with the
    // review sent
    expect(await screen.findByText(/You have a pending review: 1 comment/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Review changes \(1\)/ }));
    fireEvent.click(screen.getByRole("radio", { name: /Request changes/ }));
    fireEvent.click(screen.getByRole("button", { name: "Submit review" }));
    await vi.waitFor(() => expect(pullWrites()[1]).toEqual({ repo: "octo-org/tool", number: 7, id: "PR_7", op: "review", review: "PRR_1", event: "REQUEST_CHANGES", head: A }));
  });

  it("comments on the lines of the head only, and discards a pending review", async () => {
    let head = A;
    const draft = { ...thread, id: "T_2", review: "PRR_1", canReply: true, comments: [ev("C_2", "PullRequestReviewComment", { bodyHTML: "<p>Draft</p>" })] };
    serve(
      ...base,
      (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined),
      route("/api/threads", { threads: [draft], total: 1, fetchedAt: "2030-01-05T00:00:00Z", refreshing: false, pending: { id: "PRR_1", commit: A, comments: 1 } }),
      diff,
      file,
      writes(() => head),
    );
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    expect(screen.getByText("Pending")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Comment on new line 1" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Comment on lines" }), { target: { value: "Why?" } });
    // pushed to: GitHub would put the comment on the new head's lines
    head = B;
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#7" }));
    expect(await screen.findByText(/Lines are commented on in the new diff/)).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: "Comment on lines" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Comment on new line/ })).toBeNull();
    // the lines chosen and the text written were of the old commit's diff
    fireEvent.click(screen.getByRole("button", { name: /Show the new diff/ }));
    expect(await screen.findByText(`// at ${B.slice(0, 7)}`)).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: "Comment on lines" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Comment on new line 1" }));
    expect((screen.getByRole("textbox", { name: "Comment on lines" }) as HTMLTextAreaElement).value).toBe("");
    fireEvent.click(screen.getByRole("button", { name: "Discard…" }));
    fireEvent.click(screen.getByRole("button", { name: "Discard it" }));
    await vi.waitFor(() => expect(pullWrites()).toEqual([expect.objectContaining({ op: "discard", target: "PRR_1" })]));
  });

  it("refuses a comment on lines when the head moved before it was sent", async () => {
    let head = A;
    serve(...base, (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined), threads, diff, file, writes(() => head));
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Comment on new line 2" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Comment on lines" }), { target: { value: "Why?" } });
    head = B;
    fireEvent.click(screen.getByRole("button", { name: "Start a review" }));
    expect((await screen.findByRole("alert")).textContent).toContain("nothing was sent");
    expect(pullWrites()).toEqual([expect.objectContaining({ op: "thread", head: A, line: 2 })]);
  });

  it("replies to a thread and resolves it", async () => {
    serve(
      ...base,
      route("/api/pull", pull()),
      route("/api/threads", { threads: [{ ...thread, canReply: true, canResolve: true }], total: 1, fetchedAt: "2030-01-05T00:00:00Z", refreshing: false }),
      writes(() => A),
    );
    show("/github.com/octo-org/tool/pull/7");
    fireEvent.click(await screen.findByRole("button", { name: "Reply…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Reply" }), { target: { value: "Because." } });
    fireEvent.click(screen.getByRole("button", { name: "Reply" }));
    await vi.waitFor(() => expect(pullWrites()).toEqual([expect.objectContaining({ op: "reply", target: "T_1", body: "Because." })]));
    fireEvent.click(screen.getByRole("button", { name: "Resolve conversation" }));
    await vi.waitFor(() => expect(pullWrites()[1]).toEqual(expect.objectContaining({ op: "resolve", target: "T_1" })));
  });

  it("reviews the diff it shows: an older head is refused, not reviewed", async () => {
    let head = A;
    serve(...base, (u) => (u.pathname === "/api/pull" ? [200, pull(head)] : undefined), threads, diff, file, writes(() => head));
    show("/github.com/octo-org/tool/pull/7/files");
    expect(await screen.findByText(`// at ${A.slice(0, 7)}`)).toBeTruthy();
    head = B;
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#7" }));
    expect(await screen.findByText("New commits were pushed since", { exact: false })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Review changes/ }));
    fireEvent.click(screen.getByRole("radio", { name: /Approve/ }));
    fireEvent.click(screen.getByRole("button", { name: "Submit review" }));
    expect((await screen.findByRole("alert")).textContent).toContain("nothing was sent");
    expect(pullWrites()).toEqual([expect.objectContaining({ op: "review", head: A })]);
  });

  it("edits the title, asks for reviewers, and closes the pull request", async () => {
    serve(...base, route("/api/pull", pull()), threads, writes(() => A), route("/api/options", {
      options: [{ id: "U_1", name: "monalisa" }, { id: "T_1", name: "octo-org/core", description: "Core" }, { id: "U_2", name: "octocat" }],
    }));
    show("/github.com/octo-org/tool/pull/7");
    fireEvent.click(await screen.findByRole("button", { name: "Edit title" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Title" }), { target: { value: "Add a timeout of 5s" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await vi.waitFor(() => expect(pullWrites()[0]).toMatchObject({ op: "title", title: "Add a timeout of 5s" }));
    fireEvent.click(screen.getByRole("button", { name: "Edit reviewers" }));
    // the author is not one to ask; a team asked for is chosen
    expect(await screen.findByText("monalisa")).toBeTruthy();
    const list = screen.getByRole("listbox");
    expect(within(list).queryByRole("option", { name: /octocat/ })).toBeNull();
    expect(within(list).getByRole("option", { name: /octo-org\/core/ }).getAttribute("aria-selected")).toBe("true");
    fireEvent.click(screen.getByText("monalisa"));
    fireEvent.click(screen.getByText("octo-org/core"));
    fireEvent.keyDown(document, { key: "Escape" });
    await vi.waitFor(() => expect(pullWrites()[1]).toMatchObject({ op: "reviewers", add: ["monalisa"], remove: ["octo-org/core"] }));
    fireEvent.click(screen.getByRole("button", { name: "Close pull request" }));
    await vi.waitFor(() => expect(pullWrites()[2]).toEqual({ repo: "octo-org/tool", number: 7, id: "PR_7", op: "close" }));
  });

  it("says when GitHub would not give the diff", async () => {
    serve(...base, route("/api/pull", pull()), threads, route("/api/diff", { head: A, base: "", files: [], tooLarge: true }));
    show("/github.com/octo-org/tool/pull/7/files");
    expect((await screen.findByRole("alert")).textContent).toContain("does not give a diff this large");
  });
});
