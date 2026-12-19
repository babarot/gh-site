import { LockIcon, PinIcon, PlusIcon, RepoIcon, SearchIcon } from "@primer/octicons-react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api } from "./api";
import { useFavorites } from "./favorites";
import type { Repo } from "./gen/server";
import { repoPath } from "./Home";
import { inScope, scopeLabel, useScope, withScope } from "./scope";
import { ago } from "./time";

// wait is how long typing pauses before the server is asked.
const wait = 200;

// Repos finds a repository: the favorites, those opened lately, those the
// user is active in, and, as a name is typed, the ones it matches.
export function Repos({ login }: { login?: string }) {
  const [params, setParams] = useSearchParams();
  const [scope] = useScope();
  const [text, setText] = useState(params.get("q") ?? "");
  const [q, setQ] = useState(text.trim());
  useEffect(() => {
    const t = setTimeout(() => {
      setQ(text.trim());
      setParams((p) => (text.trim() ? p.set("q", text.trim()) : p.delete("q"), p), { replace: true });
    }, wait);
    return () => clearTimeout(t);
  }, [text, setParams]);
  const repos = useQuery({
    queryKey: ["repos", q],
    queryFn: () => api.repos(q),
    placeholderData: keepPreviousData,
    staleTime: 0,
    refetchOnMount: "always",
  });
  const favs = useFavorites();
  const r = repos.data;
  const scoped = (rs: Repo[]) => rs.filter((x) => inScope(x.name, scope, login));
  const groups: [string, Repo[]][] = r
    ? q
      ? [["Matches", r.matches]]
      : [
          ["Favorites", scoped(r.favorites)],
          ["Recently opened", scoped(r.recent)],
          ["Where you are active", scoped(r.active)],
        ]
    : [];
  return (
    <div className="repos">
      <h2 className="f3 text-normal mb-2">Repositories</h2>
      <div className="repos-find">
        <SearchIcon className="hsearch-icon" />
        <input
          className="form-control"
          type="search"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Find a repository"
          aria-label="Find a repository"
          autoFocus
          spellCheck={false}
          autoCapitalize="off"
        />
      </div>
      {r && (
        <p className="color-fg-muted f6 my-2">
          {r.reading
            ? `Reading your repositories: ${r.done.toLocaleString("en-US")} of ${r.total ? r.total.toLocaleString("en-US") : "…"}. What was read can be found already.`
            : `${r.held.toLocaleString("en-US")} repositories kept.`}
          {!q && scope !== "all" && <> Showing those of {scopeLabel(scope, login)}.</>}
        </p>
      )}
      {r?.warning && (
        <div className="flash flash-warn mb-2" role="alert">
          {r.warning}
        </div>
      )}
      {repos.isError && (
        <div className="flash flash-error mb-2" role="alert">
          Could not read the repositories: {repos.error.message}
        </div>
      )}
      {favs.error && (
        <div className="flash flash-error mb-2" role="alert">
          Could not change the favorites: {favs.error}
        </div>
      )}
      {groups.map(([title, rs]) =>
        rs.length === 0 ? (
          q ? (
            <p key={title} className="color-fg-muted">
              No repository matches {q}.
            </p>
          ) : null
        ) : (
          <section key={title} className="mb-3">
            <h3 className="f5 color-fg-muted mb-1">{title}</h3>
            <ul className="Box">
              {rs.map((x) => (
                <li key={x.name} className="Box-row repo-row">
                  <RepoIcon className="color-fg-muted" />
                  <div className="flex-auto min-width-0">
                    <Link className="Link--primary text-bold" to={withScope(repoPath(x.name), params)}>
                      {x.name}
                    </Link>
                    {x.private && (
                      <span className="lbl">
                        <LockIcon size={12} /> Private
                      </span>
                    )}
                    {x.archived && <span className="lbl lbl-attention">Archived</span>}
                    {(x.description || x.pushedAt) && (
                      <div className="color-fg-muted f6 repo-desc">
                        {x.description}
                        {x.description && x.pushedAt && " · "}
                        {x.pushedAt && `pushed ${ago(x.pushedAt)}`}
                      </div>
                    )}
                  </div>
                  <FavoriteButton repo={x.name} favs={favs} />
                </li>
              ))}
            </ul>
          </section>
        ),
      )}
    </div>
  );
}

export function FavoriteButton({ repo, favs }: { repo: string; favs: ReturnType<typeof useFavorites> }) {
  const on = favs.has(repo);
  return (
    <button className="btn btn-sm" type="button" disabled={!favs.loaded || favs.busy} onClick={() => favs.toggle(repo)} aria-pressed={on}>
      {on ? (
        <>
          <PinIcon size={14} /> On Home
        </>
      ) : (
        <>
          <PlusIcon size={14} /> Add to Home
        </>
      )}
    </button>
  );
}
