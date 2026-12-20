import { BellIcon, CheckIcon, CommentDiscussionIcon, EyeIcon, TagIcon } from "@primer/octicons-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import type { Notification } from "../gen/server";
import { BulkDialog, LastJob } from "../Bulk";
import { useInbox, useMarkInbox } from "../unread";
import { itemPath, knownOf, StateIcon } from "../ItemRow";
import { useNarrow } from "../Narrow";
import { inScope, useScope } from "../scope";
import { ago } from "../time";
import * as Skel from "../Skeleton";

const hideKey = "gh-site:inbox-hide-closed";

// reasons are GitHub's reasons for a notification, as people say them.
const reasons: Record<string, string> = {
  approval_requested: "Approval requested",
  assign: "Assigned",
  author: "Author",
  ci_activity: "CI activity",
  comment: "Commented",
  invitation: "Invitation",
  manual: "Subscribed",
  member_feature_requested: "Feature requested",
  mention: "Mentioned",
  review_requested: "Review requested",
  security_advisory_credit: "Security advisory",
  security_alert: "Security alert",
  state_change: "State changed",
  subscribed: "Watching",
  team_mention: "Team mentioned",
};

function readHide(): boolean {
  try {
    return localStorage.getItem(hideKey) === "1";
  } catch {
    return false;
  }
}

