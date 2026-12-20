import {
  ArrowDownIcon,
  ArrowUpIcon,
  CommentIcon,
  CopyIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  IssueReopenedIcon,
  LinkExternalIcon,
  PencilIcon,
  PlusIcon,
  SkipIcon,
  XIcon,
} from "@primer/octicons-react";
import { FollowSections } from "../Following";
import { DetailBar, SideFold, toComment, useNarrow } from "../Narrow";
import { Avatar } from "../Avatar";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";
import { Link, Navigate, useParams } from "react-router";
import { api } from "../api";
import type { Issue, IssueEvent, Option, ProjectItem } from "../gen/server";
import { useReadOnOpen } from "../unread";
import { githubURL, LabelChip } from "../ItemRow";
import { Blank } from "../Blank";
import { Comment } from "../item/Comment";
import { CommentBox } from "../item/CommentBox";
import { SideSection } from "../item/SideSection";
import { EventRow, RefLink } from "../item/Timeline";
import { Title } from "../item/Title";
import { PendingItem } from "../item/Pending";
import { type Change, useWrites, WritesContext } from "../item/writes";
import { issueKey } from "../queries";
import { IssueFinder, Picker } from "../Picker";
import { ago } from "../time";
import { Person } from "../GitHub";

// refreshEvery is how often an issue on screen asks the server again: as
// often as the server reads it from GitHub again.
const refreshEvery = 60_000;

// IssuePage is an issue: its body and timeline, and beside them its
// labels, assignees, type, Projects, milestone, parent and sub-issues.
// What the viewer may change, it changes here.
export function IssuePage() {
  const { owner = "", name = "", number = "" } = useParams();
  const repo = `${owner}/${name}`;
  const n = Number(number);
  useReadOnOpen(repo, n);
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
  if (issue.isPending) return <PendingItem repo={repo} number={n} pr={false} />;
  // a read again that failed leaves the issue as it was read
  if (issue.isError && !issue.data)
    return (
      <div className="flash flash-error" role="alert">
        Could not read {repo}#{n}: {issue.error.message}
      </div>
    );
  const is = issue.data;
  if (is.item.pr) return <Navigate to={`/github.com/${repo}/pull/${n}`} replace />;
  return <IssueView key={`${repo}#${n}`} is={is} />;
}

function stateLabel(is: Issue): [string, string, React.ReactNode] {
  if (is.item.state === "OPEN") return ["Open", "state-open", <IssueOpenedIcon key="i" />];
  if (is.stateReason === "NOT_PLANNED" || is.stateReason === "DUPLICATE") return ["Closed", "state-skip", <SkipIcon key="i" />];
  return ["Closed", "state-done", <IssueClosedIcon key="i" />];
}

