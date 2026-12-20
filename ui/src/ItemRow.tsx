import {
  CheckIcon,
  CommentIcon,
  DotFillIcon,
  EyeIcon,
  FileDiffIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  SkipIcon,
  XIcon,
} from "@primer/octicons-react";
import { Avatar } from "./Avatar";
import { Link } from "react-router";
import type { Item, PRStatus, Row } from "./gen/server";
import { ago } from "./time";

type Stated = Pick<Item, "pr" | "state" | "draft">;

// StateIcon is an issue's or pull request's state, as GitHub draws it. An
// issue closed as not planned or a duplicate is grey.
export function StateIcon({ item, reason }: { item: Stated; reason?: string }) {
  if (item.pr) {
    if (item.state === "MERGED") return <GitMergeIcon className="color-fg-done" aria-label="Merged" />;
    if (item.state === "CLOSED") return <GitPullRequestClosedIcon className="color-fg-closed" aria-label="Closed" />;
    if (item.draft) return <GitPullRequestDraftIcon className="color-fg-muted" aria-label="Draft" />;
    return <GitPullRequestIcon className="color-fg-open" aria-label="Open" />;
  }
  if (item.state === "CLOSED" && (reason === "NOT_PLANNED" || reason === "DUPLICATE"))
    return <SkipIcon className="color-fg-muted" aria-label="Closed as not planned" />;
  if (item.state === "CLOSED") return <IssueClosedIcon className="color-fg-done" aria-label="Closed" />;
  return <IssueOpenedIcon className="color-fg-open" aria-label="Open" />;
}

// textOn picks black or white text for a label of color hex, as GitHub
// does, by the color's lightness.
export function textOn(hex: string): string {
  const n = parseInt(hex, 16);
  if (Number.isNaN(n)) return "inherit";
  const r = (n >> 16) & 255,
    g = (n >> 8) & 255,
    b = n & 255;
  return (r * 299 + g * 587 + b * 114) / 1000 > 150 ? "#1f2328" : "#ffffff";
}

export function Checks({ status }: { status?: PRStatus }) {
  switch (status?.checks) {
    case "SUCCESS":
      return <CheckIcon className="color-fg-success" aria-label="Checks passed" />;
    case "FAILURE":
    case "ERROR":
      return <XIcon className="color-fg-danger" aria-label="Checks failed" />;
    case "PENDING":
    case "EXPECTED":
      return <DotFillIcon className="color-fg-attention" aria-label="Checks running" />;
    default:
      return null;
  }
}

const reviews: Record<string, [string, string]> = {
  APPROVED: ["Approved", "color-fg-success"],
  CHANGES_REQUESTED: ["Changes requested", "color-fg-danger"],
  REVIEW_REQUIRED: ["Review required", "color-fg-muted"],
};

type Numbered = { repo: string; number: number; pr: boolean };

// Known is what a link knows of the issue or pull request it opens: its
// page shows it while it reads the rest. It goes in the link's state.
export type Known = Numbered & { title?: string; state?: string; draft?: boolean; author?: string };

// knownOf is what of item a link passes on.
export function knownOf(item: Known): { known: Known } {
  const { repo, number, pr, title, state, draft, author } = item;
  return { known: { repo, number, pr, title, state, draft, author } };
}

export function githubURL(item: Numbered): string {
  return `https://github.com/${item.repo}/${item.pr ? "pull" : "issues"}/${item.number}`;
}

// itemPath is an issue's or pull request's page in gh-site.
export function itemPath(item: Numbered): string {
  return `/github.com/${item.repo}/${item.pr ? "pull" : "issues"}/${item.number}`;
}

// ItemLink opens an issue or a pull request in gh-site.
export function ItemLink({ item, className, children }: { item: Known; className?: string; children: React.ReactNode }) {
  return (
    <Link className={className} to={itemPath(item)} state={knownOf(item)}>
      {children}
    </Link>
  );
}

export function LabelChip({ name, color }: { name: string; color: string }) {
  return (
    <span className="IssueLabel irow-label" style={{ backgroundColor: `#${color}`, color: textOn(color) }}>
      {name}
    </span>
  );
}

