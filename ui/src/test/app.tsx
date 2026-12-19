import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App } from "../App";

// What the tests of the whole app share: a fake server behind fetch, a fake
// EventSource the tests send events through, the media queries that match,
// and the app drawn at a path. Each test file imports what it uses; the
// hooks below run around each test of every file that imports this.

// The repositories and people here are made up.
export type Handler = (url: URL, init?: RequestInit) => [number, unknown] | undefined;

export let calls: URL[] = [];
export let sent: { method: string; path: string; body: unknown }[] = [];

export function serve(...handlers: Handler[]) {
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

export const route =
  (path: string, body: unknown, status = 200): Handler =>
  (u) =>
    u.pathname === path ? [status, body] : undefined;

// FakeEventSource stands in for the browser's, so a test sends the events.
export class FakeEventSource {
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

export const limit = (remaining: number, held = "") => ({
  graphql: { known: true, limit: 5000, remaining, resetAt: "2030-01-01T00:00:00Z", held },
  rest: { known: false, limit: 0, remaining: 0 },
  spent: 3,
  budget: 1000,
});

export const views = {
  views: [
    { id: "review-requested", section: "pulls", name: "Review requests", query: "is:open is:pr review-requested:@me", limit: 100 },
    { id: "issues-assigned", section: "issues", name: "Assigned", query: "is:open is:issue assignee:@me", limit: 100 },
  ],
};

export const row = (n: number, page = 1, stale = false) => ({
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

export const search: Handler = (u) => {
  if (u.pathname !== "/api/search") return undefined;
  const q = u.searchParams.get("q")!,
    scope = u.searchParams.get("scope")!;
  const query = scope === "org:octo-org" ? `${q} org:octo-org` : q;
  return [200, { query, scoped: scope !== "all", rows: [row(1), row(2)], total: 2, more: false, fetchedAt: "2030-01-03T00:00:00Z", refreshing: false }];
};

export const base = [
  route("/api/session", { version: "1.2.3" }),
  route("/api/viewer", { login: "octocat", name: "The Octocat", orgs: ["octo-org"] }),
  route("/api/ratelimit", limit(4321)),
  route("/api/views", views),
];

export function show(path = "/views/review-requested") {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  return render(
    <QueryClientProvider client={queries}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

export const searches = () => calls.filter((u) => u.pathname === "/api/search");

// media are the media queries that match: none, unless a test says, so a
// list is the plain one
export let media = new Set<string>();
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

// favorites is a made-up state.db: the favorites, changed as asked.
export function favorites(start: string[]): Handler {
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