function IssueView({ is }: { is: Issue }) {
  const it = is.item;
  const qc = useQueryClient();
  const [label, cls, icon] = stateLabel(is);
  const narrow = useNarrow();
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(0);
  const run = useCallback(
    async (c: Change) => {
      const key = issueKey(it.repo, it.number);
      setBusy((b) => b + 1);
      setError(null);
      // a read begun before must not draw over what the write answers
      await qc.cancelQueries({ queryKey: key });
      try {
        const next = await api.write({ ...c, repo: it.repo, number: it.number, id: it.id });
        qc.setQueryData(key, next);
        // made in part: what was made is not to be asked for again
        if (next.warning) setError(next.warning);
        return next;
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
        return null;
      } finally {
        setBusy((b) => b - 1);
      }
    },
    [qc, it.repo, it.number, it.id],
  );
  const copy = () => {
    void navigator.clipboard?.writeText(location.origin + location.pathname).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <WritesContext.Provider value={{ run, busy: busy > 0 }}>
      <article className="issue">
        <header className="issue-head">
          <div className="issue-crumb color-fg-muted f6">
            <Link to={`/github.com/${it.repo}/issues`} className="Link--secondary">
              {it.repo}
            </Link>
          </div>
          <Title item={it} canUpdate={is.can.update} />
          <div className="issue-meta">
            <span className={`state ${cls}`}>
              {icon} {label}
            </span>
            <span className="color-fg-muted f6">
              <Person login={it.author} bot={!!it.authorAvatarUrl} /> opened {ago(it.createdAt)} · {it.comments}{" "}
              {it.comments === 1 ? "comment" : "comments"}
              {is.refreshing && " · refreshing…"}
              {busy > 0 && " · saving…"}
            </span>
            <span className="flex-auto" />
            <button className="btn btn-sm" type="button" onClick={copy}>
              <CopyIcon size={14} /> {copied ? "Copied" : "Copy link"}
            </button>
            <a className="btn btn-sm" href={githubURL(it)} target="_blank" rel="noreferrer">
              <LinkExternalIcon size={14} /> GitHub
            </a>
            <Link className="btn btn-sm" to={`/github.com/${it.repo}/issues/new`}>
              New issue
            </Link>
          </div>
        </header>
        {narrow && (
          <SideFold labels={it.labels} assignees={it.assignees}>
            <Side is={is} />
          </SideFold>
        )}
        {error && (
          <div className="flash flash-error mb-3 d-flex" role="alert">
            <span className="flex-auto">{error}</span>
            <button type="button" className="btn-octicon" aria-label="Dismiss" onClick={() => setError(null)}>
              <XIcon />
            </button>
          </div>
        )}
        <div className="issue-grid">
          <div className="issue-main">
            <Comment
              repo={it.repo}
              id={it.id}
              body
              actor={it.author}
              avatarUrl={it.authorAvatarUrl}
              at={it.createdAt}
              html={is.bodyHTML}
              canEdit={is.can.update}
              reactions={is.reactions}
              canReact={is.can.react} author={it.author} quoteTo={`comment:${it.repo}#${it.number}`}
            />
            <Events is={is} />
            <CommentBox item={it} canClose={is.can.close} canReopen={is.can.reopen} />
          </div>
          {!narrow && <Side is={is} />}
        </div>
        {narrow && (
          <DetailBar>
            <button type="button" className="btn" onClick={toComment}>
              <CommentIcon size={16} /> Comment
            </button>
            {it.state === "OPEN" && is.can.close && (
              <button type="button" className="btn" disabled={busy > 0} onClick={() => void run({ op: "close", reason: "COMPLETED" })}>
                <IssueClosedIcon size={16} className="color-fg-done" /> Close
              </button>
            )}
            {it.state !== "OPEN" && is.can.reopen && (
              <button type="button" className="btn" disabled={busy > 0} onClick={() => void run({ op: "reopen" })}>
                <IssueReopenedIcon size={16} className="color-fg-open" /> Reopen
              </button>
            )}
          </DetailBar>
        )}
      </article>
    </WritesContext.Provider>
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
          <Comment
            key={e.id}
            repo={it.repo}
            id={e.id}
            actor={e.actor}
            avatarUrl={e.actorAvatarUrl}
            at={e.at}
            html={e.bodyHTML ?? ""}
            association={e.association}
            edited={e.edited}
            canEdit={e.canEdit}
            canDelete={e.canDelete}
            reactions={e.reactions}
            canReact={is.can.react} author={it.author} quoteTo={`comment:${it.repo}#${it.number}`}
          />
        ) : (
          <EventRow key={e.id} e={e} repo={it.repo} />
        ),
      )}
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

export function Pill({ value, color }: { value: string; color?: string }) {
  const c = colors[color ?? ""] ?? "neutral";
  return <span className={`pill pill-${c}`}>{value}</span>;
}

const ids = (os: Option[]) => os.map((o) => o.id);