// CompactRow is a row of the list beside a preview, in three lines: where
// it is and when, its title, and who opened it with how it stands.
function CompactRow({ it, status, unread }: { it: Item; status?: PRStatus; unread?: boolean }) {
  const open = it.state === "OPEN";
  const review = status?.review ? reviews[status.review] : undefined;
  return (
    <div className="crow-main">
      <div className="crow-top">
        <StateIcon item={it} />
        {unread && <span className="unread-dot crow-dot" aria-label="Unread" />}
        <span className="crow-where">
          {it.repo} <b>#{it.number}</b>
        </span>
        <span className="crow-time">{ago(it.updatedAt)}</span>
      </div>
      <ItemLink className="crow-title irow-title" item={it}>
        {it.title}
      </ItemLink>
      <div className="crow-meta">
        <span className="crow-who">
          <Avatar login={it.author} src={it.authorAvatarUrl} size={16} />
          <span className="crow-author">{it.author}</span>
        </span>
        {it.pr && open && status?.checks && (
          <span className={checkWords[status.checks]?.[1]}>
            <Checks status={status} /> CI
          </span>
        )}
        {it.pr && open && (it.draft ? <span>Draft</span> : review && (
          <span className={review[1] === "color-fg-muted" ? undefined : review[1]}>
            {status?.review === "REVIEW_REQUIRED" ? <EyeIcon size={12} /> : status?.review === "APPROVED" ? <CheckIcon size={12} /> : <FileDiffIcon size={12} />}{" "}
            {status?.review === "REVIEW_REQUIRED" ? "Review" : status?.review === "APPROVED" ? "Approved" : "Changes"}
          </span>
        ))}
        {status?.mergeable === "CONFLICTING" && <span className="color-fg-danger">Conflicts</span>}
        {it.pr && status && (status.additions > 0 || status.deletions > 0) && (
          <span className="crow-size">
            <b className="color-fg-success">+{status.additions.toLocaleString("en-US")}</b> <b className="color-fg-danger">−{status.deletions.toLocaleString("en-US")}</b>
          </span>
        )}
        {!it.pr && it.comments > 0 && (
          <span aria-label={`${it.comments} comments`}>
            <CommentIcon size={12} /> {it.comments}
          </span>
        )}
      </div>
    </div>
  );
}

const checkWords: Record<string, [string, string]> = {
  SUCCESS: ["Checks passed", "color-fg-success"],
  FAILURE: ["Checks failed", "color-fg-danger"],
  ERROR: ["Checks failed", "color-fg-danger"],
  PENDING: ["Checks running", "color-fg-attention"],
  EXPECTED: ["Checks running", "color-fg-attention"],
};

// focused marks the row a list's preview shows; with onFocus, a click on
// the row shows it there, its title included, instead of opening it (a
// click with a modifier key still opens it).
export function ItemRow(props: {
  row: Row;
  status?: PRStatus;
  unread?: boolean;
  selected?: boolean;
  onSelect?: (on: boolean) => void;
  focused?: boolean;
  onFocus?: () => void;
  // compact is the row beside a preview
  compact?: boolean;
}) {
  const { row, status, unread, selected, onSelect, focused, onFocus, compact } = props;
  const it = row.item;
  const click = (e: React.MouseEvent) => {
    if (!onFocus || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const t = e.target as HTMLElement;
    if (t.closest("input, button, .IssueLabel")) return;
    const a = t.closest("a");
    if (a && !a.classList.contains("irow-title")) return;
    // before the title's link takes it
    e.preventDefault();
    onFocus();
  };
  const cls = ["Box-row", "irow", compact && "crow", row.stale && "stale", focused && "irow-focused", onFocus && "irow-pick"].filter(Boolean).join(" ");
  return (
    <li className={cls} data-id={it.id} data-pr={it.pr ? "1" : undefined} onClickCapture={click} aria-current={focused || undefined}>
      {onSelect && (
        <input
          className="irow-check"
          type="checkbox"
          checked={!!selected}
          onChange={(e) => onSelect(e.target.checked)}
          aria-label={`Select ${it.repo}#${it.number}`}
        />
      )}
      {compact ? (
        <CompactRow it={it} status={status} unread={unread} />
      ) : (
        <FullRow it={it} status={status} unread={unread} />
      )}
    </li>
  );
}

function FullRow({ it, status, unread }: { it: Item; status?: PRStatus; unread?: boolean }) {
  const review = status?.review ? reviews[status.review] : undefined;
  return (
    <>
      <span className="irow-icon">
        {unread && <span className="unread-dot irow-dot" aria-label="Unread" />}
        <StateIcon item={it} />
      </span>
      <div className="irow-main">
        <ItemLink className="Link--primary text-bold irow-title" item={it}>
          {it.title}
        </ItemLink>
        {it.labels.map((l) => (
          <span key={l.name} className="IssueLabel irow-label" style={{ backgroundColor: `#${l.color}`, color: textOn(l.color) }}>
            {l.name}
          </span>
        ))}
        <div className="irow-meta color-fg-muted">
          {it.repo}#{it.number} · opened {ago(it.createdAt)}
          {it.author && <> by {it.author}</>}
          {it.pr && it.state === "OPEN" && (status?.checks || review) && (
            <>
              {" "}
              · <Checks status={status} /> {review && <span className={review[1]}>{review[0]}</span>}
            </>
          )}
          {status?.mergeable === "CONFLICTING" && (
            <span className="color-fg-danger">
              {" "}
              · <FileDiffIcon size={12} /> conflicts
            </span>
          )}
        </div>
      </div>
      <div className="irow-side color-fg-muted">
        {it.assignees.length > 0 && (
          <span className="irow-people" aria-label={`Assigned to ${it.assignees.join(", ")}`}>
            {it.assignees.map((a) => (
              <Avatar key={a} login={a} size={20} />
            ))}
          </span>
        )}
        {it.comments > 0 && (
          <span className="f6" aria-label={`${it.comments} comments`}>
            <CommentIcon size={14} /> {it.comments}
          </span>
        )}
      </div>
    </>
  );
}
