// The API of the gh-site server. Its types come from the Go code
// (internal/server/api.go) through tygo, in src/gen: write one here by hand
// only when tygo cannot say it.
import type {
  About,
  AboutInfo,
  Agents,
  BulkJob,
  BulkJobs,
  BulkPlan,
  BulkRequest,
  Commits,
  Conversation,
  Conversations,
  Counts,
  Diff,
  DiffFile,
  Error as APIError,
  Event,
  Favorites,
  FoundIssues,
  Home,
  Inbox,
  InboxMark,
  Issue,
  IssueWrite,
  Markdown,
  Options,
  Proposals,
  Pull,
  PullWrite,
  RateLimit,
  RepoLevels,
  Repos,
  SearchResult,
  Session,
  Source,
  Statuses,
  Threads,
  Timeline,
  TrustedRepos,
  Turn,
  TurnDelta,
  Viewed,
  ViewedWrite,
  Viewer,
  Views,
} from "./gen/server";

// APIFailure is an answer of the server that is not a success.
export class APIFailure extends Error {
  constructor(
    readonly status: number,
    readonly body: APIError,
  ) {
    super(body.error);
  }

  // unauthorized is true when the page has no session: it was not opened
  // from the URL gh site prints, or that URL's token is no longer current.
  get unauthorized(): boolean {
    return this.status === 401 && !!this.body.unauthorized;
  }
}

async function get<T>(path: string): Promise<T> {
  return send<T>("GET", path);
}

