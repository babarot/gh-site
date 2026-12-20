import {
  CheckCircleFillIcon,
  CheckIcon,
  CircleIcon,
  CommentDiscussionIcon,
  CommentIcon,
  CopyIcon,
  DotFillIcon,
  EyeIcon,
  FileDiffIcon,
  GitBranchIcon,
  GitCommitIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  LinkExternalIcon,
  RepoPushIcon,
  SkipIcon,
  StopIcon,
  TriangleDownIcon,
  XCircleFillIcon,
  XIcon,
} from "@primer/octicons-react";
import { FollowSections } from "../Following";
import { DetailBar, SideFold, toComment, useNarrow } from "../Narrow";
import { CommitList } from "../Commits";
import { Avatar } from "../Avatar";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";
import { Link, NavLink, useNavigate, useParams } from "react-router";
import { api, APIFailure } from "../api";
import { DiffView, PendingContext, ThreadBox } from "../Diff";
import { useDraft } from "../drafts";
import { Editor } from "../Editor";
import type { Check, IssueEvent, Option, PendingReview, Pull, PullWrite, Thread, Threads } from "../gen/server";
import { Comment } from "../item/Comment";
import { CommentBox } from "../item/CommentBox";
import { SideSection } from "../item/SideSection";
import { EventRow } from "../item/Timeline";
import { Title } from "../item/Title";
import { PendingItem } from "../item/Pending";
import { type Change, useWrites, WritesContext } from "../item/writes";
import { pullKey } from "../queries";
import { useSending } from "../useSending";
import { useReadOnOpen } from "../unread";
import { githubURL, LabelChip } from "../ItemRow";
import { Blank } from "../Blank";
import { Markdown } from "../Markdown";
import { Picker } from "../Picker";
import { Popover } from "../Popover";
import { ago } from "../time";
import { BranchLink, branchURL, commitURL, Out, Person, Sha, teamURL } from "../GitHub";

// refreshEvery is how often an open pull request is read again: its checks
// and mergeability change without its updatedAt.
const refreshEvery = 60_000;

export type PullTab = "conversation" | "commits" | "checks" | "files";

// PullPage is a pull request: its conversation, its checks, or its diff.
export function PullPage({ tab }: { tab: PullTab }) {
  const { owner = "", name = "", number = "" } = useParams();
  const repo = `${owner}/${name}`;
  const n = Number(number);
  const ok = Number.isInteger(n) && n > 0;
  useReadOnOpen(repo, n);
  const pull = useQuery({
    queryKey: pullKey(repo, n),
    queryFn: () => api.pull(repo, n),
    enabled: ok,
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: true,
    refetchInterval: refreshEvery,
  });
  // the threads are read apart: on a large pull request they take longest
  const threads = useQuery({
    queryKey: ["threads", `${repo}#${n}`],
    queryFn: () => api.threads(repo, n),
    enabled: ok,
    staleTime: 0,
    refetchOnMount: "always",
  });
  if (!ok) return <Blank title="No such pull request">{number} is not a pull request number.</Blank>;
  if (pull.isPending) return <PendingItem repo={repo} number={n} pr files={tab === "files"} />;
  if (pull.isError && !pull.data)
    return (
      <div className="flash flash-error" role="alert">
        Could not read {repo}#{n}: {pull.error.message}
      </div>
    );
  return <PullView key={`${repo}#${n}`} p={pull.data} threads={threads.data} threadsError={threads.error?.message} tab={tab} />;
}

function stateOf(p: Pull): [string, string, React.ReactNode] {
  if (p.merged) return ["Merged", "state-merged", <GitMergeIcon key="i" />];
  if (p.item.state === "CLOSED") return ["Closed", "state-closed", <GitPullRequestClosedIcon key="i" />];
  if (p.item.draft) return ["Draft", "state-draft", <GitPullRequestDraftIcon key="i" />];
  return ["Open", "state-open", <GitPullRequestIcon key="i" />];
}

// Branch is a branch the pull request names: linked to its files, unless
// it may be gone (a closed pull request's head is often deleted).
function Branch({ repo, name, label, gone }: { repo: string; name: string; label?: string; gone?: boolean }) {
  if (gone) return <code className="branch">{label ?? name}</code>;
  return <BranchLink repo={repo} name={name} label={label} />;
}

// moved is what the page says of a review or merge not sent, because the
// pull request was pushed to after the page read it.
const moved = "New commits were pushed after this page read the pull request, so nothing was sent. Look at the new changes, then try again.";

