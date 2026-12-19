import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { Navigate, Route, Routes, useLocation, useParams, useSearchParams } from "react-router";
import { api, APIFailure, subscribe } from "./api";
import { AskAI, useAIPanel } from "./AskAI";
import { onConnect, onEvent } from "./events";
import { Header } from "./Header";
import { Home } from "./pages/Home";
import { Inbox } from "./pages/Inbox";
import { ProposalsPage } from "./pages/Proposals";
import { PullPage } from "./pages/PullPage";
import { IssuePage } from "./pages/IssuePage";
import { NewIssue } from "./pages/NewIssue";
import { ListPage } from "./pages/ListPage";
import { RateLimitNotice } from "./RateLimitBadge";
import { RepoPage } from "./pages/RepoPage";
import { Repos } from "./pages/Repos";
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
  return <Shell />;
}

// an issue's or pull request's page, wider than a list's
const itemPage = /^\/github\.com\/[^/]+\/[^/]+\/(pull|issues)\/\d+/;

function Shell() {
  const location = useLocation();
  const queries = useQueryClient();
  const viewer = useQuery({ queryKey: ["viewer"], queryFn: api.viewer });
  const limit = useQuery({ queryKey: ["ratelimit"], queryFn: api.rateLimit });
  const views = useQuery({ queryKey: ["views"], queryFn: api.views });
  const [ai, setAI] = useAIPanel();

  // a opens the AI's panel, unless something is being typed
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.key !== "a" || e.metaKey || e.ctrlKey || e.altKey || t?.closest("input, textarea, select, [contenteditable]")) return;
      e.preventDefault();
      setAI(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [setAI]);

  useEffect(() => subscribe((e) => onEvent(queries, e), () => onConnect(queries)), [queries]);

  const vs = views.data?.views ?? [];
  const item = itemPage.test(location.pathname);
  return (
    <>
      <Header viewer={viewer.data ?? null} limit={limit.data ?? null} views={vs} ai={ai} onAI={() => setAI(!ai)} />
      <div className={`wrap${ai ? " wrap-ai" : ""}`}>
        {/* an issue or a pull request takes the width: the views are a step back */}
        {!item && <Sidebar views={vs} login={viewer.data?.login} />}
        <main className={`content${item ? " content-item" : ""}`}>
          <RateLimitNotice limit={limit.data ?? null} />
          {viewer.isError && (
            <div className="flash flash-error mb-3" role="alert">
              Could not read GitHub: {message(viewer.error)}
            </div>
          )}
          {views.isSuccess && (
            <Routes>
              <Route path="/" element={<Home login={viewer.data?.login} />} />
              <Route path="/repos" element={<Repos login={viewer.data?.login} />} />
              <Route path="/inbox" element={<Inbox login={viewer.data?.login} />} />
              <Route path="/proposals" element={<ProposalsPage />} />
              <Route path="/github.com/notifications" element={<Navigate to="/inbox" replace />} />
              <Route path="/github.com/:owner/:name" element={<ToPulls />} />
              <Route path="/github.com/:owner/:name/pulls" element={<RepoPage tab="pulls" login={viewer.data?.login} />} />
              <Route path="/github.com/:owner/:name/issues" element={<RepoPage tab="issues" login={viewer.data?.login} />} />
              <Route path="/github.com/:owner/:name/issues/new" element={<NewIssue />} />
              <Route path="/github.com/:owner/:name/issues/:number" element={<IssuePage />} />
              <Route path="/github.com/:owner/:name/pull/:number" element={<PullPage tab="conversation" />} />
              <Route path="/github.com/:owner/:name/pull/:number/commits" element={<PullPage tab="commits" />} />
              <Route path="/github.com/:owner/:name/pull/:number/checks" element={<PullPage tab="checks" />} />
              <Route path="/github.com/:owner/:name/pull/:number/files" element={<PullPage tab="files" />} />
              <Route path="/views/:id" element={<ListPage views={vs} login={viewer.data?.login} />} />
              <Route path="/search" element={<ListPage views={vs} login={viewer.data?.login} />} />
              <Route path="*" element={<p className="color-fg-muted">gh-site has no page here yet.</p>} />
            </Routes>
          )}
        </main>
        {ai && <AskAI views={vs} onClose={() => setAI(false)} />}
      </div>
    </>
  );
}

// ToPulls opens a repository on its pull requests.
function ToPulls() {
  const { owner, name } = useParams();
  const [params] = useSearchParams();
  return <Navigate to={`/github.com/${owner}/${name}/pulls${params.size ? `?${params}` : ""}`} replace />;
}