function Side({ is }: { is: Issue }) {
  const it = is.item;
  const { run } = useWrites();
  const [open, setOpen] = useState<string | null>(null);
  const toggle = (k: string) => () => setOpen((o) => (o === k ? null : k));
  const close = () => setOpen(null);
  const pct = is.subTotal ? Math.round((is.subDone / is.subTotal) * 100) : 0;
  const subs = is.subIssues;
  return (
    <aside className="issue-side">
      <SideSection title="Assignees" onEdit={is.can.assign ? toggle("assignees") : undefined} editing={open === "assignees"}>
        {open === "assignees" && (
          <Picker
            repo={it.repo}
            kind="assignees"
            title="Assign up to 10 people"
            chosen={(o) => it.assignees.includes(o.name)}
            onChange={(add, remove) => void run({ op: "assignees", add: ids(add), remove: ids(remove) })}
            onClose={close}
          />
        )}
        {it.assignees.length ? (
          it.assignees.map((a) => (
            <div key={a} className="side-person">
              <Avatar login={a} /> <Person login={a} className="gh-person is-plain" />
            </div>
          ))
        ) : (
          <span className="color-fg-muted">No one assigned</span>
        )}
      </SideSection>
      <SideSection title="Labels" onEdit={is.can.label ? toggle("labels") : undefined} editing={open === "labels"}>
        {open === "labels" && (
          <Picker
            repo={it.repo}
            kind="labels"
            title="Apply labels to this issue"
            chosen={(o) => it.labels.some((l) => l.name === o.name)}
            onChange={(add, remove) => void run({ op: "labels", add: ids(add), remove: ids(remove) })}
            onClose={close}
          />
        )}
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
      <SideSection title="Type" onEdit={is.can.type ? toggle("type") : undefined} editing={open === "type"}>
        {open === "type" && (
          <Picker
            repo={it.repo}
            kind="types"
            title="Set the issue type"
            chosen={(o) => o.name === is.type}
            onPick={(o) => o.name !== is.type && void run({ op: "type", target: o.id })}
            onClear={is.type ? () => void run({ op: "type" }) : undefined}
            clearLabel="No type"
            onClose={close}
          />
        )}
        {is.type ? <Pill value={is.type} color={is.typeColor} /> : <span className="color-fg-muted">No type</span>}
      </SideSection>
      <Projects is={is} open={open} toggle={toggle} close={close} />
      <SideSection title="Milestone" onEdit={is.can.milestone ? toggle("milestone") : undefined} editing={open === "milestone"}>
        {open === "milestone" && (
          <Picker
            repo={it.repo}
            kind="milestones"
            title="Set the milestone"
            chosen={(o) => o.name === is.milestone}
            onPick={(o) => o.name !== is.milestone && void run({ op: "milestone", target: o.id })}
            onClear={is.milestone ? () => void run({ op: "milestone" }) : undefined}
            clearLabel="No milestone"
            onClose={close}
          />
        )}
        {is.milestone ? <span>{is.milestone}</span> : <span className="color-fg-muted">No milestone</span>}
      </SideSection>
      <SideSection title="Relationships" onEdit={is.can.update ? toggle("parent") : undefined} editing={open === "parent"}>
        {open === "parent" && (
          <IssueFinder
            repo={it.repo}
            title={is.parent ? "Change the parent issue" : "Add a parent issue"}
            not={[it.id, ...subs.map((s) => s.id ?? "")]}
            onPick={(r) => void run({ op: "parent", target: r.id })}
            onClose={close}
          />
        )}
        {is.parent ? (
          <div className="side-rel">
            <span className="color-fg-muted f6 d-flex">
              <span className="flex-auto">Parent issue</span>
              {is.can.update && is.parent.id && (
                <button type="button" className="btn-octicon" aria-label="Remove the parent issue" onClick={() => void run({ op: "parent", remove: [is.parent!.id!] })}>
                  <XIcon size={14} />
                </button>
              )}
            </span>
            <RefLink r={is.parent} />
          </div>
        ) : (
          <span className="color-fg-muted">None yet</span>
        )}
      </SideSection>
      {(is.subTotal > 0 || is.can.update) && (
        <SideSection title={is.subTotal > 0 ? `Sub-issues ${is.subDone} of ${is.subTotal}` : "Sub-issues"}>
          {is.subTotal > 0 && (
            <div className="sub-bar" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label="Sub-issues done">
              <span style={{ width: `${pct}%` }} />
            </div>
          )}
          {subs.map((r, i) => (
            <div key={`${r.repo}#${r.number}`} className="side-rel side-sub">
              <RefLink r={r} />
              {is.can.update && r.id && (
                <span className="side-sub-tools">
                  <button type="button" className="btn-octicon" aria-label={`Move ${r.title} up`} disabled={i === 0}
                    onClick={() => void run({ op: "moveSub", target: r.id, before: subs[i - 1].id })}>
                    <ArrowUpIcon size={14} />
                  </button>
                  <button type="button" className="btn-octicon" aria-label={`Move ${r.title} down`} disabled={i === subs.length - 1}
                    onClick={() => void run({ op: "moveSub", target: r.id, after: subs[i + 1].id })}>
                    <ArrowDownIcon size={14} />
                  </button>
                  <button type="button" className="btn-octicon" aria-label={`Remove ${r.title}`} onClick={() => void run({ op: "removeSub", target: r.id })}>
                    <XIcon size={14} />
                  </button>
                </span>
              )}
            </div>
          ))}
          {subs.length < is.subTotal && (
            <a className="f6" href={githubURL(it)} target="_blank" rel="noreferrer">
              {is.subTotal - subs.length} more on GitHub
            </a>
          )}
          {is.can.update && (
            <span className="d-block mt-2 side-anchor">
              <button type="button" className="btn btn-sm" aria-expanded={open === "sub"} onClick={toggle("sub")}>
                <PlusIcon /> Add sub-issue
              </button>
              {open === "sub" && (
                <IssueFinder
                  repo={it.repo}
                  title="Add a sub-issue"
                  not={[it.id, is.parent?.id ?? "", ...subs.map((s) => s.id ?? "")]}
                  onPick={(r) => void run({ op: "addSub", target: r.id })}
                  onClose={close}
                />
              )}
            </span>
          )}
        </SideSection>
      )}
      <FollowSections f={is.following} repo={it.repo} number={it.number} pr={false} onSubscribe={(on) => void run({ op: "subscribe", undo: !on })} />
    </aside>
  );
}

