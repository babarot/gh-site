import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App } from "./App";

// The repositories and people here are made up.
type Handler = (url: URL) => [number, unknown] | undefined;

let calls: URL[] = [];

function serve(...handlers: Handler[]) {
  calls = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = new URL(String(input), "http://localhost");
    calls.push(url);
    for (const h of handlers) {
      const r = h(url);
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

function show(path = "/") {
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

beforeEach(() => {
  FakeEventSource.last = null;
  localStorage.clear();
  vi.stubGlobal("EventSource", FakeEventSource);
});

// fetch stays mocked after a test: a request a page sends as it closes
// would otherwise go out.
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("App", () => {
  it("opens the first view, with who is logged in and the points left", async () => {
    serve(...base, search);
    show();
    expect(await screen.findByText("Change 1")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Review requests" })).toBeTruthy();
    expect(screen.getByText("@octocat", { selector: ".login" })).toBeTruthy();
    expect(screen.getByText("4,321 pts")).toBeTruthy();
    expect(screen.getByText("octo-org/tool#1 · hubot · updated", { exact: false })).toBeTruthy();
    const s = searches()[0].searchParams;
    expect([s.get("q"), s.get("scope"), s.get("limit"), s.get("page")]).toEqual(["is:open is:pr review-requested:@me", "all", "100", "1"]);
    // the title opens the pull request on GitHub
    expect(screen.getByText("Change 1").closest("a")?.getAttribute("href")).toBe("https://github.com/octo-org/tool/pull/1");
  });

  it("narrows the list to the scope chosen, and keeps it for the next view", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    fireEvent.change(screen.getByLabelText("Scope"), { target: { value: "org:octo-org" } });
    await screen.findByText(/read just now/);
    expect(searches().at(-1)?.searchParams.get("scope")).toBe("org:octo-org");
    fireEvent.click(screen.getByRole("link", { name: /Assigned/ }));
    await screen.findByRole("heading", { name: "Assigned" });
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

describe("a list opened again", () => {
  it("asks the server again, which decides whether to read GitHub", async () => {
    serve(...base, search);
    show();
    await screen.findByText("Change 1");
    fireEvent.click(screen.getByRole("link", { name: /Assigned/ }));
    await screen.findByRole("heading", { name: "Assigned" });
    const before = searches().length;
    fireEvent.click(screen.getByRole("link", { name: /Review requests/ }));
    await screen.findByRole("heading", { name: "Review requests" });
    await vi.waitFor(() => expect(searches().length).toBe(before + 1));
    expect(searches().at(-1)?.searchParams.get("q")).toBe("is:open is:pr review-requested:@me");
  });
});
