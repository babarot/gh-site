import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, calls, sent, serve, route, FakeEventSource, views, search, base, show } from "./app";

describe("bulk changes", () => {
  // every row is on screen: happy-dom's IntersectionObserver never says so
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
  const statuses = route("/api/statuses", {
    statuses: { PR_1: { checks: "PENDING", review: "REVIEW_REQUIRED", mergeable: "MERGEABLE", headOid: A }, PR_2: { checks: "SUCCESS", review: "APPROVED", mergeable: "MERGEABLE", headOid: A } },
  });
  // jobs is a made-up job runner: the plan merges, and a job is running
  // until done is set.
  function jobs() {
    const state = { done: false };
    const handler: Handler = (u, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      if (u.pathname === "/api/bulk/plan") {
        return [
          200,
          {
            items: body.items.map((it: { number: number }, i: number) =>
              i === 0
                ? { ...it, steps: [{ name: "approve", state: "pending" }, { name: "wait", state: "pending" }, { name: "merge", state: "pending" }], method: "SQUASH", state: "pending" }
                : { ...it, steps: [], state: "skipped", result: "Checks failing" },
            ),
          },
        ];
      }
      const job = (st: string) => ({
        id: "j-1",
        op: "approveMerge",
        state: st,
        startedAt: "2030-01-03T00:00:00Z",
        items: [{ repo: "octo-org/tool", number: 1, steps: [{ name: "approve", state: "done" }, { name: "wait", state: st === "running" ? "running" : "done" }, { name: "merge", state: st === "running" ? "pending" : "done" }], state: st === "running" ? "waiting" : "done" }],
      });
      if (u.pathname === "/api/bulk" && init?.method === "POST") return [200, job("running")];
      if (u.pathname === "/api/bulk/j-1" && init?.method === "DELETE") return [200, { ...job("canceled"), items: [{ ...job("canceled").items[0], state: "canceled" }] }];
      if (u.pathname === "/api/bulk/j-1") return [200, job(state.done ? "done" : "running")];
      return undefined;
    };
    return { state, handler };
  }

  it("approves and merges what is chosen, pinned to the heads shown, and follows the job", async () => {
    const j = jobs();
    serve(...base, search, statuses, j.handler);
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Select octo-org/tool#1" }));
    await vi.waitFor(() => expect(calls.some((u) => u.pathname === "/api/statuses")).toBe(true));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select all" }));
    expect(screen.getByText("2 selected")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Approve and merge" }));
    const dialog = await screen.findByRole("dialog", { name: "Approve and merge" });
    expect(await within(dialog).findByText("Checks failing")).toBeTruthy();
    expect(within(dialog).getByText("Wait for checks")).toBeTruthy();
    expect(sent.find((s) => s.path === "/api/bulk/plan")?.body).toEqual({
      op: "approveMerge",
      items: [
        { repo: "octo-org/tool", number: 1, id: "PR_1", pr: true, steps: [], head: A },
        { repo: "octo-org/tool", number: 2, id: "PR_2", pr: true, steps: [], head: A },
      ],
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve and merge 1" }));
    await vi.waitFor(() => expect(sent.some((s) => s.path === "/api/bulk")).toBe(true));
    const started = sent.find((s) => s.path === "/api/bulk")!.body as { items: { number: number; steps: { name: string }[] }[] };
    expect(started.items.map((i) => i.number)).toEqual([1]);
    expect(started.items[0].steps.map((s) => s.name)).toEqual(["approve", "wait", "merge"]);
    expect(await within(dialog).findByText("Running, 1 left: 0 done")).toBeTruthy();
    expect(within(dialog).getByText("Waiting for checks")).toBeTruthy();
    j.state.done = true;
    await act(async () => FakeEventSource.last?.emit({ type: "bulk", job: "j-1" }));
    expect(await within(dialog).findByText("Finished: 1 done")).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "Approve and merge: Finished: 1 done" })).toBeTruthy();
  });

  it("stops a job", async () => {
    const j = jobs();
    serve(...base, search, statuses, j.handler);
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Select octo-org/tool#1" }));
    await vi.waitFor(() => expect(calls.some((u) => u.pathname === "/api/statuses")).toBe(true));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select octo-org/tool#1" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select octo-org/tool#1" }));
    fireEvent.click(screen.getByRole("button", { name: "Approve and merge" }));
    fireEvent.click(await screen.findByRole("button", { name: "Approve and merge 1" }));
    fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
    expect(await screen.findByText("Stopped: 0 done, 1 canceled")).toBeTruthy();
    expect(sent.at(-1)).toEqual({ method: "DELETE", path: "/api/bulk/j-1", body: undefined });
  });

  it("leaves out a pull request whose head was not read, and offers a saved view's action first", async () => {
    const withAction = { views: [{ ...views.views[0], action: "merge" }, views.views[1]] };
    serve(route("/api/views", withAction), ...base, search, route("/api/statuses", { statuses: {} }), jobs().handler);
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Select octo-org/tool#2" }));
    fireEvent.click(screen.getByRole("button", { name: "Merge" }));
    const dialog = await screen.findByRole("dialog", { name: "Merge" });
    expect(await within(dialog).findByText(/were not read yet/)).toBeTruthy();
    expect(sent.some((s) => s.path === "/api/bulk/plan")).toBe(false);
  });

  it("adds a label after asking which", async () => {
    serve(...base, search, statuses, (u, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      if (u.pathname === "/api/bulk/plan") return [200, { items: body.items.map((it: object) => ({ ...it, steps: [{ name: "addLabel", state: "pending" }], state: "pending" })) }];
      if (u.pathname === "/api/bulk") return [200, { id: "j-2", op: "addLabel", state: "running", startedAt: "2030-01-03T00:00:00Z", items: body.items }];
      if (u.pathname === "/api/bulk/j-2") return [200, { id: "j-2", op: "addLabel", state: "done", startedAt: "2030-01-03T00:00:00Z", items: [] }];
      return undefined;
    });
    show("/views/review-requested");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Select octo-org/tool#2" }));
    fireEvent.change(screen.getByRole("combobox", { name: "More actions" }), { target: { value: "addLabel" } });
    const dialog = await screen.findByRole("dialog", { name: "Add label" });
    expect((within(dialog).getByRole("button", { name: "Review" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(within(dialog).getByRole("combobox", { name: "Label" }), { target: { value: "triage" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Review" }));
    fireEvent.click(await within(dialog).findByRole("button", { name: "Add label 1" }));
    await vi.waitFor(() => expect(sent.at(-1)?.path).toBe("/api/bulk"));
    expect(sent.at(-1)?.body).toMatchObject({ op: "addLabel", label: "triage", items: [{ number: 2, id: "PR_2" }] });
  });
});
