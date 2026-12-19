import { CopilotIcon, FilterIcon, GitPullRequestIcon, HomeIcon, InboxIcon, IssueOpenedIcon, PinIcon, RepoIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import { useProposals } from "./useProposals";
import { NavLink, useSearchParams } from "react-router";
import { useFavorites } from "./favorites";
import type { View } from "./gen/server";
import { repoPath } from "./paths";
import { useUnread } from "./unread";
import { inScope, useScope } from "./scope";

const sections: { id: string; title: string; short: string; Icon: typeof FilterIcon }[] = [
  { id: "pulls", title: "Pull requests", short: "PRs · ", Icon: GitPullRequestIcon },
  { id: "issues", title: "Issues", short: "Issues · ", Icon: IssueOpenedIcon },
  { id: "saved", title: "Saved", short: "", Icon: FilterIcon },
];

const cls = ({ isActive }: { isActive: boolean }) => (isActive ? "nv on" : "nv");

// Sidebar lists Home, the views by section, and the favorite repositories.
// On a phone it is a row of chips, without the favorites, which Home shows.
export function Sidebar({ views, login }: { views: View[]; login?: string }) {
  const [params] = useSearchParams();
  const [scope] = useScope();
  const favs = useFavorites().list.filter((r) => inScope(r, scope, login));
  const unread = useUnread();
  // the unread in the scope shown
  const inbox = [...unread.repos].reduce((n, [r, c]) => n + (inScope(r, scope, login) ? c : 0), 0);
  const proposals = useProposals().data?.proposals.length ?? 0;
  // how many each view has, in the scope; the server reads them again
  // every five minutes
  const counts = useQuery({
    queryKey: ["counts", scope],
    queryFn: () => api.counts(scope),
    enabled: views.length > 0,
    refetchInterval: 60_000,
  }).data?.counts;
  const urlScope = params.get("scope");
  const suffix = urlScope ? `?${new URLSearchParams({ scope: urlScope })}` : "";
  return (
    <nav className="side" aria-label="Views">
      <div className="side-sec">
        <NavLink to={`/${suffix}`} end className={cls}>
          <HomeIcon size={14} className="nv-icon" /> Home
        </NavLink>
        <NavLink to={`/inbox${suffix}`} end className={cls}>
          <InboxIcon size={14} className="nv-icon" /> Inbox
          {inbox > 0 && (
            <span className="Counter" aria-label={`${inbox} unread`}>
              {inbox}
            </span>
          )}
        </NavLink>
        {proposals > 0 && (
          <NavLink to={`/proposals${suffix}`} end className={cls}>
            <CopilotIcon size={14} className="nv-icon" /> Proposals
            <span className="Counter" aria-label={`${proposals} proposals`}>
              {proposals}
            </span>
          </NavLink>
        )}
        <NavLink to={`/repos${suffix}`} end className={cls}>
          <RepoIcon size={14} className="nv-icon" /> Repositories
        </NavLink>
      </div>
      {sections.map(({ id, title, short, Icon }) => {
        const vs = views.filter((v) => v.section === id);
        if (vs.length === 0) return null;
        return (
          <div className="side-sec" key={id}>
            <div className="side-head">{title}</div>
            {vs.map((v) => (
              <NavLink key={v.id} to={`/views/${v.id}${suffix}`} className={cls}>
                <Icon size={14} className="nv-icon nv-view-icon" />
                {/* on a phone the chips have no section heads */}
                {short && <span className="nv-sec">{short}</span>}
                {v.name}
                {counts?.[v.id] !== undefined && (
                  <span className="Counter" aria-label={`${counts[v.id]} in ${v.name}`}>
                    {counts[v.id].toLocaleString("en-US")}
                  </span>
                )}
              </NavLink>
            ))}
          </div>
        );
      })}
      {favs.length > 0 && (
        <div className="side-sec side-favs">
          <div className="side-head">Favorites</div>
          {favs.map((r) => (
            <NavLink key={r} to={`${repoPath(r)}${suffix}`} className={cls} title={r}>
              <PinIcon size={14} className="nv-icon" />
              <span className="nv-name">{r}</span>
            </NavLink>
          ))}
        </div>
      )}
    </nav>
  );
}
