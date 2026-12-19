import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, sent, serve, route, FakeEventSource, limit, row, search, base, show, searches } from "./app";

describe("App", () => {
  it("opens a view, with who is logged in and the points left", async () => {
    serve(...base, search);
    show();
    expect(await screen.findByText("Change 1")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "PRs · Review requests" })).toBeTruthy();
    expect(screen.getByText("@octocat", { selector: ".login" })).toBeTruthy();
    expect(screen.getByText("4,321 pts")).toBeTruthy();
    expect(screen.getByText("Change 1").closest("li")?.querySelector(".irow-meta")?.textContent).toMatch(/^octo-org\/tool#1 · opened .+ by hubot/);
    const s = searches()[0].searchParams;
    expect([s.get("q"), s.get("scope"), s.get("limit"), s.get("page")]).toEqual(["is:open is:pr review-requested:@me", "all", "100", "1"]);
    // the title opens the pull request in gh-site
    expect(screen.getByText("Change 1").closest("a")?.getAttribute("href")).toBe("/github.com/octo-org/tool/pull/1");
  });

  it("narrows the list to the scope chosen, and keeps it for the next view", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    fireEvent.change(screen.getByLabelText("Scope"), { target: { value: "org:octo-org" } });
    await screen.findByText(/read just now/);
    expect(searches().at(-1)?.searchParams.get("scope")).toBe("org:octo-org");
    fireEvent.click(screen.getByRole("link", { name: /Assigned/ }));
    await screen.findByRole("heading", { name: "Issues · Assigned" });
    expect(searches().at(-1)?.searchParams.get("q")).toBe("is:open is:issue assignee:@me");
    expect(searches().at(-1)?.searchParams.get("scope")).toBe("org:octo-org");
  });

  it("reads the list again when the server says it changed", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    const before = searches().length;
    await act(async () => FakeEventSource.last?.emit({ type: "list", list: "something else" }));
    expect(searches().length).toBe(before);
    await act(async () => FakeEventSource.last?.emit({ type: "list", list: "is:open is:pr review-requested:@me" }));
    expect(searches().length).toBe(before + 1);
  });

  it("reads the next page, and shows rows not confirmed dim", async () => {
    serve(...base, (u) => {
      if (u.pathname !== "/api/search") return undefined;
      const page = Number(u.searchParams.get("page"));
      const rows = page === 1 ? [row(1), row(2, 2, true)] : [row(1), row(2, 2), row(3, 3)];
      return [200, { query: "q", scoped: false, rows, total: 40, more: page === 1, fetchedAt: "2030-01-03T00:00:00Z", refreshing: false }];
    });
    show("/views/review-requested");
    await screen.findByText("Change 1");
    expect(screen.getByText("Change 2").closest("li")?.className).toContain("stale");
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  });

  it("offers more when there is a next page", async () => {
    serve(...base, (u) => {
      if (u.pathname !== "/api/search") return undefined;
      const page = Number(u.searchParams.get("page"));
      const rows = page === 1 ? [row(1)] : [row(1), row(2, 2)];
      return [200, { query: "q", scoped: false, rows, total: 40, more: page === 1, fetchedAt: "2030-01-03T00:00:00Z", refreshing: false }];
    });
    show("/views/review-requested");
    await screen.findByText("Change 1");
    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    expect(await screen.findByText("Change 2")).toBeTruthy();
    expect(searches().at(-1)?.searchParams.get("page")).toBe("2");
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  });

  it("searches from the header", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    const box = screen.getByRole("searchbox", { name: "Search issues and pull requests" });
    fireEvent.change(box, { target: { value: "is:open label:bug" } });
    fireEvent.submit(box.closest("form")!);
    expect(await screen.findByRole("heading", { name: "Search" })).toBeTruthy();
    expect(searches().at(-1)?.searchParams.get("q")).toBe("is:open label:bug");
  });

  it("opens the header's search from its button on a phone, and closes it", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    const open = screen.getByRole("button", { name: "Open search" });
    const box = screen.getByRole("searchbox", { name: "Search issues and pull requests" });
    fireEvent.click(open);
    expect(open.getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement).toBe(box);
    fireEvent.change(box, { target: { value: "draft" } });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(open.getAttribute("aria-expanded")).toBe("false");
    expect((box as HTMLInputElement).value).toBe("");
    // a search made closes it too
    fireEvent.click(open);
    fireEvent.change(box, { target: { value: "is:open" } });
    fireEvent.submit(box.closest("form")!);
    expect(await screen.findByRole("heading", { name: "Search" })).toBeTruthy();
    expect(open.getAttribute("aria-expanded")).toBe("false");
  });

  it("tells in the bell what gh-site does in the background, and marks what ended as seen", async () => {
    const item = (n: number, state: string) => ({ repo: "octo-org/tool", number: n, pr: true, steps: [], state });
    let seen = false;
    const jobs: Handler = (u, init) => {
      if (u.pathname === "/api/bulk/seen" && init?.method === "POST") return (seen = true), [204, null];
      if (u.pathname !== "/api/bulk") return undefined;
      return [
        200,
        {
          jobs: [
            { id: "j-2", op: "approveMerge", items: [item(1, "done"), item(2, "waiting")], state: "running", startedAt: "2030-01-02T00:00:00Z", seen: false },
            { id: "j-1", op: "addLabel", items: [item(3, "done"), item(4, "failed")], state: "done", startedAt: "2030-01-01T00:00:00Z", endedAt: "2030-01-01T00:01:00Z", seen },
          ],
        },
      ];
    };
    serve(...base, search, jobs, route("/api/bulk/j-1", { id: "j-1", op: "addLabel", items: [item(3, "done"), item(4, "failed")], state: "done", startedAt: "2030-01-01T00:00:00Z", seen: true }));
    show();
    const bell = await screen.findByRole("button", { name: "gh-site activity, 2 new" });
    fireEvent.click(bell);
    const pop = await screen.findByRole("dialog", { name: "gh-site activity" });
    expect(within(pop).getByText("1 of 2 done")).toBeTruthy();
    expect(within(pop).getByText("1 of 2 failed")).toBeTruthy();
    await vi.waitFor(() => expect(sent).toContainEqual({ method: "POST", path: "/api/bulk/seen", body: undefined }));
    // what ended is no longer new; what runs still counts
    expect(await screen.findByRole("button", { name: "gh-site activity, 1 new" })).toBeTruthy();
    fireEvent.click(within(pop).getByText("Add label"));
    expect(await screen.findByText("Finished: 1 done, 1 failed")).toBeTruthy();
  });

  it("counts each view in the sidebar, in the scope", async () => {
    serve(...base, search, (u) => (u.pathname === "/api/counts" ? [200, { counts: { "review-requested": u.searchParams.get("scope") === "org:octo-org" ? 3 : 1234 } }] : undefined));
    show();
    expect((await screen.findByLabelText("1234 in Review requests")).textContent).toBe("1,234");
  });

  it("says when the list cannot be read", async () => {
    serve(...base, route("/api/search", { error: "search: the query is not valid" }, 502));
    show();
    expect((await screen.findByRole("alert")).textContent).toContain("the query is not valid");
  });

  it("says when GitHub asked to wait", async () => {
    serve(
      ...base.filter((h) => h(new URL("http://localhost/api/ratelimit")) === undefined),
      route("/api/ratelimit", { ...limit(4000), rest: { known: true, limit: 5000, remaining: 10, pausedUntil: "2030-01-01T00:00:00Z" } }),
      search,
    );
    show();
    expect((await screen.findByRole("status")).textContent).toContain("GitHub asked to wait");
  });

  it("shows the points from the events", async () => {
    serve(...base, search);
    show();
    await screen.findByText("4,321 pts");
    await act(async () => FakeEventSource.last?.emit({ type: "ratelimit", rateLimit: limit(420, "420 graphql points left") }));
    expect((await screen.findByText("420 pts")).className).toContain("low");
    expect(within(screen.getByRole("status")).getByText(/420 graphql points left/)).toBeTruthy();
  });

  it("tells the user to open the URL gh site prints without a session", async () => {
    serve(route("/api/session", { error: "no session", unauthorized: true }, 401));
    show();
    expect((await screen.findByRole("alert")).textContent).toContain("Open the URL that gh site prints");
    expect(FakeEventSource.last).toBeNull();
  });
});