// send asks the server; a body goes as JSON. The browser adds the Origin
// header the server checks on what changes something.
async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: { Accept: "application/json" } };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers = { Accept: "application/json", "Content-Type": "application/json" };
  }
  const res = await fetch(path, init);
  if (!res.ok) {
    let body: APIError;
    try {
      body = (await res.json()) as APIError;
    } catch {
      body = { error: `${res.status} ${res.statusText}` };
    }
    throw new APIFailure(res.status, body);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export type SearchParams = { q: string; scope: string; limit: number; page: number };

export const api = {
  session: () => get<Session>("/api/session"),
  about: () => get<AboutInfo>("/api/about"),
  viewer: () => get<Viewer>("/api/viewer"),
  rateLimit: () => get<RateLimit>("/api/ratelimit"),
  views: () => get<Views>("/api/views"),
  search: (p: SearchParams) => {
    const qs = new URLSearchParams({ q: p.q, scope: p.scope, limit: String(p.limit), page: String(p.page) });
    return get<SearchResult>(`/api/search?${qs}`);
  },
  counts: (scope: string) => get<Counts>(`/api/counts?${new URLSearchParams({ scope })}`),
  countQueries: (scope: string, qs: string[]) => get<Counts>(`/api/counts?${new URLSearchParams([["scope", scope], ...qs.map((q) => ["q", q])])}`),
  statuses: (ids: string[]) => get<Statuses>(`/api/statuses?ids=${encodeURIComponent(ids.join(","))}`),
  home: () => get<Home>("/api/home"),
  repos: (q: string) => get<Repos>(`/api/repos?${new URLSearchParams({ q })}`),
  favorites: () => get<Favorites>("/api/favorites"),
  addFavorite: (repo: string) => send<Favorites>("POST", "/api/favorites", { repo }),
  removeFavorite: (repo: string) => send<Favorites>("DELETE", `/api/favorites?${new URLSearchParams({ repo })}`),
  orderFavorites: (order: string[]) => send<Favorites>("PUT", "/api/favorites", { order }),
  opened: (repo: string) => send<void>("POST", "/api/opened", { repo }),
  // ahead reads what a page may show next: the server holds it when few
  // points are left
  issue: (repo: string, number: number, ahead = false) =>
    get<Issue>(`/api/issue?${new URLSearchParams({ repo, number: String(number), ...(ahead && { ahead: "1" }) })}`),
  timeline: (repo: string, number: number, before: string) =>
    get<Timeline>(`/api/timeline?${new URLSearchParams({ repo, number: String(number), before })}`),
  write: (w: IssueWrite) => send<Issue>("POST", "/api/write", w),
  pullWrite: (w: PullWrite) => send<Pull>("POST", "/api/pull/write", w),
  options: (repo: string, kind: OptionKind, q = "") => get<Options>(`/api/options?${new URLSearchParams({ repo, kind, q })}`),
  find: (repo: string, q: string) => get<FoundIssues>(`/api/find?${new URLSearchParams({ repo, q })}`),
  source: (id: string) => get<Source>(`/api/source?${new URLSearchParams({ id })}`),
  markdown: (repo: string, text: string) => send<Markdown>("POST", "/api/markdown", { repo, text }),
  pull: (repo: string, number: number, ahead = false) =>
    get<Pull>(`/api/pull?${new URLSearchParams({ repo, number: String(number), ...(ahead && { ahead: "1" }) })}`),
  commits: (repo: string, number: number, head: string) =>
    get<Commits>(`/api/commits?${new URLSearchParams({ repo, number: String(number), head })}`),
  viewed: (repo: string, number: number) => get<Viewed>(`/api/viewed?${new URLSearchParams({ repo, number: String(number) })}`),
  setViewed: (w: ViewedWrite) => send<void>("POST", "/api/viewed", w),
  threads: (repo: string, number: number) => get<Threads>(`/api/threads?${new URLSearchParams({ repo, number: String(number) })}`),
  diff: (repo: string, number: number, head: string, ahead = false) =>
    get<Diff>(`/api/diff?${new URLSearchParams({ repo, number: String(number), head, ...(ahead && { ahead: "1" }) })}`),
  inbox: () => get<Inbox>("/api/inbox"),
  markInbox: (m: InboxMark) => send<Inbox>("POST", "/api/inbox", m),
  planBulk: (r: BulkRequest) => send<BulkPlan>("POST", "/api/bulk/plan", r),
  startBulk: (r: BulkRequest) => send<BulkJob>("POST", "/api/bulk", r),
  bulkJob: (id: string) => get<BulkJob>(`/api/bulk/${encodeURIComponent(id)}`),
  bulkJobs: () => get<BulkJobs>("/api/bulk"),
  seeBulk: () => send<void>("POST", "/api/bulk/seen"),
  cancelBulk: (id: string) => send<BulkJob>("DELETE", `/api/bulk/${encodeURIComponent(id)}`),
  proposals: () => get<Proposals>("/api/proposals"),
  agents: () => get<Agents>("/api/agents"),
  conversations: () => get<Conversations>("/api/conversations"),
  conversation: (id: string) => get<Conversation>(`/api/conversations/${encodeURIComponent(id)}`),
  startConversation: (agent: string, repo: string, level?: string) =>
    send<Conversation>("POST", "/api/conversations", level && level !== "restricted" ? { agent, repo, level } : { agent, repo }),
  trusted: () => get<TrustedRepos>("/api/trusted"),
  setTrust: (repo: string, level: string) => send<null>("POST", "/api/trusted", { repo, level }),
  repoLevels: (repo: string) => get<RepoLevels>(`/api/trusted/${repo.split("/").map(encodeURIComponent).join("/")}`),
  // answerToolUse is the user's answer to a tool use the AI asks about
  answerToolUse: (id: string, key: string, allow: boolean) =>
    send<null>("POST", `/api/conversations/${encodeURIComponent(id)}/approvals/${encodeURIComponent(key)}`, { allow }),
  deleteConversation: (id: string) => send<null>("DELETE", `/api/conversations/${encodeURIComponent(id)}`),
  sendPrompt: (id: string, prompt: string, about: About) =>
    send<Turn>("POST", `/api/conversations/${encodeURIComponent(id)}/messages`, { prompt, about }),
  stopConversation: (id: string) => send<null>("POST", `/api/conversations/${encodeURIComponent(id)}/stop`),
  // decideProposal keeps what the user did with the proposal the tool call
  // made: ran it as the job, or dismissed it (no job).
  decideProposal: (id: string, tool: string, job?: string) =>
    send<null>("POST", `/api/conversations/${encodeURIComponent(id)}/proposals/${encodeURIComponent(tool)}`, job ? { job } : {}),
  dismissProposal: (id: string) => send<null>("DELETE", `/api/proposals/${encodeURIComponent(id)}`),
  diffFile: (repo: string, number: number, base: string, head: string, index: number) =>
    get<DiffFile>(`/api/diff/file?${new URLSearchParams({ repo, number: String(number), base, head, index: String(index) })}`),
};

// OptionKind is what /api/options reads: fields are a Project's single
// select fields, the Project's ID given as q.
export type OptionKind = "labels" | "assignees" | "milestones" | "types" | "projects" | "fields" | "reviewers" | "reviewers";

// subscribe calls onEvent with each event the server sends, until the
// returned function is called. The browser connects again by itself when
// the stream drops; onOpen is called each time it has connected.
export function subscribe(onEvent: (e: Event) => void, onOpen?: () => void): () => void {
  const es = new EventSource("/api/events");
  es.onmessage = (m) => {
    try {
      onEvent(JSON.parse(m.data) as Event);
    } catch {
      // a frame this version does not know
    }
  };
  if (onOpen) es.onopen = onOpen;
  return () => es.close();
}

// followTurn calls onDelta with the running turn of the conversation, then
// its changes, until it ends or signal aborts. It resolves when the stream
// ends; with no turn running, at once.
export async function followTurn(id: string, onDelta: (d: TurnDelta) => void, signal: AbortSignal): Promise<void> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(id)}/stream`, { signal, headers: { Accept: "text/event-stream" } });
  if (!res.ok || !res.body) return;
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return;
    buf += value;
    let i;
    while ((i = buf.indexOf("\n\n")) >= 0) {
      const frame = buf.slice(0, i);
      buf = buf.slice(i + 2);
      for (const line of frame.split("\n")) {
        if (!line.startsWith("data: ")) continue;
        try {
          onDelta(JSON.parse(line.slice(6)) as TurnDelta);
        } catch {
          // a frame this version does not know
        }
      }
    }
  }
}
