import { ArrowLeftIcon, CopilotIcon, InfoIcon, SearchIcon, ThreeBarsIcon } from "@primer/octicons-react";
import { useState, type FormEvent } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { AboutPane } from "./About";
import { Bell } from "./Bell";
import type { RateLimit, View, Viewer } from "./gen/server";
import { Popover } from "./Popover";
import { RateLimitBadge } from "./RateLimitBadge";
import { scopeLabel, useScope } from "./scope";

// pageName is what the page at path is called in a narrow header.
export function pageName(path: string, search: URLSearchParams, views: View[]): string {
  if (path === "/") return "Home";
  const fixed: Record<string, string> = { "/inbox": "Inbox", "/repos": "Repositories", "/proposals": "Proposals" };
  if (fixed[path]) return fixed[path];
  if (path === "/search") return search.get("q") ?? "Search";
  const view = path.match(/^\/views\/([^/]+)$/);
  if (view) return views.find((v) => v.id === decodeURIComponent(view[1]))?.name ?? "View";
  const item = path.match(/^\/github\.com\/([^/]+\/[^/]+)\/(?:pull|issues)\/(\d+)/);
  if (item) return `${item[1]} #${item[2]}`;
  if (/^\/github\.com\/[^/]+\/[^/]+\/issues\/new$/.test(path)) return "New issue";
  const repo = path.match(/^\/github\.com\/([^/]+\/[^/]+)/);
  if (repo) return repo[1];
  return "gh-site";
}

// NarrowHeader is the header of a phone: back, the page's name, AI, the
// bell, and a menu with the scope, the search, the points left and About.
export function NarrowHeader(props: { viewer: Viewer | null; limit: RateLimit | null; views: View[]; ai: boolean; onAI: () => void }) {
  const { viewer, limit, views, ai, onAI } = props;
  const location = useLocation();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [scope, setScope] = useScope();
  const [menu, setMenu] = useState(false);
  const [about, setAbout] = useState(false);
  const [q, setQ] = useState("");
  const scopes = ["all", "me", ...(viewer?.orgs ?? []).map((o) => `org:${o}`)];
  if (!scopes.includes(scope)) scopes.push(scope);
  const home = location.pathname === "/";
  const back = () => {
    // a page opened by its link has nothing before it here
    if ((window.history.state as { idx?: number } | null)?.idx) navigate(-1);
    else navigate("/");
  };
  const search = (e: FormEvent) => {
    e.preventDefault();
    const query = q.trim();
    if (!query) return;
    const p = new URLSearchParams(params);
    p.set("q", query);
    navigate(`/search?${p}`);
    setQ("");
    setMenu(false);
  };
  return (
    <header className="hdr hdr-narrow">
      {!home && (
        <button type="button" className="btn-octicon" aria-label="Back" onClick={back}>
          <ArrowLeftIcon size={20} />
        </button>
      )}
      <span className="hdr-title">{pageName(location.pathname, params, views)}</span>
      <button className={`btn-octicon hdr-ai-icon${ai ? " selected" : ""}`} type="button" onClick={onAI} aria-pressed={ai} aria-label="Ask AI">
        <CopilotIcon size={18} />
      </button>
      <Bell />
      <span className="hdr-menu">
        <button type="button" className="btn-octicon" aria-label="Menu" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
          <ThreeBarsIcon size={18} />
        </button>
        {menu && (
          <Popover title="gh-site" onClose={() => setMenu(false)}>
            <form className="hdr-menu-search" role="search" onSubmit={search}>
              <SearchIcon className="hsearch-icon" />
              <input
                className="form-control"
                type="search"
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search issues and pull requests"
                aria-label="Search issues and pull requests"
              />
            </form>
            <label className="hdr-menu-row">
              <span>Scope</span>
              <select className="form-select" value={scope} onChange={(e) => setScope(e.target.value)} aria-label="Scope">
                {scopes.map((s) => (
                  <option key={s} value={s}>
                    {scopeLabel(s, viewer?.login)}
                  </option>
                ))}
              </select>
            </label>
            <div className="hdr-menu-row">
              <span>{viewer ? `@${viewer.login}` : "GitHub"}</span>
              <RateLimitBadge limit={limit} />
            </div>
            <button
              type="button"
              className="picker-item"
              onClick={() => {
                setMenu(false);
                setAbout(true);
              }}
            >
              <InfoIcon size={16} /> About gh-site
            </button>
          </Popover>
        )}
      </span>
      {about && <AboutPane onClose={() => setAbout(false)} />}
    </header>
  );
}
