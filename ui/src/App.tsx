import { useEffect, useState } from "react";
import { api, APIFailure, subscribe } from "./api";
import type { RateLimit, Viewer } from "./gen/server";
import { RateLimitBadge, RateLimitNotice } from "./RateLimitBadge";

type State =
  | { kind: "loading" }
  | { kind: "ready"; version: string }
  | { kind: "unauthorized" }
  | { kind: "failed"; message: string };

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function App() {
  const [state, setState] = useState<State>({ kind: "loading" });
  const [viewer, setViewer] = useState<Viewer | null>(null);
  const [viewerError, setViewerError] = useState<string | null>(null);
  const [limit, setLimit] = useState<RateLimit | null>(null);

  useEffect(() => {
    let live = true;
    api.session().then(
      (s) => live && setState({ kind: "ready", version: s.version }),
      (err: unknown) => {
        if (!live) return;
        if (err instanceof APIFailure && err.unauthorized) setState({ kind: "unauthorized" });
        else setState({ kind: "failed", message: message(err) });
      },
    );
    return () => {
      live = false;
    };
  }, []);

  const ready = state.kind === "ready";
  useEffect(() => {
    if (!ready) return;
    let live = true;
    const loadViewer = () =>
      api.viewer().then(
        (v) => {
          if (!live) return;
          setViewer(v);
          setViewerError(null);
        },
        (err: unknown) => live && setViewerError(message(err)),
      );
    const loadLimit = () => api.rateLimit().then((l) => live && setLimit(l), () => {});
    loadViewer();
    const stop = subscribe(
      (e) => {
        if (e.type === "ratelimit" && e.rateLimit) setLimit(e.rateLimit);
        if (e.type === "viewer") loadViewer();
      },
      // what changed while the stream was down is read again
      loadLimit,
    );
    return () => {
      live = false;
      stop();
    };
  }, [ready]);

  return (
    <>
      <header className="bar">
        <strong>gh-site</strong>
        <span className="spacer" />
        {viewer && <span className="login">@{viewer.login}</span>}
        <RateLimitBadge limit={limit} />
      </header>
      <main className="shell">
        <RateLimitNotice limit={limit} />
        {state.kind === "loading" && <p className="muted">Loading…</p>}
        {state.kind === "ready" && <p className="muted">Version {state.version}</p>}
        {viewerError && <p role="alert">Could not read GitHub: {viewerError}</p>}
        {state.kind === "unauthorized" && (
          <p role="alert">This page has no session. Open the URL that <code>gh site</code> prints.</p>
        )}
        {state.kind === "failed" && <p role="alert">Could not reach gh-site: {state.message}</p>}
      </main>
    </>
  );
}