function PullView({ p, threads, threadsError, tab }: { p: Pull; threads?: Threads; threadsError?: string; tab: PullTab }) {
  const it = p.item;
  const qc = useQueryClient();
  const [label, cls, icon] = stateOf(p);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(0);
  // the head whose diff is shown: kept when the pull request is pushed to,
  // until the new one is asked for
  const [diffHead, setDiffHead] = useState(p.headOid);
  const narrow = useNarrow();
  const navigate = useNavigate();
  const run = useCallback(
    async (c: Change) => {
      const key = pullKey(it.repo, it.number);
      setBusy((b) => b + 1);
      setError(null);
      // a read begun before must not draw over what the write answers
      await qc.cancelQueries({ queryKey: key });
      const w: PullWrite = {
        repo: it.repo,
        number: it.number,
        id: it.id,
        op: c.op,
        title: c.title,
        body: c.body,
        add: c.add,
        remove: c.remove,
        target: c.target,
        content: c.content,
        undo: c.undo,
        head: c.head,
        method: c.method,
        event: c.event,
        review: c.review,
        path: c.path,
        line: c.line,
        side: c.side,
        startLine: c.startLine,
        startSide: c.startSide,
      };
      const onThreads = ["thread", "reply", "resolve", "unresolve", "discard"].includes(c.op) || (c.op === "review" && !!c.review);
      try {
        const next = await api.pullWrite(w);
        qc.setQueryData(key, next);
        if (onThreads) void qc.invalidateQueries({ queryKey: ["threads", `${it.repo}#${it.number}`] });
        if (next.warning) setError(next.warning);
        return next;
      } catch (err) {
        if (err instanceof APIFailure && err.body.headMoved) {
          setError(moved);
          void qc.invalidateQueries({ queryKey: key });
        } else setError(err instanceof Error ? err.message : String(err));
        return null;
      } finally {
        setBusy((b) => b - 1);
      }
    },
    [qc, it.repo, it.number, it.id],
  );
  const open = it.state === "OPEN";
  const base = `/github.com/${it.repo}/pull/${it.number}`;
  const head = p.headRepo && p.headRepo !== it.repo ? `${p.headRepo.split("/")[0]}:${p.headRef}` : p.headRef;
  const headRepo = p.headRepo || it.repo;
  const commits = `${p.commits} ${p.commits === 1 ? "commit" : "commits"}`;
  const copy = () => {
    void navigator.clipboard?.writeText(location.origin + location.pathname).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <WritesContext.Provider value={{ run, busy: busy > 0 }}>
    <PendingContext.Provider value={threads?.pending}>
        <article className="issue">
          <header className="issue-head">
            <div className="issue-crumb color-fg-muted f6">
              <Link to={`/github.com/${it.repo}/pulls`} className="Link--secondary">
                {it.repo}
              </Link>
            </div>
            <Title item={it} canUpdate={p.can.update} />
            <div className="issue-meta">
              <span className={`state ${cls}`}>
                {icon} {label}
              </span>
              <span className="color-fg-muted f6">
                <Person login={p.merged ? p.mergedBy || it.author : it.author} />{" "}
                {p.merged ? (
                  <>
                    merged {commits} into <Branch repo={it.repo} name={p.baseRef} /> from <Branch repo={headRepo} name={p.headRef} label={head} gone /> {ago(p.mergedAt ?? it.updatedAt)}
                  </>
                ) : (
                  <>
                    wants to merge {commits} into <Branch repo={it.repo} name={p.baseRef} /> from{" "}
                    <Branch repo={headRepo} name={p.headRef} label={head} gone={it.state !== "OPEN"} />
                  </>
                )}
                {p.refreshing && " · refreshing…"}
                {busy > 0 && " · saving…"}
              </span>
              <span className="flex-auto" />
              {open && tab !== "files" && !narrow && <ReviewButton p={p} head={p.headOid} pending={threads?.pending} />}
              <button className="btn btn-sm" type="button" onClick={copy}>
                <CopyIcon size={14} /> {copied ? "Copied" : "Copy link"}
              </button>
              <a className="btn btn-sm" href={githubURL(it)} target="_blank" rel="noreferrer">
                <LinkExternalIcon size={14} /> GitHub
              </a>
            </div>
            {narrow && (
              <SideFold labels={it.labels} assignees={it.assignees} reviewers={p.reviewers.map((r) => ({ name: r.team ? `${it.repo.split("/")[0]}/${r.login}` : r.login, team: r.team, avatarUrl: r.avatarUrl }))}>
                <PullSide p={p} />
              </SideFold>
            )}
            <nav className="pull-tabs" aria-label="Pull request">
              <NavLink to={base} end className="pull-tab">
                <CommentDiscussionIcon size={16} /> Conversation <span className="Counter">{it.comments}</span>
              </NavLink>
              <NavLink to={`${base}/commits`} className="pull-tab">
                <GitCommitIcon size={16} /> Commits <span className="Counter">{p.commits}</span>
              </NavLink>
              <NavLink to={`${base}/checks`} className="pull-tab">
                <CheckIcon size={16} /> Checks <span className="Counter">{p.checks.total}</span>
              </NavLink>
              <NavLink to={`${base}/files`} className="pull-tab">
                <FileDiffIcon size={16} /> Files changed <span className="Counter">{p.changedFiles}</span>
              </NavLink>
              <span className="flex-auto" />
              <span className="f6 pull-stat">
                <span className="color-fg-success">+{p.additions.toLocaleString("en-US")}</span>{" "}
                <span className="color-fg-danger">−{p.deletions.toLocaleString("en-US")}</span>
              </span>
            </nav>
          </header>
          {error && (
            <div className="flash flash-error mb-3 d-flex" role="alert">
              <span className="flex-auto">{error}</span>
              <button type="button" className="btn-octicon" aria-label="Dismiss" onClick={() => setError(null)}>
                <XIcon />
              </button>
            </div>
          )}
          {tab === "conversation" && (
            <div className="issue-grid">
              <div className="issue-main">
                <Comment
                  repo={it.repo}
                  id={it.id}
                  body
                  actor={it.author}
                  avatarUrl={it.authorAvatarUrl}
                  at={it.createdAt}
                  html={p.bodyHTML}
                  canEdit={p.can.update}
                  reactions={p.reactions}
                  canReact={p.can.react} author={it.author} quoteTo={`comment:${it.repo}#${it.number}`}
                />
                <PullEvents p={p} threads={threads?.threads ?? []} />
                {threadsError && <p className="color-fg-danger f6">Could not read the review comments: {threadsError}</p>}
                <MergeBox p={p} base={base} />
                <CommentBox item={it} canClose={p.can.close && !p.merged} canReopen={p.can.reopen && !p.merged} />
              </div>
              {!narrow && <PullSide p={p} />}
            </div>
          )}
          {tab === "commits" && <CommitList p={p} />}
          {tab === "checks" && <ChecksList p={p} />}
          {tab === "files" && (
            <DiffView
              p={p}
              threads={threads?.threads}
              pending={threads?.pending}
              head={diffHead}
              onHead={setDiffHead}
              review={open && !narrow && <ReviewButton p={p} head={diffHead} pending={threads?.pending} />}
            />
          )}
          {narrow && (
            <DetailBar>
              <button
                type="button"
                className="btn"
                onClick={() => {
                  if (tab !== "conversation") navigate(base);
                  setTimeout(toComment);
                }}
              >
                <CommentIcon size={16} /> Comment
              </button>
              {open && <ReviewButton p={p} head={tab === "files" ? diffHead : p.headOid} pending={threads?.pending} plain />}
              {open && (
                <button
                  type="button"
                  className={`btn${["CLEAN", "HAS_HOOKS", "UNSTABLE"].includes(p.mergeState) && p.can.merge ? " btn-primary" : ""}`}
                  disabled={it.draft}
                  onClick={() => {
                    if (tab !== "conversation") navigate(base);
                    setTimeout(() => document.getElementById("merge-box")?.scrollIntoView({ block: "center" }));
                  }}
                >
                  <GitMergeIcon size={16} /> Merge
                </button>
              )}
            </DetailBar>
          )}
        </article>
    </PendingContext.Provider>
    </WritesContext.Provider>
  );
}

