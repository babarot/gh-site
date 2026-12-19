import {
  ArrowDownIcon,
  ArrowUpIcon,
  CommentIcon,
  CopyIcon,
  CrossReferenceIcon,
  EyeIcon,
  GearIcon,
  GitBranchIcon,
  GitCommitIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  IssueReopenedIcon,
  IssueTrackedByIcon,
  IssueTracksIcon,
  KebabHorizontalIcon,
  LinkExternalIcon,
  LinkIcon,
  LockIcon,
  MilestoneIcon,
  PencilIcon,
  PersonIcon,
  PinIcon,
  PlusIcon,
  QuoteIcon,
  RepoPushIcon,
  SkipIcon,
  SmileyIcon,
  TagIcon,
  TrashIcon,
  TriangleDownIcon,
  UnlockIcon,
  XIcon,
} from "@primer/octicons-react";
import { FollowSections } from "./Following";
import { DetailBar, SideFold, toComment, useNarrow } from "./Narrow";
import { Avatar } from "./Avatar";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { Link, Navigate, useParams } from "react-router";
import { api } from "./api";
import { addToDraft, dropDraft, readDraft, useDraft } from "./drafts";
import { Editor } from "./Editor";
import type { Issue, IssueEvent, IssueRef, IssueWrite, Option, ProjectItem, PullWrite, Reaction } from "./gen/server";
import { useReadOnOpen } from "./unread";
import { githubURL, ItemLink, LabelChip, StateIcon } from "./ItemRow";
import { Blank } from "./ListPage";
import { Markdown } from "./Markdown";
import { IssueFinder, Picker, Popover } from "./Picker";
import { ago } from "./time";

// refreshEvery is how often an issue on screen asks the server again: as
// often as the server reads it from GitHub again.
const refreshEvery = 60_000;

export function issueKey(repo: string, number: number) {
  return ["issue", `${repo}#${number}`] as const;
}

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
  if (issue.isPending) return <p className="color-fg-muted p-3">Loading…</p>;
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

// A change asked of the issue or pull request: what IssueWrite holds
// besides the issue, and what only a pull request's write has.
export type Change = Omit<IssueWrite, "repo" | "number" | "id"> & Omit<Partial<PullWrite>, "repo" | "number" | "id">;

// Written is what a write answers with: what of it was not made.
export type Written = { warning?: string; unmade?: string[] };

export type Writes = {
  // run makes a change, draws the issue as GitHub answered, and gives it
  // back; null when nothing of it was made.
  run: (c: Change) => Promise<Written | null>;
  busy: boolean;
};

export const WritesContext = createContext<Writes>({ run: async () => null, busy: false });

