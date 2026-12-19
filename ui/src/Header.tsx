import { MarkGithubIcon, SearchIcon } from "@primer/octicons-react";
import { useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import type { RateLimit, Viewer } from "./gen/server";
import { RateLimitBadge } from "./RateLimitBadge";
import { scopeLabel, useScope } from "./scope";

export function Header({ viewer, limit }: { viewer: Viewer | null; limit: RateLimit | null }) {
  const [scope, setScope] = useScope();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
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
  };

  return (
    <header className="hdr">
      <Link to="/" className="logo" aria-label="gh-site home">
        <MarkGithubIcon size={24} />
        <span>gh-site</span>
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
      <form className="hsearch" role="search" onSubmit={submit}>
        <SearchIcon className="hsearch-icon" />
        <input
          className="form-control input-sm"
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search issues and pull requests"
          aria-label="Search issues and pull requests"
        />
      </form>
      <span className="flex-auto" />
      {viewer && <span className="login color-fg-muted">@{viewer.login}</span>}
      <RateLimitBadge limit={limit} />
    </header>
  );
}