const events: [string, string, string][] = [
  ["COMMENT", "Comment", "Submit general feedback without explicit approval."],
  ["APPROVE", "Approve", "Submit feedback and approve merging these changes."],
  ["REQUEST_CHANGES", "Request changes", "Submit feedback that must be addressed before merging."],
];

// ReviewButton sends a review of the commit head: the one the page shows.
// ReviewButton opens the form to finish a review; plain beside a button
// that is the main one.
function ReviewButton({ p, head, pending, plain }: { p: Pull; head: string; pending?: PendingReview; plain?: boolean }) {
  const it = p.item;
  const { run, busy } = useWrites();
  const [open, setOpen] = useState(false);
  // the head the review is of: the one shown when the form was opened
  const [seen, setSeen] = useState(head);
  const [text, setText, drop] = useDraft(`review:${it.repo}#${it.number}`);
  const [event, setEvent] = useState("COMMENT");
  const sending = useSending();
  // GitHub takes neither from the pull request's author
  const own = p.mine;
  // the pending review's comments say something already
  const needsText = event !== "APPROVE" && !pending;
  const submit = () =>
    void sending.run(async () => {
      const next = await run({ op: "review", review: pending?.id, event, body: text.trim() ? text : undefined, head: seen });
      if (next) {
        drop();
        setOpen(false);
      }
    });
  return (
    <span className="review-anchor">
      <button
        type="button"
        className={`btn btn-sm${plain ? "" : " btn-primary"}`}
        aria-expanded={open}
        onClick={() => {
          if (!open) setSeen(head);
          setOpen((o) => !o);
        }}
      >
        Review<span className="review-more"> changes</span>
        {pending ? ` (${pending.comments})` : ""} <TriangleDownIcon />
      </button>
      {open && (
        <Popover title="Finish your review" onClose={() => setOpen(false)}>
          <div className="review-form">
            <Editor repo={it.repo} value={text} onChange={setText} label="Review" rows={5} readOnly={sending.on} />
            <fieldset className="review-events">
              {events.map(([value, label, desc]) => {
                const off = own && value !== "COMMENT";
                return (
                  <label key={value} className={`review-event${off ? " color-fg-muted" : ""}`}>
                    <input type="radio" name="review-event" value={value} checked={event === value} disabled={off} onChange={() => setEvent(value)} />
                    <span>
                      <b>{label}</b>
                      <span className="d-block f6 color-fg-muted">{off ? "You cannot do this to your own pull request." : desc}</span>
                    </span>
                  </label>
                );
              })}
            </fieldset>
            {pending && (
              <p className="f6 color-fg-muted mt-2 mb-0">
                Your {pending.comments} pending {pending.comments === 1 ? "comment is" : "comments are"} sent with it.
              </p>
            )}
            {seen !== head && (
              <p className="flash flash-warn f6 mt-2 mb-0">
                New commits were pushed since this form was opened. The review is of <code>{seen.slice(0, 7)}</code>, and is not sent while the
                pull request is at another commit: look at the new changes first.
              </p>
            )}
            <div className="editor-foot">
              <span className="f6 color-fg-muted flex-auto">
                Of <code>{seen.slice(0, 7)}</code>
              </span>
              <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on || (needsText && !text.trim())} onClick={submit}>
                Submit review
              </button>
            </div>
          </div>
        </Popover>
      )}
    </span>
  );
}

