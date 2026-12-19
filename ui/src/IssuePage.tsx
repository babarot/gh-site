import {
  CopyIcon,
  CrossReferenceIcon,
  GitCommitIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  IssueReopenedIcon,
  IssueTrackedByIcon,
  IssueTracksIcon,
  LinkExternalIcon,
  LockIcon,
  MilestoneIcon,
  PencilIcon,
  PersonIcon,
  PinIcon,
  RepoPushIcon,
  SkipIcon,
  TagIcon,
  UnlockIcon,
} from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";
import { api } from "./api";
import type { Issue, IssueEvent, IssueRef } from "./gen/server";
import { githubURL, ItemLink, LabelChip, StateIcon } from "./ItemRow";
import { Blank } from "./ListPage";
import { Markdown } from "./Markdown";
import { ago } from "./time";

// refreshEvery is how often an issue on screen asks the server again: as
// often as the server reads it from GitHub again.
const refreshEvery = 60_000;

export function issueKey(repo: string, number: number) {
  return ["issue", `${repo}#${number}`] as const;
}

// IssuePage is an issue: its body and timeline, and beside them its
// labels, assignees, type, Projects, milestone, parent and sub-issues.
export function IssuePage() {
  const { owner = "", name = "", number = "" } = useParams();
  const repo = `${owner}/${name}`;
  const n = Number(number);
  const issue = useQuery({
    queryKey: issueKey(repo, n),
    queryFn: () => api.issue(repo, n),
    enabled: Number.isInteger(n) && n > 0,
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: true,
    refetchInterval: refreshEvery,
  });
  if (!Number.isInteger(n) || n < 1) return <Blank title="No such issue">{number} is not an issue number.</Blank>;
  if (issue.isPending) return <p className="color-fg-muted p-3">Loading…</p>;
  if (issue.isError)
    return (
      <div className="flash flash-error" role="alert">
        Could not read {repo}#{n}: {issue.error.message}
      </div>
    );
  const is = issue.data;
  if (is.item.pr)
    return (
      <Blank title="This is a pull request">
        gh-site does not show pull requests yet. <a href={githubURL(is.item)}>Open #{n} on GitHub</a>
      </Blank>
    );
  return <IssueView key={`${repo}#${n}`} is={is} />;
}

function stateLabel(is: Issue): [string, string, React.ReactNode] {
  if (is.item.state === "OPEN") return ["Open", "state-open", <IssueOpenedIcon key="i" />];
  if (is.stateReason === "NOT_PLANNED" || is.stateReason === "DUPLICATE") return ["Closed", "state-skip", <SkipIcon key="i" />];
  return ["Closed", "state-done", <IssueClosedIcon key="i" />];
}

function IssueView({ is }: { is: Issue }) {
  const it = is.item;
  const [label, cls, icon] = stateLabel(is);
  const [copied, setCopied] = useState(false);
  const copy = () => {
    void navigator.clipboard?.writeText(location.origin + location.pathname).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <article className="issue">
      <header className="issue-head">
        <div className="issue-crumb color-fg-muted f6">
          <Link to={`/github.com/${it.repo}/issues`} className="Link--secondary">
            {it.repo}
          </Link>
        </div>
        <h1 className="issue-title">
          {it.title} <span className="color-fg-muted text-normal">#{it.number}</span>
        </h1>
        <div className="issue-meta">
          <span className={`state ${cls}`}>
            {icon} {label}
          </span>
          <span className="color-fg-muted f6">
            <b className="color-fg-default">{it.author}</b> opened {ago(it.createdAt)} · {it.comments}{" "}
            {it.comments === 1 ? "comment" : "comments"}
            {is.refreshing && " · refreshing…"}
          </span>
          <span className="flex-auto" />
          <button className="btn btn-sm" type="button" onClick={copy}>
            <CopyIcon size={14} /> {copied ? "Copied" : "Copy link"}
          </button>
          <a className="btn btn-sm" href={githubURL(it)} target="_blank" rel="noreferrer">
            <LinkExternalIcon size={14} /> GitHub
          </a>
        </div>
      </header>
      <div className="issue-grid">
        <div className="issue-main">
          <Comment actor={it.author} at={it.createdAt} html={is.bodyHTML} />
          <Events is={is} />
        </div>
        <Side is={is} />
      </div>
    </article>
  );
}

function Comment(props: { actor: string; at: string; html: string; association?: string; edited?: boolean; id?: string }) {
  const { actor, at, html, association, edited, id } = props;
  return (
    <div className="tl-comment" id={id}>
      <div className="tl-comment-head">
        <b>{actor || "ghost"}</b>
        <span className="color-fg-muted">commented {ago(at)}</span>
        {edited && <span className="color-fg-muted">· edited</span>}
        <span className="flex-auto" />
        {association && association !== "NONE" && <span className="lbl">{association.toLowerCase().replace("_", " ")}</span>}
      </div>
      <div className="tl-comment-body">
        <Markdown html={html} />
      </div>
    </div>
  );
}

