import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ChevronUpIcon,
  GitPullRequestIcon,
  IssueOpenedIcon,
  PlusIcon,
  RepoIcon,
  XIcon,
} from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api } from "../api";
import { useFavorites } from "../favorites";
import type { Card, Item } from "../gen/server";
import { useInbox, useMarkInbox, useUnread } from "../unread";
import { Checks, ItemLink, StateIcon } from "../ItemRow";
import { Blank } from "../Blank";
import { repoPath } from "../paths";
import { inScope, scopeLabel, useScope, withScope } from "../scope";
import { ago } from "../time";
import * as Skel from "../Skeleton";

// refreshEvery is how often the cards ask the server again: as often as it
// reads them from GitHub again.
const refreshEvery = 60_000;
// moreBy is how many more items Show more puts in a card.
const moreBy = 5;

// Home is a card for each favorite repository in the scope, in the user's
// order, with its newest open issues and pull requests.
export function Home({ login }: { login?: string }) {
  const [scope] = useScope();
  const [params] = useSearchParams();
  const [editing, setEditing] = useState(false);
  const favs = useFavorites();
  const home = useQuery({
    queryKey: ["home"],
    queryFn: api.home,
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: true,
    refetchInterval: refreshEvery,
  });

  const cards = (home.data?.cards ?? []).filter((c) => inScope(c.repo, scope, login));
  const inbox = useInbox();
  const mark = useMarkInbox();
  const shown = new Set(cards.map((c) => c.repo));
  const fresh = (inbox.data?.notifications ?? []).filter((x) => x.unread && shown.has(x.repo)).map((x) => x.id);
  const hidden = (home.data?.cards.length ?? 0) - cards.length;
  const move = (repo: string, by: number) => {
    const o = [...favs.list];
    const i = o.findIndex((r) => r.toLowerCase() === repo.toLowerCase());
    const j = i + by;
    if (i < 0 || j < 0 || j >= o.length) return;
    [o[i], o[j]] = [o[j], o[i]];
    favs.order(o);
  };
  return (
    <div className="home">
      <div className="home-head">
        <h2 className="f3 flex-auto">Home</h2>
        {fresh.length > 0 && !editing && (
          <button className="btn btn-sm" type="button" disabled={mark.isPending} onClick={() => mark.mutate({ op: "read", ids: fresh.slice(0, 100) })}>
            <CheckIcon /> Mark all as read
          </button>
        )}
        {cards.length > 0 && (
          <button className={editing ? "btn btn-sm btn-primary" : "btn btn-sm"} type="button" onClick={() => setEditing(!editing)}>
            {editing ? "Done" : "Edit"}
          </button>
        )}
      </div>
      {home.isError && (
        <div className="flash flash-error mb-3" role="alert">
          Could not read the cards: {home.error.message}
        </div>
      )}
      {favs.error && (
        <div className="flash flash-error mb-3" role="alert">
          Could not change the favorites: {favs.error}
        </div>
      )}
      {home.isPending && (
        <Skel.Pending label="Reading your repositories" className="cards">
          {[0, 1, 2, 3].map((i) => (
            <Skel.Box key={i} lines={4} />
          ))}
        </Skel.Pending>
      )}
      {home.data && home.data.cards.length === 0 && (
        <Blank title="No favorite repositories yet">
          Add the repositories you work on, and their newest issues and pull requests show here.{" "}
          <Link to={withScope("/repos", params)}>Add a repository</Link>
        </Blank>
      )}
      {home.data && home.data.cards.length > 0 && (
        <>
          {(hidden > 0 || home.data.refreshing) && (
            <p className="color-fg-muted f6 mb-2">
              {hidden > 0 && (
                <>
                  {hidden} {hidden === 1 ? "favorite is" : "favorites are"} outside the scope {scopeLabel(scope, login)}.
                </>
              )}
              {home.data.refreshing && <> Refreshing…</>}
            </p>
          )}
          <div className="cards">
            {cards.map((c, i) => (
              <RepoCard
                key={c.repo}
                card={c}
                n={home.data.items}
                editing={editing}
                first={i === 0}
                last={i === cards.length - 1}
                onMove={(by) => {
                  // moves past the cards the scope hides
                  const next = cards[i + by];
                  if (!next) return;
                  const o = favs.list;
                  move(c.repo, o.indexOf(next.repo) - o.indexOf(c.repo));
                }}
                onRemove={() => favs.remove(c.repo)}
              />
            ))}
            <Link className="addcard" to={withScope("/repos", params)}>
              <PlusIcon size={20} /> Add a repository
            </Link>
          </div>
        </>
      )}
    </div>
  );
}

