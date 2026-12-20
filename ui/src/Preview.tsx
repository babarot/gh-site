import { CheckIcon, DotFillIcon, FileDiffIcon, GitMergeIcon, LinkExternalIcon, XIcon } from "@primer/octicons-react";
import { useQuery, useQueryClient, type QueryClient, type QueryKey } from "@tanstack/react-query";
import { forwardRef, useEffect, useLayoutEffect, useState } from "react";
import { api } from "./api";
import { DiffView, diffKey } from "./Diff";
import type { Item, Pull } from "./gen/server";
import { issueKey, pullKey } from "./queries";
import { ItemLink, itemPath, knownOf, StateIcon } from "./ItemRow";
import { Link } from "react-router";
import { Markdown } from "./Markdown";
import { ago } from "./time";
import * as Skel from "./Skeleton";

// ItemPreview is what a list shows of the item chosen in it, to look over
// before choosing it: for a pull request, how it stands, its description
// and its whole diff; for an issue, its description. Nothing is changed
// here; the item's own page does that.
// onShown is told the head of the pull request whose diff is shown: what
// is chosen while looking at it is pinned to that commit.
// With onSelectNext, its head offers to choose it and go on to the next,
// to open it, and to open its files, with the keys that do the same.
// next is the item shown after this one: it is read ahead once this one
// has come, so going on to it does not wait.
export const ItemPreview = forwardRef<
  HTMLDivElement,
  { item: Item; next?: Item; className?: string; onShown?: (id: string, head: string) => void; selected?: boolean; onSelectNext?: () => void }
>(function ItemPreview({ item, next, className, onShown, selected, onSelectNext }, ref) {
  const pull = useQuery({ queryKey: pullKey(item.repo, item.number), queryFn: () => api.pull(item.repo, item.number), staleTime: 60_000, enabled: item.pr });
  const issue = useQuery({ queryKey: issueKey(item.repo, item.number), queryFn: () => api.issue(item.repo, item.number), staleTime: 60_000, enabled: !item.pr });
  const qc = useQueryClient();
  const ready = item.pr ? !!pull.data : !!issue.data;
  useEffect(() => {
    if (ready && next) void readAhead(qc, next);
  }, [qc, ready, next]);
  return (
    <div className={`preview ${className ?? ""}`} ref={ref} aria-label={`Preview of ${item.repo}#${item.number}`}>
      <div className="preview-head">
        <div className="f6 color-fg-muted">
          <StateIcon item={item} /> {item.repo} · {item.author} · updated {ago(item.updatedAt)}
          {selected && (
            <span className="color-fg-accent">
              {" "}
              · <CheckIcon size={12} /> Selected
            </span>
          )}
        </div>
        <h3 className="preview-title">
          <ItemLink item={item}>{item.title}</ItemLink> <span className="color-fg-muted">#{item.number}</span>
        </h3>
        {item.pr && pull.data && <PullState p={pull.data} />}
        {onSelectNext && (
          <div className="preview-acts">
            <button type="button" className={selected ? "btn btn-sm" : "btn btn-sm btn-primary"} onClick={onSelectNext}>
              {selected ? <XIcon size={14} /> : <CheckIcon size={14} />} {selected ? "Unselect" : "Select and next"}
            </button>
            <Link className="btn btn-sm" to={itemPath(item)} state={knownOf(item)}>
              Open
            </Link>
            {item.pr && (
              <Link className="btn btn-sm" to={`${itemPath(item)}/files`} state={knownOf(item)}>
                <FileDiffIcon size={14} /> Files
              </Link>
            )}
            <p className="preview-keys">
              <kbd>Space</kbd> select and next · <kbd>j</kbd>/<kbd>k</kbd> move · <kbd>d</kbd>/<kbd>u</kbd> scroll · <kbd>o</kbd> open
            </p>
          </div>
        )}
      </div>
      {item.pr ? <PullPreview item={item} onShown={onShown} /> : <IssuePreview item={item} />}
    </div>
  );
});

