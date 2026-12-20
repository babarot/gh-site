import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, calls, sent, serve, route, FakeEventSource, row, base, show } from "./app";

describe("an issue", () => {
  const ev = (id: string, kind: string, extra: object = {}) => ({ id, kind, actor: "hubot", at: "2030-01-02T00:00:00Z", ...extra });
  const issue = (before = "") => ({
    item: { ...row(12).item, id: "I_12", pr: false, title: "Crash on start", state: "CLOSED", author: "octocat" },
    stateReason: "COMPLETED",
    bodyHTML: '<p>It crashes. See <a href="/github.com/octo-org/tool/issues/3">#3</a></p>',
    milestone: "v1.0",
    type: "Bug",
    typeColor: "RED",
    parent: { repo: "octo-org/tool", number: 3, pr: false, title: "Stability", state: "OPEN", draft: false },
    subIssues: [{ repo: "octo-org/tool", number: 13, pr: false, title: "Log the crash", state: "CLOSED", draft: false }],
    subTotal: 2,
    subDone: 1,
    projects: [
      {
        project: "Roadmap",
        number: 1,
        url: "https://github.com/orgs/octo-org/projects/1",
        itemId: "PVTI_1",
        projectId: "PVT_1",
        fields: [{ field: "Status", value: "Done", color: "GREEN", fieldId: "F_1", optionId: "o_done" }],
      },
    ],
    projectsUnread: false,
    projectsReadOnly: false,
    reactions: [{ content: "HEART", count: 2, mine: true }],
    can: { update: true, label: true, assign: true, milestone: true, type: true, close: true, reopen: true, react: true },
    timeline: {
      total: 60,
      before,
      events: [
        ev("IC_1", "IssueComment", { bodyHTML: "<p>Same here.</p>", association: "MEMBER", canEdit: true, canDelete: true }),
        ev("LE_1", "LabeledEvent", { label: { name: "bug", color: "d73a4a" } }),
        ev("CR_1", "CrossReferencedEvent", { willClose: true, ref: { repo: "octo-org/tool", number: 14, pr: true, title: "Fix the crash", state: "MERGED", draft: false } }),
        ev("CE_1", "ClosedEvent", { reason: "COMPLETED" }),
      ],
    },
    fetchedAt: "2030-01-05T00:00:00Z",
    refreshing: false,
  });

  it("links to GitHub what gh-site has no page for: people, bots and commits", async () => {
    const is = issue();
    is.timeline.events = [
      ev("LE_1", "LabeledEvent", { actor: "renovate", actorAvatarUrl: "https://avatars.githubusercontent.com/in/1?s=80&v=4", label: { name: "bug", color: "d73a4a" } }),
      ev("RE_1", "ReferencedEvent", { commit: "abc1234", commitTitle: "Fix it", commitUrl: "https://github.com/octo-org/other/commit/abc1234" }),
      ev("AE_1", "AssignedEvent", { subject: "monalisa" }),
      ev("TE_1", "TransferredEvent", { subject: "octo-org/old" }),
    ];
    serve(...base, route("/api/issue", is));
    show("/github.com/octo-org/tool/issues/12");
    await screen.findByText("Fix it");
    const href = (name: string) => screen.getAllByRole("link", { name }).map((a) => a.getAttribute("href"));
    expect(href("octocat")).toContain("https://github.com/octocat");
    // a bot's page is its app's
    expect(href("renovate")).toEqual(["https://github.com/apps/renovate"]);
    expect(href("monalisa")).toEqual(["https://github.com/monalisa"]);
    // a commit's page is where GitHub says, which may be another repository
    expect(href("abc1234")).toEqual(["https://github.com/octo-org/other/commit/abc1234"]);
    expect(screen.getByRole("link", { name: "abc1234" }).getAttribute("target")).toBe("_blank");
    // a repository gh-site has a page for opens in gh-site
    expect(href("octo-org/old")).toEqual(["/github.com/octo-org/old/issues"]);
  });

  it("shows a bot by the picture GitHub gives for it, not by its login", async () => {
    const pic = "https://avatars.githubusercontent.com/in/1?s=80&v=4";
    const is = issue();
    is.timeline.events = [
      ev("IC_1", "IssueComment", { actor: "renovate", actorAvatarUrl: pic, bodyHTML: "<p>Updated.</p>" }),
      ev("LE_1", "LabeledEvent", { actor: "renovate", actorAvatarUrl: pic, label: { name: "bug", color: "d73a4a" } }),
      ev("CE_1", "ClosedEvent", { reason: "COMPLETED" }),
    ];
    serve(...base, route("/api/issue", is));
    const { container } = show("/github.com/octo-org/tool/issues/12");
    expect(await screen.findByText("Updated.")).toBeTruthy();
    const srcs = [...container.querySelectorAll<HTMLImageElement>("img.avatar")].map((i) => new URL(i.src).searchParams.get("u"));
    expect(srcs.filter((u) => u === pic)).toHaveLength(2);
    // a user's is still found by the login
    expect(srcs).toContain("https://github.com/hubot.png?size=32");
    expect(srcs.some((u) => u?.startsWith("https://github.com/renovate.png"))).toBe(false);
    expect(screen.getByText("Bot")).toBeTruthy();
  });

  it("shows the body, the timeline and the side, and reads older events when asked", async () => {
    serve(...base, route("/api/issue", issue("Y3Vyc29y")), route("/api/timeline", { total: 60, events: [ev("IC_0", "IssueComment", { bodyHTML: "<p>First!</p>" })] }));
    show("/github.com/octo-org/tool/issues/12");
    expect(await screen.findByRole("heading", { name: /Crash on start/ })).toBeTruthy();
    expect(screen.getByText("It crashes.", { exact: false })).toBeTruthy();
    expect(screen.getByText("Same here.")).toBeTruthy();
    expect(screen.getByText("linked a pull request that will close this issue", { exact: false })).toBeTruthy();
    expect(screen.getByText("closed this as completed", { exact: false })).toBeTruthy();
    expect(screen.getByText("Done")).toBeTruthy();
    expect(screen.getByText("Sub-issues 1 of 2")).toBeTruthy();
    expect(screen.getByText("Stability")).toBeTruthy();
    // pull requests and issues open in gh-site
    expect(screen.getByText("Fix the crash").closest("a")?.getAttribute("href")).toBe("/github.com/octo-org/tool/pull/14");
    expect(screen.getByText("Log the crash").closest("a")?.getAttribute("href")).toBe("/github.com/octo-org/tool/issues/13");
    const q = calls.find((u) => u.pathname === "/api/issue")!.searchParams;
    expect([q.get("repo"), q.get("number")]).toEqual(["octo-org/tool", "12"]);
    fireEvent.click(screen.getByRole("button", { name: /Load 50 older of 56 hidden/ }));
    expect(await screen.findByText("First!")).toBeTruthy();
    expect(calls.find((u) => u.pathname === "/api/timeline")?.searchParams.get("before")).toBe("Y3Vyc29y");
  });

  it("follows a link in the body without leaving the page", async () => {
    serve(...base, route("/api/issue", issue()));
    show("/github.com/octo-org/tool/issues/12");
    await screen.findByRole("heading", { name: /Crash on start/ });
    fireEvent.click(screen.getByText("#3"));
    await vi.waitFor(() => expect(calls.filter((u) => u.pathname === "/api/issue").at(-1)?.searchParams.get("number")).toBe("3"));
  });

  it("reads the issue again when the server says it changed", async () => {
    serve(...base, route("/api/issue", issue()));
    show("/github.com/octo-org/tool/issues/12");
    await screen.findByRole("heading", { name: /Crash on start/ });
    const before = calls.filter((u) => u.pathname === "/api/issue").length;
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#99" }));
    expect(calls.filter((u) => u.pathname === "/api/issue").length).toBe(before);
    await act(async () => FakeEventSource.last?.emit({ type: "issue", issue: "octo-org/tool#12" }));
    expect(calls.filter((u) => u.pathname === "/api/issue").length).toBe(before + 1);
  });

  it("opens an issue from a list in gh-site", async () => {
    serve(...base, (u) =>
      u.pathname === "/api/search"
        ? [200, { query: "q", scoped: false, rows: [{ ...row(5), item: { ...row(5).item, pr: false } }], total: 1, more: false, fetchedAt: "2030-01-03T00:00:00Z", refreshing: false }]
        : undefined,
    );
    show("/views/issues-assigned");
    expect((await screen.findByText("Change 5")).closest("a")?.getAttribute("href")).toBe("/github.com/octo-org/tool/issues/5");
  });

  // write answers what a write to the issue answers: the issue, changed
  const write =
    (change: (body: Record<string, unknown>) => object): Handler =>
    (u, init) =>
      u.pathname === "/api/write" ? [200, { ...issue(), ...change(JSON.parse(String(init?.body))) }] : undefined;

  it("edits the title, and draws what the write answered", async () => {
    serve(...base, route("/api/issue", issue()), write((b) => ({ item: { ...issue().item, title: b.title } })));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.click(await screen.findByRole("button", { name: "Edit title" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Title" }), { target: { value: "Crash on start-up" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("heading", { name: /Crash on start-up/ })).toBeTruthy();
    expect(sent.at(-1)?.body).toEqual({ op: "title", title: "Crash on start-up", repo: "octo-org/tool", number: 12, id: "I_12" });
  });

  it("keeps a comment as a draft, and sends it with the issue reopened", async () => {
    serve(...base, route("/api/issue", issue()), write(() => ({ item: { ...issue().item, state: "OPEN" } })));
    const first = show("/github.com/octo-org/tool/issues/12");
    fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: "It is back." } });
    first.unmount();
    show("/github.com/octo-org/tool/issues/12");
    const box = (await screen.findByRole("textbox", { name: "Comment" })) as HTMLTextAreaElement;
    expect(box.value).toBe("It is back.");
    fireEvent.click(screen.getByRole("button", { name: /Reopen with comment/ }));
    await screen.findByRole("button", { name: /Close issue/ });
    expect(sent.at(-1)?.body).toMatchObject({ op: "reopen", body: "It is back." });
    expect((screen.getByRole("textbox", { name: "Comment" }) as HTMLTextAreaElement).value).toBe("");
    expect(Object.keys(localStorage).filter((k) => k.includes("comment:"))).toEqual([]);
  });

  it("adds and takes away labels when the picker closes", async () => {
    const labels = [
      { id: "LA_bug", name: "bug", color: "d73a4a" },
      { id: "LA_docs", name: "docs", color: "0075ca" },
    ];
    serve(...base, route("/api/issue", issue()), route("/api/options", { options: labels }), write(() => ({})));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.click(await screen.findByRole("button", { name: "Edit labels" }));
    const dialog = await screen.findByRole("dialog", { name: "Apply labels to this issue" });
    const docs = await within(dialog).findByRole("option", { name: /docs/ });
    expect(within(dialog).getByRole("option", { name: /bug/ }).getAttribute("aria-selected")).toBe("true");
    fireEvent.click(docs);
    fireEvent.click(within(dialog).getByRole("option", { name: /bug/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Done" }));
    await vi.waitFor(() => expect(sent.at(-1)?.body).toMatchObject({ op: "labels", add: ["LA_docs"], remove: ["LA_bug"] }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("takes a reaction back, and deletes a comment after asking", async () => {
    serve(...base, route("/api/issue", issue()), write(() => ({})));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.click(await screen.findByRole("button", { name: "heart: 2" }));
    await vi.waitFor(() => expect(sent.at(-1)?.body).toMatchObject({ op: "react", target: "I_12", content: "HEART", undo: true }));
    fireEvent.click(screen.getAllByRole("button", { name: "Comment actions" })[1]);
    fireEvent.click(screen.getByRole("button", { name: "Delete comment" }));
    expect(sent.length).toBe(1);
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    await vi.waitFor(() => expect(sent.at(-1)?.body).toMatchObject({ op: "deleteComment", target: "IC_1" }));
  });

  it("marks the author's comments, and quotes a comment into the reply", async () => {
    serve(...base, route("/api/issue", issue()), route("/api/source", { body: "Same here.\nOn 1.2 too." }));
    show("/github.com/octo-org/tool/issues/12");
    const heads = await screen.findAllByRole("button", { name: "Comment actions" });
    expect(screen.getAllByText("Author").length).toBeGreaterThan(0);
    expect(screen.getByText("Member")).toBeTruthy();
    fireEvent.click(heads[1]);
    fireEvent.click(screen.getByRole("button", { name: /Quote reply/ }));
    const box = screen.getByRole("textbox", { name: "Comment" }) as HTMLTextAreaElement;
    await vi.waitFor(() => expect(box.value).toBe("> Same here.\n> On 1.2 too.\n\n"));
  });

  it("tells what closes the issue, who took part, and subscribes to it", async () => {
    const following = {
      subscription: "SUBSCRIBED",
      canSubscribe: true,
      noScope: false,
      participants: ["octocat", "dependabot[bot]"],
      participantCount: 2,
      linked: [{ id: "PR_9", repo: "octo-org/tool", number: 9, pr: true, title: "Fix the crash", state: "MERGED", draft: false }],
    };
    serve(...base, route("/api/issue", { ...issue(), following }), write(() => ({})));
    const first = show("/github.com/octo-org/tool/issues/12");
    const dev = (await screen.findByRole("heading", { name: "Development" })).closest("section") as HTMLElement;
    expect(within(dev).getByRole("link", { name: /Fix the crash/ })).toBeTruthy();
    expect(screen.getByText("2 participants")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Unsubscribe" }));
    await vi.waitFor(() => expect(sent.at(-1)?.body).toMatchObject({ op: "subscribe", undo: true }));
    first.unmount();
    serve(...base, route("/api/issue", { ...issue(), following: { ...following, noScope: true } }));
    show("/github.com/octo-org/tool/issues/12");
    expect(await screen.findByText("gh auth refresh -s notifications")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Unsubscribe" })).toBeNull();
  });

  it("sets a Project's field, or says how to let the token", async () => {
    serve(
      ...base,
      route("/api/issue", issue()),
      route("/api/options", { options: [{ id: "o_todo", name: "Todo", color: "GRAY", field: "Status", fieldId: "F_1" }] }),
      write(() => ({})),
    );
    const first = show("/github.com/octo-org/tool/issues/12");
    fireEvent.click(await screen.findByRole("button", { name: "Edit the fields of Roadmap" }));
    fireEvent.click(await screen.findByRole("button", { name: "Set Status" }));
    fireEvent.click(await screen.findByRole("option", { name: /Todo/ }));
    await vi.waitFor(() =>
      expect(sent.at(-1)?.body).toMatchObject({ op: "setField", target: "PVT_1", item: "PVTI_1", field: "F_1", option: "o_todo" }),
    );
    first.unmount();
    serve(...base, route("/api/issue", { ...issue(), projectsReadOnly: true }));
    show("/github.com/octo-org/tool/issues/12");
    expect(await screen.findByText("gh auth refresh -s project")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Edit projects" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit the fields of Roadmap" })).toBeNull();
  });

  it("says why a write failed", async () => {
    serve(...base, route("/api/issue", issue()), route("/api/write", { error: "GraphQL: Could not close the issue" }, 422));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.click(await screen.findByRole("button", { name: /Reopen issue/ }));
    expect((await screen.findByRole("alert")).textContent).toContain("Could not close the issue");
  });

  it("makes a new issue, and opens it", async () => {
    serve(
      ...base,
      route("/api/options", { options: [{ id: "LA_docs", name: "docs", color: "0075ca" }] }),
      write((b) => ({ item: { ...issue().item, number: 40, title: b.title, state: "OPEN" } })),
    );
    show("/github.com/octo-org/tool/issues/new");
    const create = await screen.findByRole("button", { name: "Create" });
    expect((create as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByRole("textbox", { name: "Title" }), { target: { value: "Docs are out of date" } });
    fireEvent.click(screen.getByRole("button", { name: "Edit labels" }));
    fireEvent.click(await screen.findByRole("option", { name: /docs/ }));
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    fireEvent.click(create);
    expect(await screen.findByRole("heading", { name: /Docs are out of date/ })).toBeTruthy();
    expect(sent.at(-1)?.body).toMatchObject({ op: "create", repo: "octo-org/tool", title: "Docs are out of date", labels: ["LA_docs"] });
    // read again from the server, which fails here: the page stays
    await vi.waitFor(() => expect(calls.some((u) => u.pathname === "/api/issue")).toBe(true));
    expect(screen.getByRole("heading", { name: /Docs are out of date/ })).toBeTruthy();
  });

  it("sends a comment once, however often it is asked", async () => {
    let answer: (v: Response) => void = () => {};
    serve(...base, route("/api/issue", issue()));
    const fetched = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (input, init) => {
      if (String(input).startsWith("/api/write")) {
        sent.push({ method: "POST", path: "/api/write", body: JSON.parse(String(init?.body)) });
        return new Promise<Response>((r) => (answer = r));
      }
      return fetched(input, init);
    });
    show("/github.com/octo-org/tool/issues/12");
    const box = await screen.findByRole("textbox", { name: "Comment" });
    fireEvent.change(box, { target: { value: "Once." } });
    fireEvent.keyDown(box, { key: "Enter", metaKey: true });
    fireEvent.keyDown(box, { key: "Enter", metaKey: true });
    fireEvent.click(screen.getByRole("button", { name: "Comment" }));
    await vi.waitFor(() => expect(sent.length).toBe(1));
    expect((box as HTMLTextAreaElement).readOnly).toBe(true);
    fireEvent.keyDown(box, { key: "Enter", metaKey: true });
    await act(async () => {});
    expect(sent.length).toBe(1);
    await act(async () => answer(new Response(JSON.stringify(issue()), { status: 200, headers: { "Content-Type": "application/json" } })));
    await vi.waitFor(() => expect((box as HTMLTextAreaElement).value).toBe(""));
  });

  it("says what of a write was not made, and drops what was", async () => {
    serve(...base, route("/api/issue", issue()), write(() => ({ warning: "write reopen: the issue could not be reopened" })));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: "Back again." } });
    fireEvent.click(screen.getByRole("button", { name: /Reopen with comment/ }));
    expect((await screen.findByRole("alert")).textContent).toContain("could not be reopened");
    expect((screen.getByRole("textbox", { name: "Comment" }) as HTMLTextAreaElement).value).toBe("");
  });

  it("keeps a comment GitHub refused while it closed the issue", async () => {
    serve(...base, route("/api/issue", issue()), write(() => ({ warning: "write reopen: Body is too long", unmade: ["comment"] })));
    show("/github.com/octo-org/tool/issues/12");
    fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: "A long text." } });
    fireEvent.click(screen.getByRole("button", { name: /Reopen with comment/ }));
    expect((await screen.findByRole("alert")).textContent).toContain("Body is too long");
    expect((screen.getByRole("textbox", { name: "Comment" }) as HTMLTextAreaElement).value).toBe("A long text.");
  });
});