export function useWrites() {
  return useContext(WritesContext);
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
              <b className="color-fg-default">{it.author}</b> opened {ago(it.createdAt)} · {it.comments}{" "}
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

// Title is the issue's title, edited in place.
export function Title({ item: it, canUpdate }: { item: Issue["item"]; canUpdate: boolean }) {
  const { run } = useWrites();
  const [editing, setEditing] = useState(false);
  const [title, setTitle] = useState(it.title);
  const save = async () => {
    const t = title.trim();
    if (!t || t === it.title) return setEditing(false);
    if (await run({ op: "title", title: t })) setEditing(false);
  };
  if (editing)
    return (
      <form
        className="issue-title-edit"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <input className="form-control flex-auto" aria-label="Title" value={title} autoFocus onChange={(e) => setTitle(e.target.value)} />
        <button className="btn btn-sm btn-primary" type="submit" disabled={!title.trim()}>
          Save
        </button>
        <button className="btn btn-sm" type="button" onClick={() => setEditing(false)}>
          Cancel
        </button>
      </form>
    );
  return (
    <h1 className="issue-title">
      {it.title} <span className="color-fg-muted text-normal">#{it.number}</span>
      {canUpdate && (
        <button
          type="button"
          className="btn-octicon ml-1 v-align-middle"
          aria-label="Edit title"
          onClick={() => {
            setTitle(it.title);
            setEditing(true);
          }}
        >
          <PencilIcon />
        </button>
      )}
    </h1>
  );
}

// Comment is the issue's body, or a comment: edited in place, deleted with
// a second click, and reacted to.
export function Comment(props: {
  repo: string;
  id: string;
  body?: boolean;
  actor: string;
  at: string;
  html: string;
  association?: string;
  // author is the issue's or pull request's: a comment by them says so
  author?: string;
  // quoteTo is the draft a quote of the comment goes to
  quoteTo?: string;
  edited?: boolean;
  canEdit?: boolean;
  canDelete?: boolean;
  reactions?: Reaction[];
  canReact?: boolean;
}) {
  const { repo, id, body, actor, at, html, association, author, quoteTo, edited, canEdit, canDelete, reactions = [], canReact } = props;
  const { run } = useWrites();
  const draftKey = `edit:${id}`;
  const [editing, setEditing] = useState(() => readDraft(draftKey) !== null);
  const [deleting, setDeleting] = useState(false);
  const [menu, setMenu] = useState(false);
  const [copied, setCopied] = useState(false);
  const role = roleOf(actor, author, association);
  const pick = (f: () => void) => () => {
    setMenu(false);
    f();
  };
  const copy = () =>
    void navigator.clipboard?.writeText(location.origin + location.pathname + (body ? "" : `#${id}`)).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  const quote = async () => {
    if (!quoteTo) return;
    let text: string;
    try {
      text = (await api.source(id)).body;
    } catch {
      // what GitHub drew, when the Markdown cannot be read
      text = new DOMParser().parseFromString(html, "text/html").body.textContent ?? "";
    }
    addToDraft(quoteTo, text.trim().replace(/^/gm, "> ") + "\n\n");
    const box = document.querySelector<HTMLTextAreaElement>(".comment-box textarea");
    box?.scrollIntoView({ block: "center" });
    box?.focus();
  };
  return (
    <div className="tl-comment" id={body ? undefined : id}>
      <div className="tl-comment-head">
        <Avatar login={actor} />
        <b>{actor || "ghost"}</b>
        {actor.endsWith("[bot]") && <span className="lbl">Bot</span>}
        <span className="color-fg-muted">commented {ago(at)}</span>
        {edited && <span className="color-fg-muted">· edited</span>}
        <span className="flex-auto" />
        {copied && <span className="color-fg-muted f6">Copied</span>}
        {role && <span className="lbl">{role}</span>}
        <span className="side-anchor">
          <button type="button" className="btn-octicon" aria-label="Comment actions" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
            <KebabHorizontalIcon size={16} />
          </button>
          {menu && (
            <Popover title="Comment" onClose={() => setMenu(false)}>
              <button type="button" className="picker-item" onClick={pick(copy)}>
                <LinkIcon size={14} /> Copy link
              </button>
              {quoteTo && (
                <button type="button" className="picker-item" onClick={pick(() => void quote())}>
                  <QuoteIcon size={14} /> Quote reply
                </button>
              )}
              {canEdit && !editing && (
                <button type="button" className="picker-item" onClick={pick(() => setEditing(true))}>
                  <PencilIcon size={14} /> {body ? "Edit the description" : "Edit comment"}
                </button>
              )}
              {canDelete && !body && (
                <button type="button" className="picker-item color-fg-danger" onClick={pick(() => setDeleting(true))}>
                  <TrashIcon size={14} /> Delete comment
                </button>
              )}
            </Popover>
          )}
        </span>
      </div>
      {deleting && (
        <div className="flash flash-warn tl-confirm">
          <span className="flex-auto">Delete this comment?</span>
          <button
            type="button"
            className="btn btn-sm btn-danger"
            onClick={() => void run({ op: "deleteComment", target: id }).then((ok) => ok || setDeleting(false))}
          >
            Delete
          </button>
          <button type="button" className="btn btn-sm" onClick={() => setDeleting(false)}>
            Cancel
          </button>
        </div>
      )}
      <div className="tl-comment-body">
        {editing ? (
          <EditBody repo={repo} id={id} draftKey={draftKey} body={body} onDone={() => setEditing(false)} />
        ) : (
          <Markdown html={html} />
        )}
        {(reactions.length > 0 || canReact) && !editing && <Reactions subject={id} reactions={reactions} canReact={!!canReact} />}
      </div>
    </div>
  );
}

// roleOf is what a comment's author is to the thread: its author, or what
// GitHub says they are to the repository.
function roleOf(actor: string, author?: string, association?: string): string {
  if (author && actor === author) return "Author";
  switch (association) {
    case "OWNER":
      return "Owner";
    case "MEMBER":
      return "Member";
    case "COLLABORATOR":
      return "Collaborator";
    case "CONTRIBUTOR":
    case "FIRST_TIME_CONTRIBUTOR":
      return "Contributor";
  }
  return "";
}

// EditBody edits the Markdown of the issue's body or a comment, read from
// GitHub when no draft is kept.
function EditBody(props: { repo: string; id: string; draftKey: string; body?: boolean; onDone: () => void }) {
  const { repo, id, draftKey, body, onDone } = props;
  const { run, busy } = useWrites();
  const kept = readDraft(draftKey);
  const source = useQuery({ queryKey: ["source", id], queryFn: () => api.source(id), enabled: kept === null, staleTime: 0, gcTime: 0 });
  if (kept === null && source.isPending) return <p className="color-fg-muted f6">Loading…</p>;
  if (kept === null && source.isError) return <p className="color-fg-danger f6">Could not read it: {source.error.message}</p>;
  return <EditForm repo={repo} draftKey={draftKey} initial={source.data?.body ?? ""} busy={busy} onCancel={() => (dropDraft(draftKey), onDone())}
    onSave={async (text) => (await run(body ? { op: "body", body: text } : { op: "editComment", target: id, body: text })) && (dropDraft(draftKey), onDone())} />;
}

function EditForm(props: { repo: string; draftKey: string; initial: string; busy: boolean; onCancel: () => void; onSave: (text: string) => Promise<unknown> }) {
  const { repo, draftKey, initial, busy, onCancel, onSave } = props;
  const [text, setText] = useDraft(draftKey, initial);
  const sending = useSending();
  const save = () => void sending.run(() => onSave(text));
  return (
    <div>
      <Editor repo={repo} value={text} onChange={setText} onSubmit={save} label="Edit" autoFocus rows={10} readOnly={sending.on} />
      <div className="editor-foot">
        <button type="button" className="btn btn-sm" disabled={sending.on} onClick={onCancel}>
          Cancel
        </button>
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on} onClick={save}>
          Update
        </button>
      </div>
    </div>
  );
}

