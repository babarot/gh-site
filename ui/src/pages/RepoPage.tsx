import { GitPullRequestIcon, IssueOpenedIcon, RepoIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { Link, NavLink, useParams, useSearchParams } from "react-router";
import { api } from "../api";
import { useFavorites } from "../favorites";
import { repoPath } from "../paths";
import { listKey } from "../queries";
import { SearchList } from "../SearchList";
import { FavoriteButton } from "../FavoriteButton";
import { TrustSelect } from "../Trust";
import { withScope } from "../scope";

const limit = 100;

function tabQuery(repo: string, tab: "issues" | "pulls") {
  return `is:open ${tab === "pulls" ? "is:pr" : "is:issue"} repo:${repo}`;
}

// RepoPage is a repository's open pull requests or issues, as tabs, with
// whether it is on Home. Opening it notes it among those opened lately.
export function RepoPage({ tab, login }: { tab: "issues" | "pulls"; login?: string }) {
  const { owner = "", name = "" } = useParams();
  const repo = `${owner}/${name}`;
  const [params, setParams] = useSearchParams();
  const favs = useFavorites();
  useEffect(() => {
    api.opened(repo).catch(() => {
      // only the recent list misses it
    });
  }, [repo]);
  const base = tabQuery(repo, tab);
  const q = params.get("q") ?? base;
  // The other tab's count, from its first page; the same list it shows
  const other = tab === "pulls" ? "issues" : "pulls";
  const otherQ = tabQuery(repo, other);
  const otherList = useQuery({
    queryKey: listKey(otherQ, "all", limit),
    queryFn: () => api.search({ q: otherQ, scope: "all", limit, page: 1 }),
    staleTime: 30_000,
  });
  // the list below reads this one; asked again from elsewhere, it is read
  // the same way
  const thisList = useQuery({ queryKey: listKey(base, "all", limit), queryFn: () => api.search({ q: base, scope: "all", limit, page: 1 }), enabled: false });
  const count = (t: "issues" | "pulls") => {
    const d = (t === tab ? thisList.data : otherList.data) as { total: number } | undefined;
    return d ? <span className="Counter">{d.total.toLocaleString("en-US")}</span> : null;
  };
  // the tabs keep the scope, and drop a query typed in the other tab
  const p = new URLSearchParams(params);
  p.delete("q");
  return (
    <div className="repo-page">
      <div className="repo-head">
        <h2 className="f3 text-normal flex-auto min-width-0 repo-name">
          <RepoIcon className="color-fg-muted" /> <span className="color-fg-muted">{owner} /</span> <b>{name}</b>
        </h2>
        <a className="btn btn-sm" href={`https://github.com/${repo}`} target="_blank" rel="noreferrer">
          GitHub
        </a>
        <FavoriteButton repo={repo} favs={favs} />
        <TrustSelect repo={repo} />
        {tab === "issues" && (
          <Link className="btn btn-sm btn-primary" to={`/github.com/${repo}/issues/new`}>
            New issue
          </Link>
        )}
      </div>
      <nav className="tabs" aria-label="Repository">
        <NavLink className="tab" to={withScope(repoPath(repo, "pulls"), p)} aria-current={tab === "pulls" ? "page" : undefined}>
          <GitPullRequestIcon className="color-fg-muted" /> Pull requests {count("pulls")}
        </NavLink>
        <NavLink className="tab" to={withScope(repoPath(repo, "issues"), p)} aria-current={tab === "issues" ? "page" : undefined}>
          <IssueOpenedIcon className="color-fg-muted" /> Issues {count("issues")}
        </NavLink>
      </nav>
      <SearchList
        key={`${repo} ${tab}`}
        q={q}
        scope="all"
        limit={limit}
        login={login}
        onQuery={(next) => setParams((ps) => (next === base ? ps.delete("q") : ps.set("q", next), ps))}
      />
    </div>
  );
}