// PullEvents are the pull request's timeline, reviews with their comments
// on lines, and the older events read when asked.
function PullEvents({ p, threads }: { p: Pull; threads: Thread[] }) {
  const it = p.item;
  const [older, setOlder] = useState<IssueEvent[]>([]);
  const [before, setBefore] = useState(p.timeline.before ?? "");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    setOlder([]);
    setBefore(p.timeline.before ?? "");
  }, [p.timeline.before]);
  // GitHub closes a pull request as it merges it: the merge says it
  const read = [...older, ...p.timeline.events];
  const hidden = p.timeline.total - read.length;
  const events = read.filter((e) => !(p.merged && e.kind === "ClosedEvent"));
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
      {events.map((e) => {
        switch (e.kind) {
          case "IssueComment":
            return (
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
                canReact={p.can.react} author={it.author} quoteTo={`comment:${it.repo}#${it.number}`}
              />
            );
          case "PullRequestReview":
            return <Review key={e.id} e={e} threads={threads.filter((t) => t.review === e.id)} />;
          case "PullRequestCommit":
            return (
              <div key={e.id} className="tl-event tl-commit">
                <span className="tl-badge">
                  <GitCommitIcon size={16} />
                </span>
                <div className="tl-event-text">
                  <Person login={e.actor} /> <span className="Link--primary">{e.commitTitle}</span>{" "}
                  <Sha href={e.commitUrl || commitURL(it.repo, e.commit ?? "")} oid={e.commit ?? ""} />
                </div>
              </div>
            );
        }
        return <EventRow key={e.id} e={e} repo={it.repo} />;
      })}
    </div>
  );
}

