import {
  CheckCircleFillIcon,
  CheckIcon,
  CircleIcon,
  CommentDiscussionIcon,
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
  XCircleFillIcon,
} from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, NavLink, useParams } from "react-router";
import { api } from "./api";
import { DiffView, ThreadBox } from "./Diff";
import type { Check, IssueEvent, Pull, Thread, Threads } from "./gen/server";
import { Comment, EventRow, SideSection } from "./IssuePage";
import { githubURL, LabelChip } from "./ItemRow";
import { Blank } from "./ListPage";
import { Markdown } from "./Markdown";
import { ago } from "./time";

// refreshEvery is how often an open pull request is read again: its checks
// and mergeability change without its updatedAt.
const refreshEvery = 60_000;

export function pullKey(repo: string, number: number) {
  return ["pull", `${repo}#${number}`] as const;
}

export type PullTab = "conversation" | "checks" | "files";

// PullPage is a pull request: its conversation, its checks, or its diff.
export function PullPage({ tab }: { tab: PullTab }) {
  const { owner = "", name = "", number = "" } = useParams();
  const repo = `${owner}/${name}`;
  const n = Number(number);
  const ok = Number.isInteger(n) && n > 0;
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
  if (pull.isPending) return <p className="color-fg-muted p-3">Loading…</p>;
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

function Branch({ name }: { name: string }) {
  return <code className="branch">{name}</code>;
}

function PullView({ p, threads, threadsError, tab }: { p: Pull; threads?: Threads; threadsError?: string; tab: PullTab }) {
  const it = p.item;
  const [label, cls, icon] = stateOf(p);
  const [copied, setCopied] = useState(false);
  const base = `/github.com/${it.repo}/pull/${it.number}`;
  const head = p.headRepo && p.headRepo !== it.repo ? `${p.headRepo.split("/")[0]}:${p.headRef}` : p.headRef;
  const commits = `${p.commits} ${p.commits === 1 ? "commit" : "commits"}`;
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
          <Link to={`/github.com/${it.repo}/pulls`} className="Link--secondary">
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
            <b className="color-fg-default">{p.merged ? p.mergedBy || it.author : it.author}</b>{" "}
            {p.merged ? (
              <>
                merged {commits} into <Branch name={p.baseRef} /> from <Branch name={head} /> {ago(p.mergedAt ?? it.updatedAt)}
              </>
            ) : (
              <>
                wants to merge {commits} into <Branch name={p.baseRef} /> from <Branch name={head} />
              </>
            )}
            {p.refreshing && " · refreshing…"}
          </span>
          <span className="flex-auto" />
          <button className="btn btn-sm" type="button" onClick={copy}>
            <CopyIcon size={14} /> {copied ? "Copied" : "Copy link"}
          </button>
          <a className="btn btn-sm" href={githubURL(it)} target="_blank" rel="noreferrer">
            <LinkExternalIcon size={14} /> GitHub
          </a>
        </div>
        <nav className="pull-tabs" aria-label="Pull request">
          <NavLink to={base} end className="pull-tab">
            <CommentDiscussionIcon size={16} /> Conversation <span className="Counter">{it.comments}</span>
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
      {tab === "conversation" && (
        <div className="issue-grid">
          <div className="issue-main">
            <Comment repo={it.repo} id={it.id} body actor={it.author} at={it.createdAt} html={p.bodyHTML} reactions={p.reactions} />
            <PullEvents p={p} threads={threads?.threads ?? []} />
            {threadsError && <p className="color-fg-danger f6">Could not read the review comments: {threadsError}</p>}
            <MergeBox p={p} base={base} />
          </div>
          <PullSide p={p} />
        </div>
      )}
      {tab === "checks" && <ChecksList p={p} />}
      {tab === "files" && <DiffView p={p} threads={threads?.threads} />}
    </article>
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
                at={e.at}
                html={e.bodyHTML ?? ""}
                association={e.association}
                edited={e.edited}
                reactions={e.reactions}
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
                  <b>{e.actor || "ghost"}</b> <span className="Link--primary">{e.commitTitle}</span> <code className="color-fg-muted">{e.commit}</code>
                </div>
              </div>
            );
        }
        return <EventRow key={e.id} e={e} />;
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
          <b>{e.actor || "ghost"}</b> {words} <span className="color-fg-muted">{ago(e.at)}</span>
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
        {summary(p)} · on <code>{p.headOid.slice(0, 7)}</code>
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
        <GitMergeIcon /> Merged{p.mergedBy && <> by <b>{p.mergedBy}</b></>} {p.mergedAt && ago(p.mergedAt)}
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
    <div className="merge-box" aria-label="Merge status">
      {rows.map(([icon, text], i) => (
        <div key={i} className="merge-row">
          {icon} <span>{text}</span>
        </div>
      ))}
    </div>
  );
}

const reviewerIcons: Record<string, React.ReactNode> = {
  APPROVED: <CheckIcon className="color-fg-success" aria-label="approved" />,
  CHANGES_REQUESTED: <StopIcon className="color-fg-danger" aria-label="changes requested" />,
  COMMENTED: <CommentDiscussionIcon className="color-fg-muted" aria-label="commented" />,
  DISMISSED: <CommentDiscussionIcon className="color-fg-muted" aria-label="dismissed" />,
  REQUESTED: <DotFillIcon className="color-fg-attention" aria-label="awaiting review" />,
};

function PullSide({ p }: { p: Pull }) {
  const it = p.item;
  return (
    <aside className="issue-side">
      <SideSection title="Reviewers">
        {p.reviewers.length === 0 ? (
          <p className="color-fg-muted f6 m-0">No reviews</p>
        ) : (
          p.reviewers.map((r) => (
            <div key={`${r.team}-${r.login}`} className="d-flex">
              <span className="flex-auto">{r.team ? `@${it.repo.split("/")[0]}/${r.login}` : r.login}</span>
              {reviewerIcons[r.state]}
            </div>
          ))
        )}
      </SideSection>
      <SideSection title="Assignees">
        {(it.assignees ?? []).length === 0 ? (
          <p className="color-fg-muted f6 m-0">No one assigned</p>
        ) : (
          it.assignees.map((a) => <div key={a}>{a}</div>)
        )}
      </SideSection>
      <SideSection title="Labels">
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
      <SideSection title="Milestone">
        <p className={`f6 m-0${p.milestone ? "" : " color-fg-muted"}`}>{p.milestone || "No milestone"}</p>
      </SideSection>
      <SideSection title="Branches">
        <p className="f6 m-0">
          <GitBranchIcon size={14} /> {p.headRef} → {p.baseRef}
        </p>
      </SideSection>
    </aside>
  );
}