// PullPreview keeps the diff it showed first: when new commits come, it
// says so, and shows them only when asked.
function PullPreview({ item, onShown }: { item: Item; onShown?: (id: string, head: string) => void }) {
  const pull = useQuery({ queryKey: pullKey(item.repo, item.number), queryFn: () => api.pull(item.repo, item.number), staleTime: 60_000 });
  const [head, setHead] = useState<string | null>(null);
  const p = pull.data;
  // the head is taken before the page is painted, and told at once: a
  // click cannot come between them. A pull request kept from before is
  // read again first, so the diff shown is the newest
  useLayoutEffect(() => {
    if (p && head === null && !pull.isFetching) {
      setHead(p.headOid);
      onShown?.(item.id, p.headOid);
    }
  }, [p, head, item.id, onShown, pull.isFetching]);
  const show = (h: string) => {
    setHead(h);
    onShown?.(item.id, h);
  };
  if (pull.isError) return <Failed what="the pull request" err={pull.error} />;
  if (!p || head === null)
    return (
      <Skel.Pending label="Reading the pull request">
        <Skel.Box lines={4} />
        <Skel.Diff lines={10} />
      </Skel.Pending>
    );
  return (
    <>
      <Description html={p.bodyHTML} />
      <DiffView p={p} head={head} onHead={show} readOnly />
    </>
  );
}

// mergeWords say whether an open pull request can be merged now, and if
// not, the first thing in the way GitHub tells; nothing when it does not
// know yet, or when a conflict already says it.
function mergeWords(p: Pull, failing: boolean): [string, string] | null {
  if (p.merged || p.item.state !== "OPEN" || p.item.draft) return null;
  switch (p.mergeState) {
    case "CLEAN":
    case "HAS_HOOKS":
    case "UNSTABLE":
      return ["Ready to merge", "color-fg-success"];
    case "BEHIND":
      return ["Can't merge: the branch is out of date", ""];
    case "BLOCKED":
      if (p.reviewDecision === "REVIEW_REQUIRED") return ["Can't merge: needs approval", ""];
      if (p.reviewDecision === "CHANGES_REQUESTED") return ["Can't merge: changes requested", ""];
      if (failing) return ["Can't merge: checks failing", ""];
      return ["Can't merge: blocked", ""];
    default:
      return null;
  }
}

