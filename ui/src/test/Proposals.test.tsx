import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, sent, serve, FakeEventSource, base, show } from "./app";

describe("proposals", () => {
  const A = "a".repeat(40);
  const proposal = {
    id: "p-1",
    op: "approveMerge",
    summary: "Both are green and small",
    createdAt: "2030-01-02T00:00:00Z",
    items: [
      { repo: "octo-org/tool", number: 1, id: "PR_1", pr: true, title: "Bump a", head: A },
      { repo: "octo-org/tool", number: 2, id: "PR_2", pr: true, title: "Bump b", head: A },
    ],
  };
  function proposals(start: object[]) {
    let list = [...start];
    const h: Handler = (u, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      if (u.pathname === "/api/proposals") return [200, { proposals: list }];
      if (u.pathname.startsWith("/api/proposals/") && init?.method === "DELETE") {
        list = list.filter((p) => (p as { id: string }).id !== u.pathname.split("/").at(-1));
        return [204, null];
      }
      if (u.pathname === "/api/bulk/plan")
        return [200, { items: body.items.map((it: object) => ({ ...it, steps: [{ name: "merge", state: "pending" }], method: "SQUASH", state: "pending" })) }];
      if (u.pathname === "/api/bulk") return [200, { id: "j-9", op: body.op, state: "running", startedAt: "2030-01-03T00:00:00Z", items: body.items }];
      if (u.pathname === "/api/bulk/j-9") return [200, { id: "j-9", op: "approveMerge", state: "running", startedAt: "2030-01-03T00:00:00Z", items: [] }];
      return undefined;
    };
    return { h, add: (p: object) => (list = [p, ...list]) };
  }

  it("lists an outside AI's proposals, runs one as confirmed, and dismisses it", async () => {
    const p = proposals([proposal]);
    serve(...base, p.h);
    show("/proposals");
    expect(await screen.findByText("Both are green and small")).toBeTruthy();
    expect(screen.getByLabelText("1 proposals")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Review and run…" }));
    const dialog = await screen.findByRole("dialog", { name: "Approve and merge" });
    await within(dialog).findAllByText("Merge");
    expect(sent.find((s) => s.path === "/api/bulk/plan")?.body).toMatchObject({ op: "approveMerge", items: [{ number: 1, head: A }, { number: 2, head: A }] });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Include Bump b" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve and merge 1" }));
    await vi.waitFor(() => expect(sent.some((s) => s.path === "/api/bulk")).toBe(true));
    const started = sent.find((s) => s.path === "/api/bulk")!.body as { items: { number: number; head: string }[] };
    expect(started.items.map((i) => [i.number, i.head])).toEqual([[1, A]]);
    // run, it leaves the list
    await vi.waitFor(() => expect(sent.at(-1)).toEqual({ method: "DELETE", path: "/api/proposals/p-1", body: undefined }));
  });

  it("shows a new one when the server says, and dismisses one", async () => {
    const p = proposals([]);
    serve(...base, p.h);
    show("/proposals");
    expect(await screen.findByText("No proposals")).toBeTruthy();
    expect(screen.queryByRole("link", { name: /Proposals/ })).toBeNull();
    p.add({ ...proposal, id: "p-2", op: "addLabel", label: "triage", summary: "Needs a look" });
    await act(async () => FakeEventSource.last?.emit({ type: "proposals" }));
    expect(await screen.findByText("Needs a look")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(await screen.findByText("No proposals")).toBeTruthy();
  });
});
