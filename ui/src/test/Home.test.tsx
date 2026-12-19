import { act, fireEvent, screen, within } from "@testing-library/react";
import { Handler, calls, sent, serve, route, FakeEventSource, row, search, base, show, searches, favorites } from "./app";

const card = (repo: string, n: number) => ({
  repo,
  found: true,
  issues: 4,
  prs: 2,
  items: Array.from({ length: n }, (_, i) => ({ ...row(i + 1).item, id: `${repo}#${i + 1}`, repo, title: `${repo} change ${i + 1}` })),
  fetchedAt: "2030-01-03T00:00:00Z",
});


const home = (repos: string[]): Handler => (u) =>
  u.pathname === "/api/home" ? [200, { cards: repos.map((r) => card(r, 3)), items: 3, refreshing: false }] : undefined;

describe("Home", () => {
  it("shows a card for each favorite, in order, and changes the order", async () => {
    serve(...base, home(["octo-org/tool", "octocat/hello"]), favorites(["octo-org/tool", "octocat/hello"]));
    show("/");
    const cards = await screen.findAllByRole("region");
    expect(cards.map((c) => c.getAttribute("aria-label"))).toEqual(["octo-org/tool", "octocat/hello"]);
    expect(within(cards[0]).getByText("octo-org/tool change 3")).toBeTruthy();
    expect(within(cards[0]).getByText("4 issues")).toBeTruthy();
    expect(within(cards[0]).getByText("Show 3 more")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.click(screen.getByRole("button", { name: "Move octo-org/tool down" }));
    await vi.waitFor(() => expect(sent).toContainEqual({ method: "PUT", path: "/api/favorites", body: { order: ["octocat/hello", "octo-org/tool"] } }));
    fireEvent.click(screen.getByRole("button", { name: "Remove octocat/hello" }));
    await vi.waitFor(() => expect(sent.at(-1)).toEqual({ method: "DELETE", path: "/api/favorites?repo=octocat%2Fhello", body: undefined }));
  });

  it("says how many are new on a card, and marks them read", async () => {
    let unread = true;
    const inbox: Handler = (u, init) => {
      if (u.pathname !== "/api/inbox") return undefined;
      if (init?.method === "POST") unread = false;
      const n = { id: "9", reason: "mention", unread, updatedAt: "2030-01-02T00:00:00Z", repo: "octo-org/tool", kind: "PullRequest", number: 2, title: "x" };
      return [200, { notifications: [n], more: false, fetchedAt: "2030-01-03T00:00:00Z", readOnOpen: true }];
    };
    serve(...base, home(["octo-org/tool", "octocat/hello"]), favorites(["octo-org/tool", "octocat/hello"]), inbox);
    show("/");
    const cards = await screen.findAllByRole("region");
    expect(await within(cards[0]).findByText("1 new")).toBeTruthy();
    expect(within(cards[0]).getByText("octo-org/tool change 2").closest("a")?.querySelector(".unread-dot")).toBeTruthy();
    expect(within(cards[1]).queryByText(/new$/)).toBeNull();
    fireEvent.click(within(cards[0]).getByRole("button", { name: "Mark octo-org/tool read" }));
    await vi.waitFor(() => expect(within(cards[0]).queryByText("1 new")).toBeNull());
    expect(sent.at(-1)).toEqual({ method: "POST", path: "/api/inbox", body: { op: "read", ids: ["9"] } });
  });

  it("marks what is new on every card read at once, and shows the checks of the pull requests", async () => {
    const read = new Set<string>();
    const n = (id: string, repo: string) => ({ id, reason: "mention", unread: !read.has(id), updatedAt: "2030-01-02T00:00:00Z", repo, kind: "PullRequest", number: 1, title: "x" });
    const inbox: Handler = (u, init) => {
      if (u.pathname !== "/api/inbox") return undefined;
      if (init?.method === "POST") (JSON.parse(String(init.body)) as { ids: string[] }).ids.forEach((i) => read.add(i));
      return [200, { notifications: [n("1", "octo-org/tool"), n("2", "octocat/hello"), n("3", "octo-org/web")], more: false, fetchedAt: "2030-01-03T00:00:00Z", readOnOpen: true }];
    };
    const statuses = route("/api/statuses", { statuses: { "octo-org/tool#1": { checks: "SUCCESS", review: "", mergeable: "MERGEABLE", headOid: "" } } });
    serve(...base, home(["octo-org/tool", "octocat/hello"]), favorites(["octo-org/tool", "octocat/hello"]), inbox, statuses);
    show("/");
    const cards = await screen.findAllByRole("region");
    expect(await within(cards[0]).findByLabelText("Checks passed")).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: "Mark all as read" }));
    // only the threads of the cards shown
    await vi.waitFor(() => expect(sent.at(-1)).toEqual({ method: "POST", path: "/api/inbox", body: { op: "read", ids: ["1", "2"] } }));
    await vi.waitFor(() => expect(screen.queryByRole("button", { name: "Mark all as read" })).toBeNull());
  });

  it("hides the cards outside the scope, and says how many", async () => {
    serve(...base, home(["octo-org/tool", "octocat/hello"]), favorites(["octo-org/tool", "octocat/hello"]));
    show("/?scope=org:octo-org");
    expect(await screen.findByText(/1 favorite is outside the scope octo-org/)).toBeTruthy();
    expect(screen.getAllByRole("region").map((c) => c.getAttribute("aria-label"))).toEqual(["octo-org/tool"]);
  });

  it("reads the cards again when the server says they changed", async () => {
    serve(...base, home(["octo-org/tool"]), favorites(["octo-org/tool"]));
    show("/");
    await screen.findAllByRole("region");
    const before = calls.filter((u) => u.pathname === "/api/home").length;
    await act(async () => FakeEventSource.last?.emit({ type: "home" }));
    expect(calls.filter((u) => u.pathname === "/api/home").length).toBe(before + 1);
  });

  it("offers to add a repository when there is no favorite", async () => {
    serve(...base, home([]), favorites([]));
    show("/");
    expect(await screen.findByText("No favorite repositories yet")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Add a repository" }).getAttribute("href")).toBe("/repos");
  });
});