describe("About", () => {
  it("opens from the gear with the version and the config file, which it only shows", async () => {
    serve(
      ...base,
      search,
      route("/api/about", {
        version: "1.2.3 (abc1234)",
        started: "2030-01-01T00:00:00Z",
        config: { path: "/home/octocat/.config/gh-site/config.toml", found: true, text: "port = 7745\n" },
        log: "/home/octocat/.local/state/gh-site/logs/gh-site.log",
        state: "/home/octocat/.local/state/gh-site",
        cache: "/home/octocat/.cache/gh-site",
      }),
    );
    show();
    await screen.findByText("Change 1");
    // the version is no longer at the foot of every page
    expect(screen.queryByText("gh-site 1.2.3")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "About gh-site" }));
    const pane = await screen.findByRole("dialog", { name: "About gh-site" });
    expect(await within(pane).findByText("1.2.3 (abc1234)")).toBeTruthy();
    expect(within(pane).getByText("port = 7745", { exact: false })).toBeTruthy();
    expect(within(pane).queryByRole("textbox")).toBeNull();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "About gh-site" })).toBeNull();
  });
});

describe("a list opened again", () => {
  it("asks the server again, which decides whether to read GitHub", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    fireEvent.click(screen.getByRole("link", { name: /Assigned/ }));
    await screen.findByRole("heading", { name: "Issues · Assigned" });
    const before = searches().length;
    fireEvent.click(screen.getByRole("link", { name: /Review requests/ }));
    await screen.findByRole("heading", { name: "PRs · Review requests" });
    await vi.waitFor(() => expect(searches().length).toBe(before + 1));
    expect(searches().at(-1)?.searchParams.get("q")).toBe("is:open is:pr review-requested:@me");
  });
});
