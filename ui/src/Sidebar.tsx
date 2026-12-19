import { FilterIcon, GitPullRequestIcon, IssueOpenedIcon } from "@primer/octicons-react";
import { NavLink, useSearchParams } from "react-router";
import type { View } from "./gen/server";

const sections: { id: string; title: string; short: string; Icon: typeof FilterIcon }[] = [
  { id: "pulls", title: "Pull requests", short: "PRs · ", Icon: GitPullRequestIcon },
  { id: "issues", title: "Issues", short: "Issues · ", Icon: IssueOpenedIcon },
  { id: "saved", title: "Saved", short: "", Icon: FilterIcon },
];

// Sidebar lists the views by section. On a phone it is a row of chips.
export function Sidebar({ views }: { views: View[] }) {
  const [params] = useSearchParams();
  const scope = params.get("scope");
  const suffix = scope ? `?${new URLSearchParams({ scope })}` : "";
  return (
    <nav className="side" aria-label="Views">
      {sections.map(({ id, title, short, Icon }) => {
        const vs = views.filter((v) => v.section === id);
        if (vs.length === 0) return null;
        return (
          <div className="side-sec" key={id}>
            <div className="side-head">
              <Icon size={14} /> {title}
            </div>
            {vs.map((v) => (
              <NavLink key={v.id} to={`/views/${v.id}${suffix}`} className={({ isActive }) => (isActive ? "nv on" : "nv")}>
                {/* on a phone the chips have no section heads */}
                {short && <span className="nv-sec">{short}</span>}
                {v.name}
              </NavLink>
            ))}
          </div>
        );
      })}
    </nav>
  );
}