describe("Repositories", () => {
  const repos: Handler = (u) => {
    if (u.pathname !== "/api/repos") return undefined;
    const q = u.searchParams.get("q");
    const r = (name: string) => ({ name, description: "", private: false, archived: false });
    return [
      200,
      {
        favorites: [r("octo-org/tool")],
        recent: [r("octocat/hello")],
        active: [],
        matches: q ? [r(`octo-org/${q}`)] : [],
        held: 3,
        reading: true,
        done: 100,
        total: 250,
      },
    ];
  };

  it("finds one by name and adds it to Home", async () => {
    serve(...base, repos, favorites(["octo-org/tool"]));
    show("/repos");
    expect(await screen.findByText("Reading your repositories: 100 of 250.", { exact: false })).toBeTruthy();
    expect(screen.getByText("octocat/hello")).toBeTruthy();
    fireEvent.change(screen.getByRole("searchbox", { name: "Find a repository" }), { target: { value: "web" } });
    const found = await screen.findByText("octo-org/web");
    fireEvent.click(within(found.closest("li")!).getByRole("button", { name: /Add to Home/ }));
    await vi.waitFor(() => expect(sent.at(-1)).toEqual({ method: "POST", path: "/api/favorites", body: { repo: "octo-org/web" } }));
    expect(await within(found.closest("li")!).findByRole("button", { name: /On Home/ })).toBeTruthy();
  });

  it("opens a repository on its pull requests, and notes it opened", async () => {
    serve(...base, search, favorites([]));
    show("/github.com/octo-org/tool");
    await screen.findByText("Change 1");
    expect(sent).toContainEqual({ method: "POST", path: "/api/opened", body: { repo: "octo-org/tool" } });
    const qs = searches().map((u) => [u.searchParams.get("q"), u.searchParams.get("scope")]);
    expect(qs).toContainEqual(["is:open is:pr repo:octo-org/tool", "all"]);
    expect(qs).toContainEqual(["is:open is:issue repo:octo-org/tool", "all"]);
    expect(screen.getByRole("link", { name: /Pull requests/ }).getAttribute("aria-current")).toBe("page");
  });
});
