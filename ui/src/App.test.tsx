import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App } from "./App";

// The repositories and people here are made up.
type Handler = (url: URL, init?: RequestInit) => [number, unknown] | undefined;

let calls: URL[] = [];
let sent: { method: string; path: string; body: unknown }[] = [];

function serve(...handlers: Handler[]) {
  calls = [];
  sent = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    calls.push(url);
    const method = init?.method ?? "GET";
    if (method !== "GET") sent.push({ method, path: url.pathname + url.search, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    for (const h of handlers) {
      const r = h(url, init);
      if (r && r[0] === 204) return new Response(null, { status: 204 });
      if (r && typeof r[1] === "string") return new Response(r[1], { status: r[0], headers: { "Content-Type": "text/event-stream" } });
      if (r) return new Response(JSON.stringify(r[1]), { status: r[0], headers: { "Content-Type": "application/json" } });
    }
    return new Response(JSON.stringify({ error: "no route" }), { status: 404 });
  });
}

const route =
  (path: string, body: unknown, status = 200): Handler =>
  (u) =>
    u.pathname === path ? [status, body] : undefined;

// FakeEventSource stands in for the browser's, so a test sends the events.
class FakeEventSource {
  static last: FakeEventSource | null = null;
  onmessage: ((m: { data: string }) => void) | null = null;
  onopen: (() => void) | null = null;
  constructor(readonly url: string) {
    FakeEventSource.last = this;
  }
  close() {}
  emit(e: unknown) {
    this.onmessage?.({ data: JSON.stringify(e) });
  }
}

const limit = (remaining: number, held = "") => ({
  graphql: { known: true, limit: 5000, remaining, resetAt: "2030-01-01T00:00:00Z", held },
  rest: { known: false, limit: 0, remaining: 0 },
  spent: 3,
  budget: 1000,
});

const views = {
  views: [
    { id: "review-requested", section: "pulls", name: "Review requests", query: "is:open is:pr review-requested:@me", limit: 100 },
    { id: "issues-assigned", section: "issues", name: "Assigned", query: "is:open is:issue assignee:@me", limit: 100 },
  ],
};

const row = (n: number, page = 1, stale = false) => ({
  item: {
    id: `PR_${n}`,
    repo: "octo-org/tool",
    number: n,
    pr: true,
    state: "OPEN",
    draft: false,
    title: `Change ${n}`,
    author: "hubot",
    labels: [{ name: "bug", color: "d73a4a" }],
    assignees: [],
    comments: 2,
    createdAt: "2030-01-01T00:00:00Z",
    updatedAt: "2030-01-02T00:00:00Z",
  },
  page,
  stale,
});

const search: Handler = (u) => {
  if (u.pathname !== "/api/search") return undefined;
  const q = u.searchParams.get("q")!,
    scope = u.searchParams.get("scope")!;
  const query = scope === "org:octo-org" ? `${q} org:octo-org` : q;
  return [200, { query, scoped: scope !== "all", rows: [row(1), row(2)], total: 2, more: false, fetchedAt: "2030-01-03T00:00:00Z", refreshing: false }];
};

const base = [
  route("/api/session", { version: "1.2.3" }),
  route("/api/viewer", { login: "octocat", name: "The Octocat", orgs: ["octo-org"] }),
  route("/api/ratelimit", limit(4321)),
  route("/api/views", views),
];

function show(path = "/views/review-requested") {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  return render(
    <QueryClientProvider client={queries}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const searches = () => calls.filter((u) => u.pathname === "/api/search");

// media are the media queries that match: none, unless a test says, so a
// list is the plain one
let media = new Set<string>();
const matchMedia = (query: string) => ({
  matches: media.has(query),
  media: query,
  addEventListener: () => {},
  removeEventListener: () => {},
});

beforeEach(() => {
  FakeEventSource.last = null;
  localStorage.clear();
  media = new Set();
  vi.stubGlobal("EventSource", FakeEventSource);
  vi.stubGlobal("matchMedia", matchMedia);
});

// fetch stays mocked after a test: a request a page sends as it closes
// would otherwise go out.
afterEach(() => {
  vi.unstubAllGlobals();
});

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

const card = (repo: string, n: number) => ({
  repo,
  found: true,
  issues: 4,
  prs: 2,
  items: Array.from({ length: n }, (_, i) => ({ ...row(i + 1).item, id: `${repo}#${i + 1}`, repo, title: `${repo} change ${i + 1}` })),
  fetchedAt: "2030-01-03T00:00:00Z",
});

// favorites is a made-up state.db: the favorites, changed as asked.
function favorites(start: string[]): Handler {
  let favs = [...start];
  return (u, init) => {
    if (u.pathname === "/api/opened") return [204, null];
    if (u.pathname !== "/api/favorites") return undefined;
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    if (method === "POST") favs = [...favs, body.repo];
    if (method === "DELETE") favs = favs.filter((f) => f !== u.searchParams.get("repo"));
    if (method === "PUT") favs = body.order;
    return [200, { favorites: favs }];
  };
}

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