const reviewWords: Record<string, [string, typeof CheckIcon, string]> = {
  APPROVED: ["approved these changes", CheckIcon, "tl-badge-success"],
  CHANGES_REQUESTED: ["requested changes", StopIcon, "tl-badge-danger"],
  COMMENTED: ["reviewed", EyeIcon, ""],
  DISMISSED: ["reviewed (dismissed)", EyeIcon, ""],
};

// Review is a review: what it said, and its comments on lines.
function Review({ e, threads }: { e: IssueEvent; threads: Thread[] }) {
  const [words, Icon, cls] = reviewWords[e.state ?? ""] ?? ["reviewed", EyeIcon, ""];
  return (
    <div className="tl-review">
      <div className="tl-event">
        <span className={`tl-badge ${cls}`}>
          <Icon size={16} />
        </span>
        <div className="tl-event-text">
          <Avatar login={e.actor} src={e.actorAvatarUrl} size={16} /> <Person login={e.actor} bot={!!e.actorAvatarUrl} /> {words} <span className="color-fg-muted">{ago(e.at)}</span>
        </div>
      </div>
      {(e.bodyHTML || threads.length > 0) && (
        <div className="tl-review-body">
          {e.bodyHTML && <Markdown html={e.bodyHTML} />}
          {threads.map((t) => (
            <ThreadBox key={t.id} t={t} hunk />
          ))}
          {e.threads && e.threads > 0 && threads.length === 0 ? (
            <p className="color-fg-muted f6 m-0">
              {e.threads} {e.threads === 1 ? "comment" : "comments"} on lines
            </p>
          ) : null}
        </div>
      )}
    </div>
  );
}

// checkState is how a check went, as one word and its icon.
function checkState(c: Check): ["success" | "failure" | "pending" | "skipped", React.ReactNode] {
  const s = c.conclusion || c.status || "";
  switch (s) {
    case "SUCCESS":
      return ["success", <CheckCircleFillIcon key="i" className="color-fg-success" />];
    case "FAILURE":
    case "ERROR":
    case "TIMED_OUT":
    case "CANCELLED":
    case "ACTION_REQUIRED":
    case "STARTUP_FAILURE":
      return ["failure", <XCircleFillIcon key="i" className="color-fg-danger" />];
    case "NEUTRAL":
    case "SKIPPED":
    case "STALE":
      return ["skipped", <SkipIcon key="i" className="color-fg-muted" />];
  }
  return ["pending", <DotFillIcon key="i" className="color-fg-attention" />];
}

const checkOrder = { failure: 0, pending: 1, success: 2, skipped: 3 };

function ChecksList({ p }: { p: Pull }) {
  const runs = [...p.checks.runs].sort((a, b) => checkOrder[checkState(a)[0]] - checkOrder[checkState(b)[0]]);
  if (p.checks.total === 0) return <p className="color-fg-muted p-3">No checks ran on this pull request's head commit.</p>;
  return (
    <div className="checks">
      <p className="f6 color-fg-muted">
        {summary(p)} · on <Sha href={commitURL(p.item.repo, p.headOid)} oid={p.headOid} />
      </p>
      <ul className="checks-list">
        {runs.map((c, i) => {
          const [, icon] = checkState(c);
          return (
            <li key={`${c.name}-${i}`} className="checks-row">
              {icon}
              <span className="flex-auto">
                {c.workflow && <span className="color-fg-muted">{c.workflow} / </span>}
                <b>{c.name}</b>
                {c.description && <span className="color-fg-muted"> — {c.description}</span>}
              </span>
              {c.required && <span className="lbl">Required</span>}
              {c.url && (
                <a className="f6" href={c.url} target="_blank" rel="noreferrer">
                  Details
                </a>
              )}
            </li>
          );
        })}
      </ul>
      {p.checks.total > p.checks.runs.length && (
        <p className="f6 color-fg-muted">
          {p.checks.total - p.checks.runs.length} more on <a href={`${githubURL(p.item)}/checks`}>GitHub</a>
        </p>
      )}
    </div>
  );
}

// summary says how the checks went, in GitHub's words.
function summary(p: Pull): string {
  const counts = { success: 0, failure: 0, pending: 0, skipped: 0 };
  for (const c of p.checks.runs) counts[checkState(c)[0]]++;
  if (counts.failure > 0) return `${counts.failure} failing, ${counts.success} successful, ${counts.pending} in progress`;
  if (counts.pending > 0) return `${counts.pending} in progress, ${counts.success} successful`;
  return `All checks have passed (${counts.success} successful, ${counts.skipped} skipped)`;
}