// useSending is whether something is being sent: run sends once, and
// does nothing while it is sending.
export function useSending() {
  const busy = useRef(false);
  const [on, setOn] = useState(false);
  const run = async (f: () => Promise<unknown>) => {
    if (busy.current) return;
    busy.current = true;
    setOn(true);
    try {
      await f();
    } finally {
      busy.current = false;
      setOn(false);
    }
  };
  return { on, run };
}

// emoji are the reactions GitHub has, in its order.
const emoji: [string, string][] = [
  ["THUMBS_UP", "👍"],
  ["THUMBS_DOWN", "👎"],
  ["LAUGH", "😄"],
  ["HOORAY", "🎉"],
  ["CONFUSED", "😕"],
  ["HEART", "❤️"],
  ["ROCKET", "🚀"],
  ["EYES", "👀"],
];

function Reactions({ subject, reactions, canReact }: { subject: string; reactions: Reaction[]; canReact: boolean }) {
  const { run } = useWrites();
  const [open, setOpen] = useState(false);
  const mine = (c: string) => reactions.some((r) => r.content === c && r.mine);
  const toggle = (content: string) => void run({ op: "react", target: subject, content, undo: mine(content) });
  return (
    <div className="reactions">
      {reactions.map((r) => (
        <button
          key={r.content}
          type="button"
          className={`reaction${r.mine ? " reaction-mine" : ""}`}
          aria-pressed={r.mine}
          aria-label={`${r.content.toLowerCase().replace("_", " ")}: ${r.count}`}
          disabled={!canReact}
          onClick={() => toggle(r.content)}
        >
          {emoji.find(([c]) => c === r.content)?.[1] ?? r.content} {r.count}
        </button>
      ))}
      {canReact && (
        <span className="reaction-add">
          <button type="button" className="reaction" aria-label="Add a reaction" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            <SmileyIcon size={14} />
          </button>
          {open && (
            <Popover title="Reactions" onClose={() => setOpen(false)}>
              <div className="reaction-palette">
                {emoji.map(([c, e]) => (
                  <button
                    key={c}
                    type="button"
                    className={`reaction${mine(c) ? " reaction-mine" : ""}`}
                    aria-label={c.toLowerCase().replace("_", " ")}
                    aria-pressed={mine(c)}
                    onClick={() => {
                      setOpen(false);
                      toggle(c);
                    }}
                  >
                    {e}
                  </button>
                ))}
              </div>
            </Popover>
          )}
        </span>
      )}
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
          <Comment
            key={e.id}
            repo={it.repo}
            id={e.id}
            actor={e.actor}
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
          <EventRow key={e.id} e={e} />
        ),
      )}
    </div>
  );
}

