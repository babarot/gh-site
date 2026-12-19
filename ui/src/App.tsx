import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { Navigate, Route, Routes, useSearchParams } from "react-router";
import { api, APIFailure, subscribe } from "./api";
import type { SearchResult, View } from "./gen/server";
import { Header } from "./Header";
import { ListPage } from "./ListPage";
import { RateLimitNotice } from "./RateLimitBadge";
import { Sidebar } from "./Sidebar";

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// App is the page: once the server says the page has a session, the shell
// with the views; otherwise why not.
export function App() {
  const session = useQuery({ queryKey: ["session"], queryFn: api.session });
  if (session.isPending) return <p className="color-fg-muted p-3">Loading…</p>;
  if (session.isError) {
    const err = session.error;
    return (
      <div className="flash flash-error m-3" role="alert">
        {err instanceof APIFailure && err.unauthorized ? (
          <>
            This page has no session. Open the URL that <code>gh site</code> prints.
          </>
        ) : (
          <>Could not reach gh-site: {message(err)}</>
        )}
      </div>
    );
  }
  return <Shell version={session.data.version} />;
}

function Shell({ version }: { version: string }) {
  const queries = useQueryClient();
  const viewer = useQuery({ queryKey: ["viewer"], queryFn: api.viewer });
  const limit = useQuery({ queryKey: ["ratelimit"], queryFn: api.rateLimit });
  const views = useQuery({ queryKey: ["views"], queryFn: api.views });

  useEffect(
    () =>
      subscribe(
        (e) => {
          if (e.type === "ratelimit" && e.rateLimit) queries.setQueryData(["ratelimit"], e.rateLimit);
          if (e.type === "viewer") void queries.invalidateQueries({ queryKey: ["viewer"] });
          if (e.type === "list")
            void queries.invalidateQueries({
              predicate: (q) => q.queryKey[0] === "list" && (q.state.data as SearchResult | undefined)?.query === e.list,
            });
        },
        // what changed while the stream was down is read again
        () => void queries.invalidateQueries({ predicate: (q) => q.queryKey[0] === "ratelimit" || q.queryKey[0] === "list" }),
      ),
    [queries],
  );

  const vs = views.data?.views ?? [];
  return (
    <>
      <Header viewer={viewer.data ?? null} limit={limit.data ?? null} />
      <div className="wrap">
        <Sidebar views={vs} />
        <main className="content">
          <RateLimitNotice limit={limit.data ?? null} />
          {viewer.isError && (
            <div className="flash flash-error mb-3" role="alert">
              Could not read GitHub: {message(viewer.error)}
            </div>
          )}
          {views.isSuccess && (
            <Routes>
              <Route path="/" element={<Home views={vs} />} />
              <Route path="/views/:id" element={<ListPage views={vs} login={viewer.data?.login} />} />
              <Route path="/search" element={<ListPage views={vs} login={viewer.data?.login} />} />
              <Route path="*" element={<p className="color-fg-muted">gh-site has no page here yet.</p>} />
            </Routes>
          )}
          <footer className="foot color-fg-muted f6">gh-site {version}</footer>
        </main>
      </div>
    </>
  );
}

// Home is the first view until the dashboard comes.
function Home({ views }: { views: View[] }) {
  const [params] = useSearchParams();
  if (views.length === 0) return <p className="color-fg-muted">No views: the config file turns the built-in ones off and adds none.</p>;
  return <Navigate to={`/views/${views[0].id}${params.size ? `?${params}` : ""}`} replace />;
}