// MergeBox says whether the pull request can be merged: its reviews, its
// checks, and conflicts.
function MergeBox({ p, base }: { p: Pull; base: string }) {
  if (p.merged)
    return (
      <div className="merge-box merge-box-merged">
        <GitMergeIcon /> Merged
        {p.mergedBy && (
          <>
            {" "}
            by <Person login={p.mergedBy} className="link-inherit" />
          </>
        )}{" "}
        {p.mergedAt && ago(p.mergedAt)}
      </div>
    );
  if (p.item.state === "CLOSED")
    return (
      <div className="merge-box">
        <GitPullRequestClosedIcon /> Closed without merging
      </div>
    );
  const rows: [React.ReactNode, React.ReactNode][] = [];
  if (p.reviewDecision === "APPROVED") rows.push([<CheckCircleFillIcon key="i" className="color-fg-success" />, "Changes approved"]);
  else if (p.reviewDecision === "CHANGES_REQUESTED") rows.push([<XCircleFillIcon key="i" className="color-fg-danger" />, "Changes requested"]);
  else if (p.reviewDecision === "REVIEW_REQUIRED") rows.push([<CircleIcon key="i" className="color-fg-attention" />, "Review required"]);
  if (p.checks.total > 0) {
    const s = p.checks.state;
    const icon =
      s === "SUCCESS" ? (
        <CheckCircleFillIcon key="i" className="color-fg-success" />
      ) : s === "FAILURE" || s === "ERROR" ? (
        <XCircleFillIcon key="i" className="color-fg-danger" />
      ) : (
        <DotFillIcon key="i" className="color-fg-attention" />
      );
    rows.push([icon, <Link key="c" to={`${base}/checks`}>{summary(p)}</Link>]);
  }
  if (p.mergeable === "CONFLICTING") rows.push([<XCircleFillIcon key="i" className="color-fg-danger" />, "This branch has conflicts that must be resolved"]);
  else if (p.mergeable === "MERGEABLE") rows.push([<CheckCircleFillIcon key="i" className="color-fg-success" />, "No conflicts with the base branch"]);
  else rows.push([<DotFillIcon key="i" className="color-fg-muted" />, "Checking whether it can be merged…"]);
  if (p.mergeState === "BEHIND") rows.push([<RepoPushIcon key="i" className="color-fg-attention" />, "This branch is out of date with the base branch"]);
  return (
    <div className="merge-box" id="merge-box" aria-label="Merge status">
      {rows.map(([icon, text], i) => (
        <div key={i} className="merge-row">
          {icon} <span>{text}</span>
        </div>
      ))}
      <MergeActions p={p} />
    </div>
  );
}

const methodWords: Record<string, [string, string]> = {
  MERGE: ["Merge pull request", "Create a merge commit"],
  SQUASH: ["Squash and merge", "Squash and merge"],
  REBASE: ["Rebase and merge", "Rebase and merge"],
};

