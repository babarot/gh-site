import { CopilotIcon, GearIcon, MarkGithubIcon, SearchIcon } from "@primer/octicons-react";
import { useRef, useState, type FormEvent } from "react";
import { flushSync } from "react-dom";
import { Link, useNavigate, useSearchParams } from "react-router";
import type { RateLimit, View, Viewer } from "./gen/server";
import { useNarrow } from "./Narrow";
import { NarrowHeader } from "./NarrowHeader";
import { AboutPane } from "./About";
import { Bell } from "./Bell";
import { RateLimitBadge } from "./RateLimitBadge";
import { scopeLabel, useScope } from "./scope";

export function Header(props: { viewer: Viewer | null; limit: RateLimit | null; views: View[]; ai: boolean; onAI: () => void }) {
  return useNarrow() ? <NarrowHeader {...props} /> : <WideHeader {...props} />;
}

function WideHeader({ viewer, limit, ai, onAI }: { viewer: Viewer | null; limit: RateLimit | null; ai: boolean; onAI: () => void }) {
  const [scope, setScope] = useScope();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [about, setAbout] = useState(false);
  // on a phone the search is a button, opening a field over the header
  const [searching, setSearching] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const openSearch = () => {
    // focused in the tap itself, or iOS does not bring up the keyboard
    flushSync(() => setSearching(true));
    field.current?.focus();
  };
  const closeSearch = () => {
    setQ("");
    setSearching(false);
  };
  const scopes = ["all", "me", ...(viewer?.orgs ?? []).map((o) => `org:${o}`)];
  if (!scopes.includes(scope)) scopes.push(scope);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const query = q.trim();
    if (!query) return;
    const p = new URLSearchParams(params);
    p.set("q", query);
    navigate(`/search?${p}`);
    setQ("");
    setSearching(false);
  };

  return (
    <header className="hdr">
      <Link to="/" className="logo" aria-label="gh-site home">
        <MarkGithubIcon size={24} />
        <span className="logo-name">gh-site</span>
      </Link>
      <label className="scope">
        <span className="sr-only">Scope</span>
        <select className="form-select select-sm" value={scope} onChange={(e) => setScope(e.target.value)} aria-label="Scope">
          {scopes.map((s) => (
            <option key={s} value={s}>
              {scopeLabel(s, viewer?.login)}
            </option>
          ))}
        </select>
      </label>
      <form className={`hsearch${searching ? " hsearch-on" : ""}`} role="search" onSubmit={submit}>
        <span className="hsearch-field">
          <SearchIcon className="hsearch-icon" />
          <input
            ref={field}
            className="form-control input-sm"
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && searching && closeSearch()}
            placeholder="Search issues and pull requests"
            aria-label="Search issues and pull requests"
          />
        </span>
        <button className="btn-invisible btn btn-sm hsearch-cancel" type="button" onClick={closeSearch}>
          Cancel
        </button>
      </form>
      <button className="btn-octicon hsearch-open" type="button" aria-label="Open search" aria-expanded={searching} onClick={openSearch}>
        <SearchIcon />
      </button>
      <span className="flex-auto" />
      <button className={`btn btn-sm hdr-ai${ai ? " selected" : ""}`} type="button" onClick={onAI} aria-pressed={ai} aria-keyshortcuts="a" aria-label="Ask AI">
        <CopilotIcon /> <span className="hdr-ai-label">Ask AI</span>
      </button>
      {viewer && <span className="login color-fg-muted">@{viewer.login}</span>}
      <RateLimitBadge limit={limit} />
      <Bell />
      <button className="btn-octicon hdr-gear" type="button" aria-label="About gh-site" title="About gh-site" onClick={() => setAbout(true)}>
        <GearIcon />
      </button>
      {about && <AboutPane onClose={() => setAbout(false)} />}
    </header>
  );
}