// Events are the issue's timeline, with the older events read when asked.
function Events({ is }: { is: Issue }) {
  const it = is.item;
  const [older, setOlder] = useState<IssueEvent[]>([]);
  const [before, setBefore] = useState(is.timeline.before ?? "");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // a newer read of the issue starts the older ones again
  useEffect(() => {
    setOlder([]);
    setBefore(is.timeline.before ?? "");
  }, [is.timeline.before]);
  const events = [...older, ...is.timeline.events];
  const hidden = is.timeline.total - events.length;
  const more = () => {
    setLoading(true);
    api.timeline(it.repo, it.number, before).then(
      (tl) => {
        setOlder((o) => [...tl.events, ...o]);
        setBefore(tl.before ?? "");
        setError(null);
        setLoading(false);
      },
      (err: unknown) => {
        setError(err instanceof Error ? err.message : String(err));
        setLoading(false);
      },
    );
  };
  return (
    <div className="tl">
      {before && hidden > 0 && (
        <div className="tl-more">
          <button className="btn btn-sm" type="button" disabled={loading} onClick={more}>
            {loading ? "Loading…" : `Load ${Math.min(50, hidden)} older of ${hidden} hidden`}
          </button>
          {error && <span className="color-fg-danger f6 ml-2">{error}</span>}
        </div>
      )}
      {events.map((e) =>
        e.kind === "IssueComment" ? (
          <Comment key={e.id} id={e.id} actor={e.actor} at={e.at} html={e.bodyHTML ?? ""} association={e.association} edited={e.edited} />
        ) : (
          <EventRow key={e.id} e={e} />
        ),
      )}
    </div>
  );
}

function RefLink({ r }: { r: IssueRef }) {
  return (
    <ItemLink item={r} className="tl-ref">
      <StateIcon item={r} /> <span className="Link--primary">{r.title}</span>{" "}
      <span className="color-fg-muted">
        {r.repo}#{r.number}
      </span>
    </ItemLink>
  );
}

const reasons: Record<string, string> = { COMPLETED: "as completed", NOT_PLANNED: "as not planned", DUPLICATE: "as a duplicate" };

// what says what an event did, after who did it; Icon is drawn beside it.
function what(e: IssueEvent): [typeof TagIcon, React.ReactNode] | null {
  const ref = e.ref ? <RefLink r={e.ref} /> : null;
  switch (e.kind) {
    case "LabeledEvent":
    case "UnlabeledEvent":
      return [
        TagIcon,
        <>
          {e.kind === "LabeledEvent" ? "added" : "removed"} {e.label && <LabelChip name={e.label.name} color={e.label.color} />}
        </>,
      ];
    case "AssignedEvent":
      return [PersonIcon, e.subject === e.actor ? "self-assigned this" : <>assigned <b>{e.subject}</b></>];
    case "UnassignedEvent":
      return [PersonIcon, e.subject === e.actor ? "removed their assignment" : <>unassigned <b>{e.subject}</b></>];
    case "ClosedEvent":
      return [
        e.reason === "NOT_PLANNED" || e.reason === "DUPLICATE" ? SkipIcon : IssueClosedIcon,
        <>
          closed this {reasons[e.reason ?? ""] ?? ""}
          {ref && <> in {ref}</>}
          {e.commit && (
            <>
              {" "}
              in <code>{e.commit}</code>
            </>
          )}
        </>,
      ];
    case "ReopenedEvent":
      return [IssueReopenedIcon, "reopened this"];
    case "RenamedTitleEvent":
      return [
        PencilIcon,
        <>
          changed the title <del>{e.from}</del> {e.to}
        </>,
      ];
    case "MilestonedEvent":
      return [MilestoneIcon, <>added this to the <b>{e.subject}</b> milestone</>];
    case "DemilestonedEvent":
      return [MilestoneIcon, <>removed this from the <b>{e.subject}</b> milestone</>];
    case "CrossReferencedEvent":
      return [CrossReferenceIcon, <>{e.willClose ? "linked a pull request that will close this issue" : "mentioned this"} {ref}</>];
    case "ReferencedEvent":
      return [
        GitCommitIcon,
        <>
          added a commit that references this issue <code>{e.commit}</code> <span className="color-fg-muted">{e.commitTitle}</span>
        </>,
      ];
    case "SubIssueAddedEvent":
      return [IssueTracksIcon, <>added a sub-issue {ref}</>];
    case "SubIssueRemovedEvent":
      return [IssueTracksIcon, <>removed a sub-issue {ref}</>];
    case "ParentIssueAddedEvent":
      return [IssueTrackedByIcon, <>added a parent issue {ref}</>];
    case "ParentIssueRemovedEvent":
      return [IssueTrackedByIcon, <>removed the parent issue {ref}</>];
    case "IssueTypeAddedEvent":
      return [IssueOpenedIcon, <>added the <b>{e.subject}</b> issue type</>];
    case "IssueTypeChangedEvent":
      return [IssueOpenedIcon, <>changed the issue type from <b>{e.from}</b> to <b>{e.to}</b></>];
    case "IssueTypeRemovedEvent":
      return [IssueOpenedIcon, <>removed the <b>{e.subject}</b> issue type</>];
    case "LockedEvent":
      return [LockIcon, <>locked{e.subject ? ` as ${e.subject.toLowerCase().replace("_", " ")}` : ""} and limited conversation to collaborators</>];
    case "UnlockedEvent":
      return [UnlockIcon, "unlocked this conversation"];
    case "PinnedEvent":
      return [PinIcon, "pinned this issue"];
    case "MarkedAsDuplicateEvent":
      return [SkipIcon, <>marked this as a duplicate of {ref}</>];
    case "TransferredEvent":
      return [RepoPushIcon, <>transferred this issue from <b>{e.subject}</b></>];
  }
  return null;
}