// Inbox is the user's GitHub notifications. Done takes one out of it;
// opening an issue or pull request in gh-site marks its notifications read.
// On a phone, its head keeps to one line: merged and closed ones are not
// offered to hide, nor hidden, and Mark all as read is its icon.
export function Inbox({ login }: { login?: string }) {
  const inbox = useInbox();
  const mark = useMarkInbox();
  const [params, setParams] = useSearchParams();
  const [scope] = useScope();
  const narrow = useNarrow();
  const [hideChosen, setHide] = useState(readHide);
  const hide = hideChosen && !narrow;
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [dialog, setDialog] = useState<{ op: string; job?: string } | null>(null);
  const [lastJob, setLastJob] = useState<string | null>(null);
  const unreadOnly = params.get("only") === "unread";
  const toggleHide = () => {
    setHide(!hideChosen);
    try {
      localStorage.setItem(hideKey, hideChosen ? "0" : "1");
    } catch {
      // the choice lasts this page only
    }
  };
  const only = (u: boolean) => {
    const next = new URLSearchParams(params);
    if (u) next.set("only", "unread");
    else next.delete("only");
    setParams(next, { replace: true });
  };
  const all = (inbox.data?.notifications ?? []).filter((n) => inScope(n.repo, scope, login) && !(hide && (n.state === "MERGED" || n.state === "CLOSED")));
  const unread = all.filter((n) => n.unread);
  const shown = unreadOnly ? unread : all;
  const picked = shown.filter((n) => chosen.has(n.id));
  const choose = (id: string, on: boolean) =>
    setChosen((s) => {
      const next = new Set(s);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const titles = new Map(all.map((n) => [n.id, n.title]));
  return (
    <div className="inbox">
      <h2 className="f3 mb-1">Inbox</h2>
      <p className="f6 color-fg-muted mt-0">Notifications from GitHub. Done takes one out of here; opening one in gh-site marks it read.</p>
      {mark.isError && (
        <div className="flash flash-error mb-3" role="alert">
          Could not mark it: {mark.error.message}
        </div>
      )}
      <div className="inbox-box">
        <div className="inbox-head">
          <input
            type="checkbox"
            aria-label="Select all"
            checked={picked.length > 0 && picked.length === shown.length}
            ref={(el) => {
              if (el) el.indeterminate = picked.length > 0 && picked.length < shown.length;
            }}
            onChange={(e) => setChosen(new Set(e.target.checked ? shown.map((n) => n.id) : []))}
          />
          {picked.length > 0 && (
            <>
              <span className="f6">{picked.length} selected</span>
              <button type="button" className="btn btn-sm" onClick={() => setDialog({ op: "read" })}>
                Mark as read
              </button>
              <button type="button" className="btn btn-sm" onClick={() => setDialog({ op: "done" })}>
                Done
              </button>
            </>
          )}
          <button type="button" className={`inbox-tab${unreadOnly ? "" : " on"}`} aria-pressed={!unreadOnly} onClick={() => only(false)}>
            All <span className="Counter">{all.length}</span>
          </button>
          <button type="button" className={`inbox-tab${unreadOnly ? " on" : ""}`} aria-pressed={unreadOnly} onClick={() => only(true)}>
            Unread <span className="Counter">{unread.length}</span>
          </button>
          {!narrow && (
            <label className="f6 inbox-hide">
              <input type="checkbox" checked={hide} onChange={toggleHide} /> Hide merged and closed
            </label>
          )}
          {unread.length > 0 && (
            <button
              type="button"
              className={`btn btn-sm${narrow ? " inbox-readall" : ""}`}
              disabled={mark.isPending}
              aria-label={narrow ? "Mark all as read" : undefined}
              title={narrow ? "Mark all as read" : undefined}
              onClick={() => mark.mutate({ op: "readAll" })}
            >
              <CheckIcon size={14} />
              {!narrow && " Mark all as read"}
            </button>
          )}
        </div>
        {lastJob && (
          <div className="inbox-note">
            <LastJob id={lastJob} onOpen={() => setDialog({ op: "", job: lastJob })} />
          </div>
        )}
        {inbox.isPending && (
          <Skel.Pending label="Reading the inbox" className="skel-in-box">
            <Skel.Rows n={8} />
          </Skel.Pending>
        )}
        {inbox.isError && <div className="inbox-note color-fg-danger">Could not read the inbox: {inbox.error.message}</div>}
        {inbox.data && !inbox.data.fetchedAt && <div className="inbox-note color-fg-muted">Reading notifications from GitHub…</div>}
        {inbox.data?.fetchedAt && shown.length === 0 && (
          <div className="inbox-note color-fg-muted">{unreadOnly ? "No unread notifications." : "All caught up."}</div>
        )}
        <ul className="inbox-rows">
          {shown.map((n) => (
            <Row
              key={n.id}
              n={n}
              selected={chosen.has(n.id)}
              onSelect={(on) => choose(n.id, on)}
              busy={mark.isPending}
              onRead={() => mark.mutate({ op: "read", ids: [n.id] })} onDone={() => mark.mutate({ op: "done", ids: [n.id] })} />
          ))}
        </ul>
        {inbox.data?.more && (
          <div className="inbox-note f6 color-fg-muted">
            Older ones are on{" "}
            <a href="https://github.com/notifications" target="_blank" rel="noreferrer">
              GitHub
            </a>
            .
          </div>
        )}
      </div>
      {dialog && (
        <BulkDialog
          op={dialog.op}
          job={dialog.job}
          items={picked.map((n) => ({ thread: n.id, steps: [] }))}
          titles={titles}
          onJob={(id) => {
            setLastJob(id);
            setChosen(new Set());
            setDialog({ op: dialog.op, job: id });
          }}
          onClose={() => setDialog(null)}
        />
      )}
    </div>
  );
}

function Subject({ n }: { n: Notification }) {
  if (n.number) return <StateIcon item={{ pr: n.kind === "PullRequest", state: n.state ?? "OPEN", draft: false }} />;
  if (n.kind === "Release") return <TagIcon className="color-fg-muted" aria-label="Release" />;
  if (n.kind === "Discussion") return <CommentDiscussionIcon className="color-fg-muted" aria-label="Discussion" />;
  return <BellIcon className="color-fg-muted" aria-label={n.kind} />;
}

function Row(props: { n: Notification; selected: boolean; onSelect: (on: boolean) => void; busy: boolean; onRead: () => void; onDone: () => void }) {
  const { n, busy, onRead, onDone } = props;
  const title = <span className={n.unread ? "text-bold" : ""}>{n.title}</span>;
  return (
    <li className={`inbox-row${n.unread ? " unread" : ""}`}>
      <input type="checkbox" className="inbox-check" checked={props.selected} onChange={(e) => props.onSelect(e.target.checked)} aria-label={`Select ${n.title}`} />
      <span className={n.unread ? "unread-dot" : "read-dot"} aria-label={n.unread ? "Unread" : undefined} />
      <span className="inbox-icon">
        <Subject n={n} />
      </span>
      <div className="inbox-main">
        <div className="f6 color-fg-muted">
          {n.repo}
          {n.number ? ` #${n.number}` : ""}
        </div>
        {n.number ? (
          <Link className="inbox-title" to={itemPath({ repo: n.repo, number: n.number, pr: n.kind === "PullRequest" })} state={knownOf({ repo: n.repo, number: n.number, pr: n.kind === "PullRequest", title: n.title, state: n.state })}>
            {title}
          </Link>
        ) : (
          <a className="inbox-title" href={n.url} target="_blank" rel="noreferrer">
            {title}
          </a>
        )}
        <div className="f6 color-fg-muted">
          {reasons[n.reason] ?? n.reason} · {ago(n.updatedAt)}
        </div>
      </div>
      <span className="inbox-acts">
        {n.unread && (
          <button type="button" className="btn-octicon" disabled={busy} aria-label={`Mark ${n.title} as read`} title="Mark as read" onClick={onRead}>
            <EyeIcon />
          </button>
        )}
        <button type="button" className="btn-octicon" disabled={busy} aria-label={`Done with ${n.title}`} title="Done" onClick={onDone}>
          <CheckIcon />
        </button>
      </span>
    </li>
  );
}