// PullState is how the pull request stands, in a line or two: what its
// review and checks say, whether it merges, and the checks that failed.
function PullState({ p }: { p: Pull }) {
  const failed = p.checks.runs.filter((r) => ["FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE"].includes(r.conclusion ?? ""));
  const running = p.checks.runs.filter((r) => r.status && r.status !== "COMPLETED").length;
  const facts: React.ReactNode[] = [];
  if (p.merged) facts.push(<span key="m">Merged</span>);
  else if (p.item.state !== "OPEN") facts.push(<span key="c">Closed</span>);
  if (p.item.draft) facts.push(<span key="d">Draft</span>);
  if (p.reviewDecision === "APPROVED")
    facts.push(
      <span key="r" className="color-fg-success">
        <CheckIcon size={14} /> Approved
      </span>,
    );
  else if (p.reviewDecision === "CHANGES_REQUESTED")
    facts.push(
      <span key="r" className="color-fg-danger">
        Changes requested
      </span>,
    );
  else if (p.reviewDecision === "REVIEW_REQUIRED") facts.push(<span key="r">Review required</span>);
  if (p.checks.runs.length === 0) facts.push(<span key="k">No checks</span>);
  else if (failed.length)
    facts.push(
      <span key="k" className="color-fg-danger">
        <XIcon size={14} /> {failed.length} failing {failed.length === 1 ? "check" : "checks"}
      </span>,
    );
  else if (running)
    facts.push(
      <span key="k" className="color-fg-attention">
        <DotFillIcon size={14} /> {running} {running === 1 ? "check" : "checks"} running
      </span>,
    );
  else
    facts.push(
      <span key="k" className="color-fg-success">
        <CheckIcon size={14} /> Checks passed
      </span>,
    );
  if (p.mergeable === "CONFLICTING") facts.push(<span key="x" className="color-fg-danger">Conflicts</span>);
  const merge = mergeWords(p, failed.length > 0);
  if (merge)
    facts.push(
      <span key="g" className={merge[1]}>
        <GitMergeIcon size={14} /> {merge[0]}
      </span>,
    );
  facts.push(
    <span key="s" className="color-fg-muted">
      <span className="color-fg-success">+{p.additions.toLocaleString("en-US")}</span> <span className="color-fg-danger">−{p.deletions.toLocaleString("en-US")}</span> in {p.changedFiles}{" "}
      {p.changedFiles === 1 ? "file" : "files"}
    </span>,
  );
  return (
    <section className="preview-state">
      <div className="preview-facts">{facts}</div>
      {failed.length > 0 && (
        <ul className="preview-failed">
          {failed.map((r) => (
            <li key={`${r.workflow}/${r.name}`}>
              <XIcon size={12} className="color-fg-danger" /> {r.workflow ? `${r.workflow} / ` : ""}
              {r.name}
              {r.url && (
                <>
                  {" "}
                  <a href={r.url} target="_blank" rel="noreferrer" className="f6">
                    Log <LinkExternalIcon size={12} />
                  </a>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function IssuePreview({ item }: { item: Item }) {
  const issue = useQuery({ queryKey: issueKey(item.repo, item.number), queryFn: () => api.issue(item.repo, item.number), staleTime: 60_000 });
  if (issue.isError) return <Failed what="the issue" err={issue.error} />;
  if (!issue.data)
    return (
      <Skel.Pending label="Reading the issue">
        <Skel.Box lines={5} />
      </Skel.Pending>
    );
  return <Description html={issue.data.bodyHTML} />;
}

// readAhead reads what the preview of item shows, unless it is kept and
// fresh. It does not share a read with the preview's own: the server
// holds a read ahead when few points are left, and the preview, if it
// comes to the item meanwhile, reads it at once. What comes back is kept
// only when nothing newer has been.
async function readAhead(qc: QueryClient, item: Item): Promise<void> {
  const { repo, number } = item;
  const keep = async <T,>(key: QueryKey, fresh: number, read: () => Promise<T>): Promise<T | undefined> => {
    const st = qc.getQueryState<T>(key);
    if (st?.data !== undefined && Date.now() - st.dataUpdatedAt < fresh) return st.data;
    const at = Date.now();
    const v = await read();
    if ((qc.getQueryState(key)?.dataUpdatedAt ?? 0) < at) qc.setQueryData(key, v);
    return v;
  };
  try {
    if (!item.pr) {
      await keep(issueKey(repo, number), 60_000, () => api.issue(repo, number, true));
      return;
    }
    const p = await keep(pullKey(repo, number), 60_000, () => api.pull(repo, number, true));
    // a commit's diff does not change
    if (p) await keep(diffKey(repo, number, p.headOid), Infinity, () => api.diff(repo, number, p.headOid, true));
  } catch {
    // held or failed: the preview reads it when it comes to it
  }
}

const foldKey = "gh-site:preview-description-folded";

function readFolded(): boolean {
  try {
    return localStorage.getItem(foldKey) === "1";
  } catch {
    return false;
  }
}

// Description is the item's body, folded away when the diff is what to
// look at. Folded or not, it stays so for the next item and the next visit.
function Description({ html }: { html: string }) {
  const [open, setOpen] = useState(() => !readFolded());
  const toggle = (e: React.SyntheticEvent<HTMLDetailsElement>) => {
    const now = e.currentTarget.open;
    if (now === open) return;
    setOpen(now);
    try {
      localStorage.setItem(foldKey, now ? "0" : "1");
    } catch {
      // kept for this page only
    }
  };
  return (
    <details className="preview-sec" open={open} onToggle={toggle}>
      <summary>Description</summary>
      <div className="preview-body">{html ? <Markdown html={html} /> : <p className="color-fg-muted mb-0">No description provided.</p>}</div>
    </details>
  );
}

function Failed({ what, err }: { what: string; err: Error }) {
  return (
    <div className="flash flash-error" role="alert">
      Could not read {what}: {err.message}
    </div>
  );
}