// CommentBox is where a comment is written, and the issue or pull request
// closed or opened again, with the comment or without.
export function CommentBox({ item: it, canClose, canReopen }: { item: Issue["item"]; canClose: boolean; canReopen: boolean }) {
  const pr = it.pr;
  const { run, busy } = useWrites();
  const key = `comment:${it.repo}#${it.number}`;
  const [text, setText, drop] = useDraft(key);
  const [menu, setMenu] = useState(false);
  const [dup, setDup] = useState(false);
  const sending = useSending();
  // the text is held as it is while it is sent, so what is dropped after is
  // what was sent
  const send = (c: Change) =>
    sending.run(async () => {
      const next = await run(text.trim() ? { ...c, body: text } : c);
      // a comment refused while the issue was closed is kept to send again
      if (next && !next.unmade?.includes("comment")) drop();
    });
  const open = it.state === "OPEN";
  const closeAs = (reason: string, label: string, sub: string, Icon: typeof SkipIcon) => (
    <button
      type="button"
      className="picker-item"
      onClick={() => {
        setMenu(false);
        if (reason === "DUPLICATE") setDup(true);
        else void send({ op: "close", reason });
      }}
    >
      <span className="picker-check">
        <Icon size={16} />
      </span>
      <span className="picker-text">
        <span className="text-bold">{label}</span>
        <span className="picker-desc">{sub}</span>
      </span>
    </button>
  );
  return (
    <div className="comment-box">
      <Editor
        repo={it.repo}
        value={text}
        onChange={setText}
        label="Comment"
        readOnly={sending.on}
        onSubmit={() => text.trim() && void send({ op: "comment" })}
      />
      <div className="editor-foot">
        {open && canClose && pr && (
          <button type="button" className="btn btn-sm" disabled={busy || sending.on} onClick={() => void send({ op: "close" })}>
            <GitPullRequestClosedIcon className="color-fg-closed" /> {text.trim() ? "Close with comment" : "Close pull request"}
          </button>
        )}
        {open && canClose && !pr && (
          <span className="close-menu">
            <span className="BtnGroup">
              <button type="button" className="btn btn-sm BtnGroup-item" disabled={busy || sending.on} onClick={() => void send({ op: "close", reason: "COMPLETED" })}>
                <IssueClosedIcon className="color-fg-done" /> {text.trim() ? "Close with comment" : "Close issue"}
              </button>
              <button type="button" className="btn btn-sm BtnGroup-item" aria-label="More ways to close" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
                <TriangleDownIcon />
              </button>
            </span>
            {menu && (
              <Popover title="Close as" onClose={() => setMenu(false)}>
                {closeAs("COMPLETED", "Completed", "Done, closed, fixed, resolved", IssueClosedIcon)}
                {closeAs("NOT_PLANNED", "Not planned", "Won't fix, can't repro, stale", SkipIcon)}
                {closeAs("DUPLICATE", "Duplicate of…", "Choose the issue it duplicates", SkipIcon)}
              </Popover>
            )}
            {dup && (
              <IssueFinder
                repo={it.repo}
                title="Duplicate of"
                not={[it.id]}
                onPick={(r) => void send({ op: "close", reason: "DUPLICATE", duplicate: r.id })}
                onClose={() => setDup(false)}
              />
            )}
          </span>
        )}
        {!open && canReopen && (
          <button type="button" className="btn btn-sm" disabled={busy || sending.on} onClick={() => void send({ op: "reopen" })}>
            <IssueReopenedIcon className="color-fg-open" /> {text.trim() ? "Reopen with comment" : pr ? "Reopen pull request" : "Reopen issue"}
          </button>
        )}
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on || !text.trim()} onClick={() => void send({ op: "comment" })}>
          Comment
        </button>
      </div>
    </div>
  );
}