// MergeActions merge the pull request as of the head the page shows, ask
// GitHub to when it may, or mark it ready for review or a draft again.
function MergeActions({ p }: { p: Pull }) {
  const { run, busy } = useWrites();
  const methods = p.mergeMethods ?? [];
  const [method, setMethod] = useState(methods.includes(p.defaultMethod ?? "") ? p.defaultMethod! : (methods[0] ?? ""));
  const [menu, setMenu] = useState(false);
  // what is to be confirmed, of the head shown when it was chosen
  const [confirm, setConfirm] = useState<{ op: "merge" | "autoMerge"; head: string } | null>(null);
  const sending = useSending();
  const send = (c: Change) => void sending.run(() => run(c).then(() => setConfirm(null)));
  const off = busy || sending.on;
  if (p.item.draft)
    return (
      <div className="merge-actions">
        <span className="flex-auto">This pull request is still a work in progress.</span>
        {p.can.update && (
          <button type="button" className="btn btn-sm" disabled={off} onClick={() => send({ op: "ready" })}>
            Ready for review
          </button>
        )}
      </div>
    );
  const words = methodWords[method] ?? methodWords.MERGE;
  const ready = ["CLEAN", "HAS_HOOKS", "UNSTABLE"].includes(p.mergeState);
  return (
    <>
      {p.autoMerge && (
        <div className="merge-actions">
          <span className="flex-auto">
            <b>Auto-merge enabled</b>
            {p.autoMerge.by && <> by {p.autoMerge.by}</>}: it will be merged ({(methodWords[p.autoMerge.method] ?? methodWords.MERGE)[1].toLowerCase()})
            when all requirements are met.
          </span>
          {p.can.disableAutoMerge && (
            <button type="button" className="btn btn-sm" disabled={off} onClick={() => send({ op: "noAutoMerge" })}>
              Disable auto-merge
            </button>
          )}
        </div>
      )}
      {p.can.merge && methods.length > 0 && !p.autoMerge && (
        <div className="merge-actions">
          {confirm && confirm.head !== p.headOid ? (
            <>
              <span className="flex-auto" role="status">
                New commits were pushed since you chose to merge: <code>{confirm.head.slice(0, 7)}</code> is no longer the head. Look at them, then
                choose again.
              </span>
              <button type="button" className="btn btn-sm" onClick={() => setConfirm(null)}>
                OK
              </button>
            </>
          ) : confirm ? (
            <>
              <span className="flex-auto">
                {confirm.op === "merge" ? words[0] : `Enable auto-merge (${words[1].toLowerCase()})`} as of <code>{confirm.head.slice(0, 7)}</code>?
              </span>
              <button type="button" className="btn btn-sm" disabled={off} onClick={() => setConfirm(null)}>
                Cancel
              </button>
              <button type="button" className="btn btn-sm btn-primary" disabled={off} onClick={() => send({ op: confirm.op, method, head: confirm.head })}>
                {confirm.op === "merge" ? "Confirm merge" : "Confirm auto-merge"}
              </button>
            </>
          ) : (
            <>
              <span className="merge-menu">
                <span className="BtnGroup">
                  <button type="button" className={`btn btn-sm BtnGroup-item${ready ? " btn-primary" : ""}`} disabled={off} onClick={() => setConfirm({ op: "merge", head: p.headOid })}>
                    <GitMergeIcon /> {words[0]}
                  </button>
                  {methods.length > 1 && (
                    <button
                      type="button"
                      className={`btn btn-sm BtnGroup-item${ready ? " btn-primary" : ""}`}
                      aria-label="Choose how to merge"
                      aria-expanded={menu}
                      onClick={() => setMenu((m) => !m)}
                    >
                      <TriangleDownIcon />
                    </button>
                  )}
                </span>
                {menu && (
                  <Popover title="Merge method" onClose={() => setMenu(false)}>
                    {methods.map((m) => (
                      <button
                        key={m}
                        type="button"
                        className="picker-item"
                        aria-pressed={m === method}
                        onClick={() => {
                          setMethod(m);
                          setMenu(false);
                        }}
                      >
                        <span className="picker-check">{m === method && <CheckIcon />}</span>
                        <span className="picker-text text-bold">{(methodWords[m] ?? methodWords.MERGE)[1]}</span>
                      </button>
                    ))}
                  </Popover>
                )}
              </span>
              {p.autoMergeAllowed && p.can.enableAutoMerge && !ready && (
                <button type="button" className="btn btn-sm" disabled={off} onClick={() => setConfirm({ op: "autoMerge", head: p.headOid })}>
                  Enable auto-merge
                </button>
              )}
              <span className="flex-auto" />
            </>
          )}
        </div>
      )}
      {p.can.update && (
        <div className="merge-actions merge-actions-minor">
          <span className="flex-auto f6 color-fg-muted">Still in progress?</span>
          <button type="button" className="btn-link f6" disabled={off} onClick={() => send({ op: "draft" })}>
            Convert to draft
          </button>
        </div>
      )}
    </>
  );
}

const reviewerIcons: Record<string, React.ReactNode> = {
  APPROVED: <CheckIcon className="color-fg-success" aria-label="approved" />,
  CHANGES_REQUESTED: <StopIcon className="color-fg-danger" aria-label="changes requested" />,
  COMMENTED: <CommentDiscussionIcon className="color-fg-muted" aria-label="commented" />,
  DISMISSED: <CommentDiscussionIcon className="color-fg-muted" aria-label="dismissed" />,
  REQUESTED: <DotFillIcon className="color-fg-attention" aria-label="awaiting review" />,
};

const names = (os: Option[]) => os.map((o) => o.name);
const ids = (os: Option[]) => os.map((o) => o.id);

