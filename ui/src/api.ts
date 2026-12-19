// The API of the gh-site server. Its types come from the Go code
// (internal/server/api.go) through tygo, in src/gen: write one here by hand
// only when tygo cannot say it.
import type {
  Error as APIError,
  Event,
  RateLimit,
  SearchResult,
  Session,
  Statuses,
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
  const res = await fetch(path, { headers: { Accept: "application/json" } });
  if (!res.ok) {
    let body: APIError;
    try {
      body = (await res.json()) as APIError;
    } catch {
      body = { error: `${res.status} ${res.statusText}` };
    }
    throw new APIFailure(res.status, body);
  }
  return (await res.json()) as T;
}

export type SearchParams = { q: string; scope: string; limit: number; page: number };

export const api = {
  session: () => get<Session>("/api/session"),
  viewer: () => get<Viewer>("/api/viewer"),
  rateLimit: () => get<RateLimit>("/api/ratelimit"),
  views: () => get<Views>("/api/views"),
  search: (p: SearchParams) => {
    const qs = new URLSearchParams({ q: p.q, scope: p.scope, limit: String(p.limit), page: String(p.page) });
    return get<SearchResult>(`/api/search?${qs}`);
  },
  statuses: (ids: string[]) => get<Statuses>(`/api/statuses?ids=${encodeURIComponent(ids.join(","))}`),
};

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