function RepoCard(props: {
  card: Card;
  n: number;
  editing: boolean;
  first: boolean;
  last: boolean;
  onMove: (by: number) => void;
  onRemove: () => void;
}) {
  const { card, n, editing, first, last, onMove, onRemove } = props;
  const [params] = useSearchParams();
  const inbox = useInbox();
  const unread = useUnread();
  const mark = useMarkInbox();
  const fresh = (inbox.data?.notifications ?? []).filter((x) => x.unread && x.repo === card.repo).map((x) => x.id);
  const [extra, setExtra] = useState(0);
  const [owner, name] = card.repo.split("/");
  // Show more reads the repository's open items as a list
  const more = useQuery({
    queryKey: ["list", `repo:${card.repo} is:open`, "all", 100],
    queryFn: () => api.search({ q: `repo:${card.repo} is:open`, scope: "all", limit: 100, page: 1 }),
    enabled: extra > 0,
  });
  const open = card.issues + card.prs;
  const items: Item[] = extra > 0 && more.data ? more.data.rows.map((r) => r.item).slice(0, n + extra) : card.items;
  // the checks of the pull requests shown, read again as often as the card
  const prs = items.filter((it) => it.pr).map((it) => it.id).slice(0, 100);
  const statuses = useQuery({
    queryKey: ["statuses", prs],
    queryFn: () => api.statuses(prs),
    enabled: prs.length > 0,
    refetchInterval: refreshEvery,
  });
  const rest = open - items.length;
  return (
    <section className="card" aria-label={card.repo}>
      <div className="card-head">
        <Link className="card-repo" to={withScope(repoPath(card.repo), params)}>
          <RepoIcon className="color-fg-muted" />
          <span>
            <span className="color-fg-muted">{owner}/</span>
            <b>{name}</b>
          </span>
        </Link>
        {fresh.length > 0 && !editing && (
          <span className="card-new">
            <Link to={`/inbox?${new URLSearchParams({ only: "unread", ...(params.get("scope") ? { scope: params.get("scope")! } : {}) })}`} className="f6">
              {fresh.length} new
            </Link>
            <button
              type="button"
              className="btn-octicon"
              disabled={mark.isPending}
              aria-label={`Mark ${card.repo} read`}
              title="Mark as read"
              onClick={() => mark.mutate({ op: "read", ids: fresh.slice(0, 100) })}
            >
              <CheckIcon size={14} />
            </button>
          </span>
        )}
        {editing && (
          <span className="card-tools">
            <button className="btn-octicon" type="button" disabled={first} onClick={() => onMove(-1)} aria-label={`Move ${card.repo} up`}>
              <ChevronUpIcon />
            </button>
            <button className="btn-octicon" type="button" disabled={last} onClick={() => onMove(1)} aria-label={`Move ${card.repo} down`}>
              <ChevronDownIcon />
            </button>
            <button className="btn-octicon btn-octicon-danger" type="button" onClick={onRemove} aria-label={`Remove ${card.repo}`}>
              <XIcon />
            </button>
          </span>
        )}
      </div>
      {!card.fetchedAt ? (
        <div className="card-empty">Not read yet.</div>
      ) : !card.found ? (
        <div className="card-empty">This repository is gone, or the token cannot read it.</div>
      ) : (
        <>
          <div className="card-counts">
            <Link to={withScope(repoPath(card.repo, "issues"), params)}>
              <IssueOpenedIcon size={14} /> {card.issues.toLocaleString("en-US")} {card.issues === 1 ? "issue" : "issues"}
            </Link>
            <Link to={withScope(repoPath(card.repo, "pulls"), params)}>
              <GitPullRequestIcon size={14} /> {card.prs.toLocaleString("en-US")} pull {card.prs === 1 ? "request" : "requests"}
            </Link>
          </div>
          {items.length === 0 ? (
            <div className="card-empty">No open issues or pull requests.</div>
          ) : (
            items.map((it) => (
              <ItemLink key={it.id} className="card-row" item={it}>
                {unread.items.has(`${it.repo}#${it.number}`) && <span className="unread-dot card-dot" aria-label="Unread" />}
                <StateIcon item={it} />
                <span className="card-title">{it.title}</span>
                {it.pr && <Checks status={statuses.data?.statuses[it.id]} />}
                <span className="card-meta">
                  #{it.number} · {ago(it.updatedAt)}
                </span>
              </ItemLink>
            ))
          )}
          {more.isError && <div className="card-empty color-fg-danger">Could not read more: {more.error.message}</div>}
          <div className="card-foot">
            {rest > 0 && (
              <button type="button" disabled={more.isFetching} onClick={() => setExtra(extra + moreBy)}>
                {more.isFetching ? "Loading…" : `Show ${Math.min(moreBy, rest)} more`}
              </button>
            )}
            <Link className="ml-auto" to={withScope(repoPath(card.repo), params)}>
              View all {open.toLocaleString("en-US")} <ChevronRightIcon size={12} />
            </Link>
          </div>
        </>
      )}
    </section>
  );
}