export function RefLink({ r }: { r: IssueRef }) {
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
export function what(e: IssueEvent): [typeof TagIcon, React.ReactNode] | null {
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
    case "MergedEvent":
      return [
        GitMergeIcon,
        <>
          merged commit <code>{e.commit}</code> into <code className="branch">{e.subject}</code>
        </>,
      ];
    case "ReadyForReviewEvent":
      return [EyeIcon, "marked this pull request as ready for review"];
    case "ConvertToDraftEvent":
      return [GitPullRequestDraftIcon, "marked this pull request as draft"];
    case "ReviewRequestedEvent":
      return [EyeIcon, e.subject ? <>requested a review from <b>{e.subject}</b></> : "requested a review"];
    case "ReviewRequestRemovedEvent":
      return [EyeIcon, e.subject ? <>removed the request for review from <b>{e.subject}</b></> : "removed a request for review"];
    case "ReviewDismissedEvent":
      return [XIcon, <>dismissed <b>{e.subject}</b>'s review</>];
    case "HeadRefForcePushedEvent":
      return [
        RepoPushIcon,
        <>
          force-pushed the branch from <code>{e.from}</code> to <code>{e.to}</code>
        </>,
      ];
    case "HeadRefDeletedEvent":
      return [GitBranchIcon, <>deleted the <code className="branch">{e.subject}</code> branch</>];
    case "BaseRefChangedEvent":
      return [
        GitBranchIcon,
        <>
          changed the base branch from <code className="branch">{e.from}</code> to <code className="branch">{e.to}</code>
        </>,
      ];
  }
  return null;
}

export function EventRow({ e }: { e: IssueEvent }) {
  const w = what(e);
  if (!w) return null;
  const [Icon, text] = w;
  return (
    <div className="tl-event">
      <span className="tl-badge">
        <Icon size={16} />
      </span>
      <div className="tl-event-text">
        <Avatar login={e.actor} size={16} /> <b>{e.actor || "ghost"}</b> {text} <span className="color-fg-muted">{ago(e.at)}</span>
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

export function Pill({ value, color }: { value: string; color?: string }) {
  const c = colors[color ?? ""] ?? "neutral";
  return <span className={`pill pill-${c}`}>{value}</span>;
}

export function SideSection(props: { title: string; onEdit?: () => void; editing?: boolean; children: React.ReactNode }) {
  const { title, onEdit, editing, children } = props;
  return (
    <section className="side-box">
      <h3 className="side-box-title">
        <span className="flex-auto">{title}</span>
        {onEdit && (
          <button type="button" className="btn-octicon" aria-label={`Edit ${title.toLowerCase()}`} aria-expanded={editing} onClick={onEdit}>
            <GearIcon size={14} />
          </button>
        )}
      </h3>
      {children}
    </section>
  );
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
              <Avatar login={a} /> {a}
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
