import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Handler, sent, serve, route, search, base, show, favorites } from "./app";

describe("Ask AI", () => {
  beforeEach(() => localStorage.clear());
  const turn0 = { seq: 0, prompt: "Summarize this", context: ["octo-org/tool#7"], parts: [], state: "running", startedAt: "2030-01-02T00:00:00Z" };
  const done = {
    ...turn0,
    state: "done",
    parts: [
      { kind: "tool", toolId: "t1", tool: "search_items", input: '{"query":"repo:octo-org/tool crash"}', done: true, result: JSON.stringify({ items: [{ repo: "octo-org/tool", number: 8, pr: true, title: "Fix the crash", state: "OPEN" }] }) },
      { kind: "text", text: "It is **fixed** by #8.", html: "<p>It is <strong>fixed</strong> by #8.</p>" },
    ],
  };
  const sse = (...ds: object[]) => ds.map((d) => `data: ${JSON.stringify(d)}\n\n`).join("");
  function ai() {
    let conv: { turns: object[] } | null = null;
    const h: Handler = (u, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      if (u.pathname === "/api/agents") return [200, { agents: [{ id: "claude", name: "Claude Code" }, { id: "copilot", name: "Copilot CLI" }] }];
      // the issue's page itself is not read in these tests
      if (u.pathname === "/api/conversations" && init?.method === "POST") {
        conv = { id: "c-1", agent: body.agent, repo: body.repo, title: "New conversation", createdAt: "2030-01-02T00:00:00Z", updatedAt: "2030-01-02T00:00:00Z", turns: [] } as never;
        return [200, conv];
      }
      if (u.pathname === "/api/conversations") return [200, { conversations: conv ? [{ ...conv, title: "Summarize this" }] : [] }];
      if (u.pathname === "/api/conversations/c-1/messages") return [202, turn0];
      if (u.pathname === "/api/conversations/c-1/stream")
        return [
          200,
          sse(
            { type: "turn", index: 0, turn: turn0 },
            { type: "part", index: 0, part: { kind: "tool", toolId: "t1", tool: "search_items", input: '{"query":"repo:octo-org/tool crash"}' } },
            { type: "part", index: 1, part: { kind: "text", text: "It is " } },
            { type: "text", index: 1, text: "fixed" },
            { type: "turn", index: 0, turn: done },
          ),
        ];
      if (u.pathname === "/api/conversations/c-1" && init?.method === "DELETE") {
        conv = null;
        return [204, null];
      }
      if (u.pathname === "/api/conversations/c-1") return [200, { ...conv, turns: [done] }];
      return undefined;
    };
    return h;
  }

  it("trusts a repository on its page, and starts a conversation about it at a wider level", async () => {
    let trusted = "";
    serve(...base, search, favorites([]), (u, init) => {
      if (u.pathname === "/api/agents") return [200, { agents: [{ id: "claude", name: "Claude Code", levels: ["restricted", "read", "terminal"] }] }];
      if (u.pathname === "/api/trusted/octo-org/tool") return [200, { repo: "octo-org/tool", trusted: trusted || undefined, clone: true }];
      if (u.pathname === "/api/trusted" && init?.method === "POST") {
        trusted = JSON.parse(String(init.body)).level;
        return [204, null];
      }
      if (u.pathname === "/api/conversations" && init?.method === "POST")
        return [200, { id: "c-2", agent: "claude", repo: "octo-org/tool", level: "terminal", title: "New conversation", createdAt: "2030-01-02T00:00:00Z", updatedAt: "2030-01-02T00:00:00Z", turns: [] }];
      if (u.pathname === "/api/conversations/c-2/messages") return [202, { seq: 0, prompt: "Run the tests", parts: [], state: "running", startedAt: "2030-01-02T00:00:00Z" }];
      if (u.pathname === "/api/conversations/c-2/stream") return [200, sse({ type: "idle", index: 0 })];
      return undefined;
    });
    show("/github.com/octo-org/tool");
    const pick = await screen.findByRole("combobox", { name: "What the AI may do with octo-org/tool" });
    expect((pick as HTMLSelectElement).value).toBe("restricted");
    fireEvent.click(screen.getByRole("button", { name: /Ask AI/ }));
    const panel = await screen.findByRole("complementary", { name: "Ask AI" });
    // not trusted yet: no wider level to choose
    expect(within(panel).queryByRole("combobox", { name: "Level" })).toBeNull();
    fireEvent.change(pick, { target: { value: "terminal" } });
    await vi.waitFor(() => expect(sent).toContainEqual({ method: "POST", path: "/api/trusted", body: { repo: "octo-org/tool", level: "terminal" } }));
    const level = await within(panel).findByRole("combobox", { name: "Level" });
    fireEvent.change(level, { target: { value: "terminal" } });
    fireEvent.change(within(panel).getByRole("textbox", { name: "Prompt" }), { target: { value: "Run the tests" } });
    fireEvent.click(within(panel).getByRole("button", { name: "Send" }));
    await vi.waitFor(() => expect(sent.find((x) => x.path === "/api/conversations")?.body).toEqual({ agent: "claude", repo: "octo-org/tool", level: "terminal" }));
  });

  it("shows a tool use the AI asks about with what it would run, and sends the answer", async () => {
    const asking = { kind: "approval", toolId: "k1", tool: "Bash", input: '{"command":"make test","description":"Run the tests"}', approval: "asking" };
    localStorage.setItem("gh-site:ai-conversation", "c-3");
    localStorage.setItem("gh-site:ai", "open");
    serve(...base, (u) => {
      if (u.pathname === "/api/agents") return [200, { agents: [{ id: "claude", name: "Claude Code", levels: ["restricted", "read", "terminal"] }] }];
      if (u.pathname === "/api/conversations/c-3/stream") return [200, sse({ type: "idle", index: 0 })];
      if (u.pathname === "/api/conversations/c-3")
        return [200, { id: "c-3", agent: "claude", repo: "octo-org/tool", level: "terminal", title: "Run", createdAt: "2030-01-02T00:00:00Z", updatedAt: "2030-01-02T00:00:00Z",
          turns: [{ seq: 0, prompt: "Run the tests", parts: [asking], state: "done", startedAt: "2030-01-02T00:00:00Z" }] }];
      if (u.pathname === "/api/conversations/c-3/approvals/k1") return [204, null];
      return undefined;
    });
    show("/");
    const ask = await screen.findByRole("region", { name: "The AI asks to use Bash" });
    expect(within(ask).getByText("make test")).toBeTruthy();
    expect(screen.getByText(/The AI may do what it does in a terminal/)).toBeTruthy();
    fireEvent.click(within(ask).getByRole("button", { name: "Allow once" }));
    await vi.waitFor(() => expect(sent).toContainEqual({ method: "POST", path: "/api/conversations/c-3/approvals/k1", body: { allow: true } }));
    expect(await within(ask).findByText("Allowed")).toBeTruthy();
  });

  it("shows a proposal as a card to run as a bulk job, and keeps what was done", async () => {
    const proposal = {
      op: "addLabel",
      label: "bug",
      summary: "Both crash on start",
      items: [
        { repo: "octo-org/tool", number: 7, id: "I_7", pr: false, title: "It crashes" },
        { repo: "octo-org/tool", number: 9, id: "I_9", pr: false, title: "It crashes too" },
      ],
    };
    const part = { kind: "tool", toolId: "t2", tool: "propose_actions", input: '{"op":"addLabel"}', done: true, result: "{}", proposal: { ...proposal, id: "p-1", createdAt: "2030-01-02T00:00:00Z" } };
    let decided: object | null = null;
    const turn = { ...done, parts: [part] };
    localStorage.setItem("gh-site:ai-conversation", "c-1");
    localStorage.setItem("gh-site:ai", "open");
    serve(...base, (u, init) => {
      if (u.pathname === "/api/agents") return [200, { agents: [{ id: "claude", name: "Claude Code" }] }];
      if (u.pathname === "/api/conversations/c-1/stream") return [200, sse({ type: "idle", index: 0 })];
      if (u.pathname === "/api/conversations/c-1")
        return [200, { id: "c-1", agent: "claude", title: "Label them", createdAt: "2030-01-02T00:00:00Z", updatedAt: "2030-01-02T00:00:00Z", turns: [decided ? { ...turn, parts: [{ ...part, ...decided }] } : turn] }];
      if (u.pathname === "/api/conversations/c-1/proposals/t2") {
        decided = init?.body ? JSON.parse(String(init.body)) : {};
        return [204, null];
      }
      if (u.pathname === "/api/bulk/plan") return [200, { op: "addLabel", items: JSON.parse(String(init?.body)).items.map((i: object) => ({ ...i, steps: [{ name: "addLabel", state: "pending" }], state: "pending" })) }];
      if (u.pathname === "/api/bulk") return [200, { id: "mk1-2" }];
      if (u.pathname === "/api/bulk/mk1-2")
        return [200, { id: "mk1-2", op: "addLabel", state: "done", startedAt: "2030-01-02T00:00:00Z", items: proposal.items.map((i) => ({ ...i, state: "done", steps: [] })) }];
      return undefined;
    });
    show("/");
    const card = await screen.findByRole("region", { name: "Proposal: Add label 2" });
    expect(within(card).getByText("Both crash on start")).toBeTruthy();
    expect(within(card).getByRole("link", { name: "It crashes too" })).toBeTruthy();
    fireEvent.click(within(card).getByRole("button", { name: "Review and run…" }));
    const dialog = await screen.findByRole("dialog");
    // the label the AI chose can be changed before it runs
    expect((within(dialog).getByRole("combobox", { name: "Label" }) as HTMLInputElement).value).toBe("bug");
    fireEvent.click(within(dialog).getByRole("button", { name: "Review" }));
    fireEvent.click(await within(dialog).findByRole("button", { name: "Add label 2" }));
    await waitFor(() => expect(decided).toEqual({ job: "mk1-2" }));
    expect(sent.find((s) => s.path === "/api/bulk")?.body).toMatchObject({ op: "addLabel", label: "bug" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    expect(await within(card).findByRole("button", { name: "See how it went" })).toBeTruthy();
  });

  it("tells the AI the page's issue, and shows the answer as it comes", async () => {
    serve(...base, ai());
    show("/github.com/octo-org/tool/issues/7");
    fireEvent.click(await screen.findByRole("button", { name: /Ask AI/ }));
    const panel = await screen.findByRole("complementary", { name: "Ask AI" });
    expect(within(panel).getByRole("button", { name: "Do not tell the AI about octo-org/tool#7" })).toBeTruthy();
    fireEvent.change(await within(panel).findByRole("combobox", { name: "AI" }), { target: { value: "copilot" } });
    fireEvent.click(await within(panel).findByRole("button", { name: "Summarize this" }));
    await within(panel).findByText("fixed", { selector: "strong" });
    expect(sent.find((s) => s.path === "/api/conversations")?.body).toEqual({ agent: "copilot", repo: "octo-org/tool" });
    expect(sent.find((s) => s.path === "/api/conversations/c-1/messages")?.body).toEqual({ prompt: "Summarize this", about: { items: ["octo-org/tool#7"], repo: "octo-org/tool" } });
    // what the tool found is a card that opens in gh-site
    expect(within(panel).getByRole("link", { name: "Fix the crash" }).getAttribute("href")).toBe("/github.com/octo-org/tool/pull/8");
    expect(within(panel).getByText("repo:octo-org/tool crash")).toBeTruthy();
    expect(localStorage.getItem("gh-site:ai-conversation")).toBe("c-1");
  });

  it("leaves out what the user takes away, and deletes a conversation", async () => {
    serve(...base, ai());
    localStorage.setItem("gh-site:ai", "open");
    show("/github.com/octo-org/tool/issues/7");
    const panel = await screen.findByRole("complementary", { name: "Ask AI" });
    fireEvent.click(within(panel).getByRole("button", { name: "Do not tell the AI about octo-org/tool#7" }));
    fireEvent.change(within(panel).getByRole("textbox", { name: "Prompt" }), { target: { value: "What is new today?" } });
    fireEvent.keyDown(within(panel).getByRole("textbox", { name: "Prompt" }), { key: "Enter", metaKey: true });
    await vi.waitFor(() => expect(sent.some((s) => s.path === "/api/conversations/c-1/messages")).toBe(true));
    expect(sent.find((s) => s.path === "/api/conversations")?.body).toEqual({ agent: "claude", repo: "" });
    expect(sent.find((s) => s.path === "/api/conversations/c-1/messages")?.body).toEqual({ prompt: "What is new today?", about: {} });
    await within(panel).findByText("fixed", { selector: "strong" });
    fireEvent.click(within(panel).getByRole("button", { name: "Conversations" }));
    fireEvent.click(await within(panel).findByRole("button", { name: "Delete Summarize this" }));
    await within(panel).findByText("No conversations yet.");
    expect(localStorage.getItem("gh-site:ai-conversation")).toBeNull();
  });

  it("opens with a, but not while typing", async () => {
    serve(...base, ai(), route("/api/search", { query: "is:open is:pr review-requested:@me", rows: [], total: 0, fetchedAt: "2030-01-02T00:00:00Z", complete: true }));
    show();
    await screen.findByRole("button", { name: /Ask AI/ });
    fireEvent.keyDown(screen.getByRole("searchbox", { name: "Search issues and pull requests" }), { key: "a" });
    expect(screen.queryByRole("complementary", { name: "Ask AI" })).toBeNull();
    fireEvent.keyDown(document.body, { key: "a" });
    const panel = await screen.findByRole("complementary", { name: "Ask AI" });
    expect(within(panel).getByRole("button", { name: "Do not tell the AI about is:open is:pr review-requested:@me" })).toBeTruthy();
    expect(await within(panel).findByRole("button", { name: "Which of these need me first?" })).toBeTruthy();
  });
});