function PullSide({ p }: { p: Pull }) {
  const it = p.item;
  const owner = it.repo.split("/")[0];
  const { run } = useWrites();
  const [open, setOpen] = useState<string | null>(null);
  const toggle = (k: string) => () => setOpen((o) => (o === k ? null : k));
  const close = () => setOpen(null);
  // a review asked for is chosen; choosing one who reviewed asks again
  const asked = (o: Option) => p.reviewers.some((r) => r.state === "REQUESTED" && (r.team ? `${owner}/${r.login}` : r.login) === o.name);
  return (
    <aside className="issue-side">
      <SideSection title="Reviewers" onEdit={p.can.update && it.state === "OPEN" ? toggle("reviewers") : undefined} editing={open === "reviewers"}>
        {open === "reviewers" && (
          <Picker
            repo={it.repo}
            kind="reviewers"
            title="Request up to 15 reviewers"
            chosen={asked}
            only={(o) => o.name !== it.author}
            onChange={(add, remove) => void run({ op: "reviewers", add: names(add), remove: names(remove) })}
            onClose={close}
          />
        )}
        {p.reviewers.length === 0 ? (
          <p className="color-fg-muted f6 m-0">No reviews</p>
        ) : (
          p.reviewers.map((r) => (
            <div key={`${r.team}-${r.login}`} className="d-flex side-person">
              {(!r.team || r.avatarUrl) && <Avatar login={r.login} src={r.avatarUrl} />}
              <span className="flex-auto">
                {r.team ? (
                  <Out href={teamURL(it.repo.split("/")[0], r.login)} className="gh-person is-plain">
                    @{it.repo.split("/")[0]}/{r.login}
                  </Out>
                ) : (
                  <Person login={r.login} bot={!!r.avatarUrl} className="gh-person is-plain" />
                )}
              </span>
              {reviewerIcons[r.state]}
            </div>
          ))
        )}
      </SideSection>
      <SideSection title="Assignees" onEdit={p.can.assign ? toggle("assignees") : undefined} editing={open === "assignees"}>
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
        {(it.assignees ?? []).length === 0 ? (
          <p className="color-fg-muted f6 m-0">No one assigned</p>
        ) : (
          it.assignees.map((a) => (
            <div key={a} className="side-person">
              <Avatar login={a} /> <Person login={a} className="gh-person is-plain" />
            </div>
          ))
        )}
      </SideSection>
      <SideSection title="Labels" onEdit={p.can.label ? toggle("labels") : undefined} editing={open === "labels"}>
        {open === "labels" && (
          <Picker
            repo={it.repo}
            kind="labels"
            title="Apply labels to this pull request"
            chosen={(o) => it.labels.some((l) => l.name === o.name)}
            onChange={(add, remove) => void run({ op: "labels", add: ids(add), remove: ids(remove) })}
            onClose={close}
          />
        )}
        {(it.labels ?? []).length === 0 ? (
          <p className="color-fg-muted f6 m-0">None yet</p>
        ) : (
          <div className="side-labels">
            {it.labels.map((l) => (
              <LabelChip key={l.name} name={l.name} color={l.color} />
            ))}
          </div>
        )}
      </SideSection>
      <SideSection title="Milestone" onEdit={p.can.update ? toggle("milestone") : undefined} editing={open === "milestone"}>
        {open === "milestone" && (
          <Picker
            repo={it.repo}
            kind="milestones"
            title="Set the milestone"
            chosen={(o) => o.name === p.milestone}
            onPick={(o) => o.name !== p.milestone && void run({ op: "milestone", target: o.id })}
            onClear={p.milestone ? () => void run({ op: "milestone" }) : undefined}
            clearLabel="No milestone"
            onClose={close}
          />
        )}
        <p className={`f6 m-0${p.milestone ? "" : " color-fg-muted"}`}>{p.milestone || "No milestone"}</p>
      </SideSection>
      <SideSection title="Branches">
        <p className="f6 m-0">
          <GitBranchIcon size={14} />{" "}
          {it.state === "OPEN" ? (
            <Out href={branchURL(p.headRepo || it.repo, p.headRef)} className="gh-person is-plain">
              {p.headRef}
            </Out>
          ) : (
            p.headRef
          )}{" "}
          →{" "}
          <Out href={branchURL(it.repo, p.baseRef)} className="gh-person is-plain">
            {p.baseRef}
          </Out>
        </p>
      </SideSection>
      <FollowSections f={p.following} repo={it.repo} number={it.number} pr onSubscribe={(on) => void run({ op: "subscribe", undo: !on })} />
    </aside>
  );
}