function Projects({ is, open, toggle, close }: { is: Issue; open: string | null; toggle: (k: string) => () => void; close: () => void }) {
  const it = is.item;
  const { run } = useWrites();
  const writable = !is.projectsUnread && !is.projectsReadOnly;
  return (
    <SideSection title="Projects" onEdit={writable ? toggle("projects") : undefined} editing={open === "projects"}>
      {open === "projects" && (
        <Picker
          repo={it.repo}
          kind="projects"
          title="Add to a project"
          chosen={(o) => is.projects.some((p) => p.projectId === o.id)}
          only={(o) => !is.projects.some((p) => p.projectId === o.id)}
          onPick={(o) => void run({ op: "addProject", target: o.id })}
          onClose={close}
        />
      )}
      {is.projectsUnread ? (
        <span className="color-fg-muted f6">
          The token cannot read Projects. Run <code>gh auth refresh -s read:project</code>.
        </span>
      ) : is.projects.length ? (
        is.projects.map((p) => <ProjectBox key={p.itemId || p.project} p={p} writable={writable} open={open} toggle={toggle} repo={it.repo} />)
      ) : (
        <span className="color-fg-muted">None yet</span>
      )}
      {is.projectsReadOnly && (
        <p className="color-fg-muted f6 mt-2 mb-0">
          To change them, run <code>gh auth refresh -s project</code>.
        </p>
      )}
    </SideSection>
  );
}

// ProjectBox is the issue's place in a Project: its fields' values, and
// its single select fields set from their options.
function ProjectBox(props: { p: ProjectItem; writable: boolean; repo: string; open: string | null; toggle: (k: string) => () => void }) {
  const { p, writable, repo, open, toggle } = props;
  const { run } = useWrites();
  const key = `fields:${p.itemId}`;
  const editing = open?.startsWith(key) ?? false;
  const fields = useQuery({
    queryKey: ["options", repo, "fields", p.projectId],
    queryFn: () => api.options(repo, "fields", p.projectId),
    enabled: editing && !!p.projectId,
    staleTime: 5 * 60_000,
  });
  // the single select fields, each once, in the Project's order
  const selects = [...new Map((fields.data?.options ?? []).map((o) => [o.fieldId, o.field])).entries()];
  const set = (fieldId: string, option?: string) => run({ op: "setField", target: p.projectId, item: p.itemId, field: fieldId, option });
  return (
    <div className="side-project">
      <div className="d-flex">
        <a href={p.url} target="_blank" rel="noreferrer" className="Link--primary text-bold flex-auto">
          {p.project}
        </a>
        {writable && p.itemId && (
          <button type="button" className="btn-octicon" aria-label={`Edit the fields of ${p.project}`} aria-expanded={editing} onClick={toggle(key)}>
            <PencilIcon size={14} />
          </button>
        )}
      </div>
      {!editing &&
        p.fields.map((f) => (
          <div key={f.field} className="side-field">
            <span className="color-fg-muted">{f.field}</span>
            {f.color ? <Pill value={f.value} color={f.color} /> : <span>{f.value}</span>}
          </div>
        ))}
      {editing && fields.isPending && <p className="color-fg-muted f6 mb-0">Loading…</p>}
      {editing && fields.isError && <p className="color-fg-danger f6 mb-0">{fields.error.message}</p>}
      {editing &&
        selects.map(([fieldId, name]) => {
          const now = p.fields.find((f) => f.fieldId === fieldId);
          const k = `${key}:${fieldId}`;
          return (
            <div key={fieldId} className="side-field side-anchor">
              <span className="color-fg-muted">{name}</span>
              <button type="button" className="btn-link" aria-label={`Set ${name}`} aria-expanded={open === k} onClick={toggle(k)}>
                {now ? <Pill value={now.value} color={now.color} /> : <span className="color-fg-muted">Choose…</span>}
              </button>
              {open === k && (
                <Picker
                  repo={repo}
                  kind="fields"
                  q={p.projectId}
                  title={name ?? ""}
                  chosen={(o) => o.id === now?.optionId}
                  only={(o) => o.fieldId === fieldId}
                  onPick={(o) => o.id !== now?.optionId && void set(fieldId ?? "", o.id)}
                  onClear={now ? () => void set(fieldId ?? "") : undefined}
                  clearLabel={`No ${name}`}
                  onClose={() => toggle(key)()}
                />
              )}
            </div>
          );
        })}
    </div>
  );
}
