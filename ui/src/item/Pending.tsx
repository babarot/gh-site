import {
  CheckIcon,
  CommentDiscussionIcon,
  FileDiffIcon,
  GitCommitIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
} from "@primer/octicons-react";
import { Link, NavLink, useLocation } from "react-router";
import type { Known } from "../ItemRow";
import { useNarrow } from "../Narrow";
import * as Skel from "../Skeleton";

// useKnown is what the link that opened repo#number knew of it, if a link
// in gh-site did.
export function useKnown(repo: string, number: number): Known | undefined {
  const st = useLocation().state as { known?: Known } | null;
  const k = st?.known;
  return k && k.repo === repo && k.number === number ? k : undefined;
}

function stateOf(k: Known): [string, string, React.ReactNode] | null {
  if (!k.state) return null;
  if (k.pr) {
    if (k.state === "MERGED") return ["Merged", "state-merged", <GitMergeIcon key="i" />];
    if (k.state === "CLOSED") return ["Closed", "state-closed", <GitPullRequestClosedIcon key="i" />];
    if (k.draft) return ["Draft", "state-draft", <GitPullRequestDraftIcon key="i" />];
    return ["Open", "state-open", <GitPullRequestIcon key="i" />];
  }
  if (k.state === "OPEN") return ["Open", "state-open", <IssueOpenedIcon key="i" />];
  return ["Closed", "state-done", <IssueClosedIcon key="i" />];
}

// PendingItem is an issue's or pull request's page while it is read: what
// the link that opened it knew (its title, state and author) as it will
// be, and bars where the rest will be. files is the pull request's files
// tab, whose bars are a diff's.
export function PendingItem({ repo, number, pr, files }: { repo: string; number: number; pr: boolean; files?: boolean }) {
  const k = useKnown(repo, number);
  const late = Skel.useLate();
  const narrow = useNarrow();
  const state = k && stateOf(k);
  return (
    <article className="issue">
      <header className="issue-head">
        <div className="issue-crumb color-fg-muted f6">
          <Link to={`/github.com/${repo}/${pr ? "pulls" : "issues"}`} className="Link--secondary">
            {repo}
          </Link>
        </div>
        <h1 className="issue-title">
          {k?.title ?? (late && <Skel.Bar width="50%" className="skel-title skel-inline" />)} <span className="color-fg-muted text-normal">#{number}</span>
        </h1>
        <div className="issue-meta">
          {state && (
            <span className={`state ${state[1]}`}>
              {state[2]} {state[0]}
            </span>
          )}
          {k?.author && (
            <span className="color-fg-muted f6">
              <b className="color-fg-default">{k.author}</b>
            </span>
          )}
        </div>
        {pr && <PullTabs base={`/github.com/${repo}/pull/${number}`} known={k} />}
      </header>
      <Skel.Pending label={`Reading ${repo}#${number}`}>
        {files ? (
          <>
            <Skel.Diff lines={12} />
            <Skel.Diff lines={6} />
          </>
        ) : (
          <div className="issue-grid">
            <div className="issue-main">
              <Skel.Box lines={5} />
              <Skel.Events n={4} />
              <Skel.Box lines={3} />
            </div>
            {!narrow && <Skel.Side />}
          </div>
        )}
      </Skel.Pending>
    </article>
  );
}

// PullTabs are a pull request's tabs, as they will be but for their counts,
// so the page does not move down when they come. What was known goes on
// with them.
function PullTabs({ base, known }: { base: string; known?: Known }) {
  const state = known && { known };
  return (
    <nav className="pull-tabs" aria-label="Pull request">
      <NavLink to={base} end className="pull-tab" state={state}>
        <CommentDiscussionIcon size={16} /> Conversation
      </NavLink>
      <NavLink to={`${base}/commits`} className="pull-tab" state={state}>
        <GitCommitIcon size={16} /> Commits
      </NavLink>
      <NavLink to={`${base}/checks`} className="pull-tab" state={state}>
        <CheckIcon size={16} /> Checks
      </NavLink>
      <NavLink to={`${base}/files`} className="pull-tab" state={state}>
        <FileDiffIcon size={16} /> Files changed
      </NavLink>
    </nav>
  );
}
