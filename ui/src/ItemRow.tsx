import {
  CheckIcon,
  CommentIcon,
  DotFillIcon,
  FileDiffIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  XIcon,
} from "@primer/octicons-react";
import type { Item, PRStatus, Row } from "./gen/server";
import { ago } from "./time";

export function StateIcon({ item }: { item: Item }) {
  if (item.pr) {
    if (item.state === "MERGED") return <GitMergeIcon className="color-fg-done" aria-label="Merged" />;
    if (item.state === "CLOSED") return <GitPullRequestClosedIcon className="color-fg-closed" aria-label="Closed" />;
    if (item.draft) return <GitPullRequestDraftIcon className="color-fg-muted" aria-label="Draft" />;
    return <GitPullRequestIcon className="color-fg-open" aria-label="Open" />;
  }
  if (item.state === "CLOSED") return <IssueClosedIcon className="color-fg-done" aria-label="Closed" />;
  return <IssueOpenedIcon className="color-fg-open" aria-label="Open" />;
}

// textOn picks black or white text for a label of color hex, as GitHub
// does, by the color's lightness.
function textOn(hex: string): string {
  const n = parseInt(hex, 16);
  if (Number.isNaN(n)) return "inherit";
  const r = (n >> 16) & 255,
    g = (n >> 8) & 255,
    b = n & 255;
  return (r * 299 + g * 587 + b * 114) / 1000 > 150 ? "#1f2328" : "#ffffff";
}

function Checks({ status }: { status?: PRStatus }) {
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

export function githubURL(item: Item): string {
  return `https://github.com/${item.repo}/${item.pr ? "pull" : "issues"}/${item.number}`;
}

export function ItemRow({ row, status }: { row: Row; status?: PRStatus }) {
  const it = row.item;
  const review = status?.review ? reviews[status.review] : undefined;
  return (
    <li className={row.stale ? "Box-row irow stale" : "Box-row irow"} data-id={it.id} data-pr={it.pr ? "1" : undefined}>
      <span className="irow-icon">
        <StateIcon item={it} />
      </span>
      <div className="irow-main">
        <a className="Link--primary text-bold irow-title" href={githubURL(it)} target="_blank" rel="noreferrer">
          {it.title}
        </a>
        {it.labels.map((l) => (
          <span key={l.name} className="IssueLabel irow-label" style={{ backgroundColor: `#${l.color}`, color: textOn(l.color) }}>
            {l.name}
          </span>
        ))}
        <div className="irow-meta color-fg-muted">
          {it.repo}#{it.number}
          {it.author && <> · {it.author}</>} · updated {ago(it.updatedAt)}
          {status?.mergeable === "CONFLICTING" && (
            <span className="color-fg-danger">
              {" "}
              · <FileDiffIcon size={12} /> conflicts
            </span>
          )}
        </div>
      </div>
      <div className="irow-side color-fg-muted">
        {review && <span className={`f6 ${review[1]}`}>{review[0]}</span>}
        <Checks status={status} />
        {it.assignees.length > 0 && <span className="f6">{it.assignees.join(", ")}</span>}
        {it.comments > 0 && (
          <span className="f6" aria-label={`${it.comments} comments`}>
            <CommentIcon size={14} /> {it.comments}
          </span>
        )}
      </div>
    </li>
  );
}
