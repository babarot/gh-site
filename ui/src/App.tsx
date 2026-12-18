import { useEffect, useState } from "react";
import { api, APIFailure } from "./api";
import type { Session } from "./gen/server";

type State =
  | { kind: "loading" }
  | { kind: "ready"; session: Session }
  | { kind: "unauthorized" }
  | { kind: "failed"; message: string };

export function App() {
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    let live = true;
    api.session().then(
      (session) => live && setState({ kind: "ready", session }),
      (err: unknown) => {
        if (!live) return;
        if (err instanceof APIFailure && err.unauthorized) setState({ kind: "unauthorized" });
        else setState({ kind: "failed", message: err instanceof Error ? err.message : String(err) });
      },
    );
    return () => {
      live = false;
    };
  }, []);

  return (
    <main className="shell">
      <h1>gh-site</h1>
      {state.kind === "loading" && <p className="muted">Loading…</p>}
      {state.kind === "ready" && <p className="muted">Version {state.session.version}</p>}
      {state.kind === "unauthorized" && (
        <p role="alert">This page has no session. Open the URL that <code>gh site</code> prints.</p>
      )}
      {state.kind === "failed" && <p role="alert">Could not reach gh-site: {state.message}</p>}
    </main>
  );
}
