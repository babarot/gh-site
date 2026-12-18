import { act, render, screen } from "@testing-library/react";
import { App } from "./App";

type Routes = Record<string, [number, unknown]>;

function serve(routes: Routes) {
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const [status, body] = routes[String(input)] ?? [404, { error: "no route" }];
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  });
}

// FakeEventSource stands in for the browser's, so a test sends the events.
class FakeEventSource {
  static last: FakeEventSource | null = null;
  onmessage: ((m: { data: string }) => void) | null = null;
  onopen: (() => void) | null = null;
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.last = this;
  }
  close() {
    this.closed = true;
  }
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

beforeEach(() => {
  FakeEventSource.last = null;
  vi.stubGlobal("EventSource", FakeEventSource);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("App", () => {
  it("shows who is logged in and the points left, kept up to date by the events", async () => {
    serve({
      "/api/session": [200, { version: "1.2.3" }],
      "/api/viewer": [200, { login: "octocat", name: "The Octocat" }],
      "/api/ratelimit": [200, limit(4321)],
    });
    render(<App />);
    expect(await screen.findByText("@octocat")).toBeTruthy();
    expect(FakeEventSource.last?.url).toBe("/api/events");
    await act(async () => FakeEventSource.last?.onopen?.());
    expect(await screen.findByText("4,321 pts")).toBeTruthy();
    await act(async () => FakeEventSource.last?.emit({ type: "ratelimit", rateLimit: limit(420, "420 graphql points left") }));
    expect(screen.getByText("420 pts").className).toContain("low");
    expect(screen.getByRole("status").textContent).toContain("420 graphql points left");
  });

  it("says when GitHub asked to wait", async () => {
    serve({
      "/api/session": [200, { version: "1.2.3" }],
      "/api/viewer": [200, { login: "octocat", name: "" }],
      "/api/ratelimit": [200, { ...limit(4000), rest: { known: true, limit: 5000, remaining: 10, pausedUntil: "2030-01-01T00:00:00Z" } }],
    });
    render(<App />);
    await screen.findByText("@octocat");
    await act(async () => FakeEventSource.last?.onopen?.());
    expect((await screen.findByRole("status")).textContent).toContain("GitHub asked to wait");
  });

  it("says when GitHub cannot be read", async () => {
    serve({
      "/api/session": [200, { version: "1.2.3" }],
      "/api/viewer": [502, { error: "gh is not logged in; run gh auth login" }],
    });
    render(<App />);
    expect((await screen.findByRole("alert")).textContent).toContain("gh is not logged in");
  });

  it("tells the user to open the URL gh site prints without a session", async () => {
    serve({ "/api/session": [401, { error: "no session", unauthorized: true }] });
    render(<App />);
    expect((await screen.findByRole("alert")).textContent).toContain("Open the URL that gh site prints");
    expect(FakeEventSource.last).toBeNull();
  });
});