function EventRow({ e }: { e: IssueEvent }) {
  const w = what(e);
  if (!w) return null;
  const [Icon, text] = w;
  return (
    <div className="tl-event">
      <span className="tl-badge">
        <Icon size={16} />
      </span>
      <div className="tl-event-text">
        <b>{e.actor || "ghost"}</b> {text} <span className="color-fg-muted">{ago(e.at)}</span>
      </div>
    </div>
  );
}

// colors are the names GitHub gives a Project option's or an issue type's
// color, as Primer's.
const colors: Record<string, string> = {
  GRAY: "neutral",
  BLUE: "accent",
  GREEN: "success",
  YELLOW: "attention",
  ORANGE: "severe",
  RED: "danger",
  PINK: "sponsors",
  PURPLE: "done",
};

function Pill({ value, color }: { value: string; color?: string }) {
  const c = colors[color ?? ""] ?? "neutral";
  return <span className={`pill pill-${c}`}>{value}</span>;
}

function SideSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="side-box">
      <h3 className="side-box-title">{title}</h3>
      {children}
    </section>
  );
}

const none = <span className="color-fg-muted">None yet</span>;

function Side({ is }: { is: Issue }) {
  const it = is.item;
  const pct = is.subTotal ? Math.round((is.subDone / is.subTotal) * 100) : 0;
  return (
    <aside className="issue-side">
      <SideSection title="Assignees">
        {it.assignees.length ? it.assignees.map((a) => <div key={a}>{a}</div>) : <span className="color-fg-muted">No one assigned</span>}
      </SideSection>
      <SideSection title="Labels">
        {it.labels.length ? (
          <div className="side-labels">
            {it.labels.map((l) => (
              <LabelChip key={l.name} name={l.name} color={l.color} />
            ))}
          </div>
        ) : (
          <span className="color-fg-muted">No labels</span>
        )}
      </SideSection>
      <SideSection title="Type">{is.type ? <Pill value={is.type} color={is.typeColor} /> : <span className="color-fg-muted">No type</span>}</SideSection>
      <SideSection title="Projects">
        {is.projectsUnread ? (
          <span className="color-fg-muted f6">
            The token cannot read Projects. Run <code>gh auth refresh -s read:project</code>.
          </span>
        ) : is.projects.length ? (
          is.projects.map((p) => (
            <div key={p.url || p.project} className="side-project">
              <a href={p.url} target="_blank" rel="noreferrer" className="Link--primary text-bold">
                {p.project}
              </a>
              {p.fields.map((f) => (
                <div key={f.field} className="side-field">
                  <span className="color-fg-muted">{f.field}</span>
                  {f.color ? <Pill value={f.value} color={f.color} /> : <span>{f.value}</span>}
                </div>
              ))}
            </div>
          ))
        ) : (
          none
        )}
      </SideSection>
      <SideSection title="Milestone">{is.milestone ? <span>{is.milestone}</span> : <span className="color-fg-muted">No milestone</span>}</SideSection>
      <SideSection title="Relationships">
        {is.parent ? (
          <div className="side-rel">
            <span className="color-fg-muted f6">Parent issue</span>
            <RefLink r={is.parent} />
          </div>
        ) : (
          <span className="color-fg-muted">None yet</span>
        )}
      </SideSection>
      {is.subTotal > 0 && (
        <SideSection title={`Sub-issues ${is.subDone} of ${is.subTotal}`}>
          <div className="sub-bar" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label="Sub-issues done">
            <span style={{ width: `${pct}%` }} />
          </div>
          {is.subIssues.map((r) => (
            <div key={`${r.repo}#${r.number}`} className="side-rel">
              <RefLink r={r} />
            </div>
          ))}
          {is.subIssues.length < is.subTotal && (
            <a className="f6" href={githubURL(it)} target="_blank" rel="noreferrer">
              {is.subTotal - is.subIssues.length} more on GitHub
            </a>
          )}
        </SideSection>
      )}
    </aside>
  );
}
