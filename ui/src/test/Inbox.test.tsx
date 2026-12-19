import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, sent, serve, route, FakeEventSource, row, search, base, show, media } from "./app";

describe("the inbox", () => {
  const note = (id: string, over: Record<string, unknown> = {}) => ({
    id,
    reason: "mention",
    unread: true,
    updatedAt: "2030-01-02T00:00:00Z",
    repo: "octo-org/tool",
    kind: "PullRequest",
    number: Number(id),
    title: `Change ${id}`,
    state: "OPEN",
    ...over,
  });
  let notes: ReturnType<typeof note>[] = [];
  const inbox: Handler = (u, init) => {
    if (u.pathname !== "/api/inbox") return undefined;
    if (init?.method === "POST") {
      const m = JSON.parse(String(init.body));
      if (m.op === "done") notes = notes.filter((n) => !m.ids.includes(n.id));
      if (m.op === "read") notes = notes.map((n) => (m.ids.includes(n.id) ? { ...n, unread: false } : n));
      if (m.op === "readAll") notes = notes.map((n) => ({ ...n, unread: false }));
      if (m.op === "readItem") notes = notes.map((n) => (n.repo === m.repo && n.number === m.number ? { ...n, unread: false } : n));
    }
    return [200, { notifications: notes, more: false, fetchedAt: "2030-01-03T00:00:00Z", readOnOpen: true }];
  };
  const marks = () => sent.filter((x) => x.path === "/api/inbox").map((x) => x.body);

  beforeEach(() => {
    notes = [
      note("1"),
      note("2", { unread: false, state: "MERGED" }),
      note("3", { kind: "Issue", reason: "assign", state: "CLOSED" }),
      note("4", { kind: "Release", number: undefined, title: "v1.0.0", url: "https://github.com/octo-org/tool/releases", state: undefined }),
    ];
  });

  it("marks the chosen ones done in a job", async () => {
    const bulk: Handler = (u, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      if (u.pathname === "/api/bulk/plan") return [200, { items: body.items.map((it: object) => ({ ...it, steps: [{ name: "done", state: "pending" }], state: "pending" })) }];
      if (u.pathname === "/api/bulk") return [200, { id: "j-3", op: "done", state: "running", startedAt: "2030-01-03T00:00:00Z", items: body.items }];
      if (u.pathname === "/api/bulk/j-3")
        return [200, { id: "j-3", op: "done", state: "done", startedAt: "2030-01-03T00:00:00Z", items: [{ thread: "1", steps: [{ name: "done", state: "done" }], state: "done" }, { thread: "3", steps: [{ name: "done", state: "done" }], state: "done" }] }];
      return undefined;
    };
    serve(...base, inbox, bulk);
    show("/inbox");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Select Change 1" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select Change 3" }));
    expect(screen.getByText("2 selected")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    const dialog = await screen.findByRole("dialog", { name: "Done" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "Done 2" }));
    await vi.waitFor(() => expect(sent.at(-1)?.path).toBe("/api/bulk"));
    expect(sent.at(-1)?.body).toMatchObject({ op: "done", items: [{ thread: "1" }, { thread: "3" }] });
    expect(await within(dialog).findByText("Finished: 2 done")).toBeTruthy();
    expect(within(dialog).getByText("Change 3")).toBeTruthy();
  });

  it("lists the notifications, and marks them read and done", async () => {
    serve(...base, inbox);
    show("/inbox");
    expect(await screen.findByText("Change 1")).toBeTruthy();
    expect(screen.getByRole("link", { name: "v1.0.0" }).getAttribute("href")).toBe("https://github.com/octo-org/tool/releases");
    expect(screen.getByRole("link", { name: "Change 3" }).getAttribute("href")).toBe("/github.com/octo-org/tool/issues/3");
    expect(screen.getByText(/Assigned ·/)).toBeTruthy();
    // the sidebar counts the unread
    expect(screen.getByLabelText("3 unread")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Unread/ }));
    expect(screen.queryByText("Change 2")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Hide merged and closed" }));
    expect(screen.queryByText("Change 2")).toBeNull();
    expect(screen.queryByText("Change 3")).toBeNull();
    fireEvent.click(screen.getByRole("checkbox", { name: "Hide merged and closed" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark Change 1 as read" }));
    await vi.waitFor(() => expect(screen.getByLabelText("2 unread")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Done with Change 3" }));
    await vi.waitFor(() => expect(screen.queryByText("Change 3")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: /Mark all as read/ }));
    await vi.waitFor(() => expect(screen.queryByLabelText(/unread$/)).toBeNull());
    expect(marks()).toEqual([{ op: "read", ids: ["1"] }, { op: "done", ids: ["3"] }, { op: "readAll" }]);
  });

  it("keeps its head to one line on a phone: nothing hidden, and Mark all as read as an icon", async () => {
    media.add("(max-width: 767.98px)");
    localStorage.setItem("gh-site:inbox-hide-closed", "1");
    serve(...base, inbox);
    show("/inbox");
    expect(await screen.findByText("Change 1")).toBeTruthy();
    // what was hidden on a wider page is shown, since it cannot be unhidden here
    expect(screen.getByText("Change 2")).toBeTruthy();
    expect(screen.queryByRole("checkbox", { name: "Hide merged and closed" })).toBeNull();
    const all = screen.getByRole("button", { name: "Mark all as read" });
    expect(all.textContent).toBe("");
    fireEvent.click(all);
    await vi.waitFor(() => expect(marks()).toEqual([{ op: "readAll" }]));
  });

  it("marks a list's rows unread, and an issue read when it is opened", async () => {
    const issue = { item: { ...row(1).item, pr: false }, bodyHTML: "", subIssues: [], projects: [], reactions: [], can: {}, timeline: { events: [], total: 0 } };
    serve(...base, search, inbox, route("/api/issue", issue));
    show();
    await screen.findByText("Change 1");
    await vi.waitFor(() => expect(screen.getAllByLabelText("Unread")).toHaveLength(1));
    expect(screen.getByText("Change 1").closest("li")?.querySelector(".unread-dot")).toBeTruthy();
    show("/github.com/octo-org/tool/issues/1");
    await vi.waitFor(() => expect(marks()).toEqual([{ op: "readItem", repo: "octo-org/tool", number: 1 }]));
  });

  it("follows the server when a notification comes", async () => {
    serve(...base, inbox);
    show("/inbox");
    await screen.findByText("Change 1");
    notes = [note("5"), ...notes];
    await act(async () => FakeEventSource.last?.emit({ type: "inbox" }));
    expect(await screen.findByText("Change 5")).toBeTruthy();
  });
});
