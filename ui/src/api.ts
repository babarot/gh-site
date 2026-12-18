// The API of the gh-site server. Its types come from the Go code
// (internal/server/api.go) through tygo, in src/gen: write one here by hand
// only when tygo cannot say it.
import type { Error as APIError, Session } from "./gen/server";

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

export const api = {
  session: () => get<Session>("/api/session"),
};
