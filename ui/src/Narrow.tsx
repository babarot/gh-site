import { ChevronDownIcon, EyeIcon, PeopleIcon, PersonIcon } from "@primer/octicons-react";
import { useEffect, useState } from "react";
import { Avatar } from "./Avatar";
import type { Label } from "./gen/server";
import { LabelChip } from "./ItemRow";

// useMedia is whether the media query matches, as it changes.
export function useMedia(query: string): boolean {
  const get = () => typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia(query).matches;
  const [on, setOn] = useState(get);
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const m = window.matchMedia(query);
    const change = () => setOn(m.matches);
    change();
    m.addEventListener?.("change", change);
    return () => m.removeEventListener?.("change", change);
  }, [query]);
  return on;
}

// useNarrow is whether the page is as narrow as a phone's.
export function useNarrow(): boolean {
  return useMedia("(max-width: 767.98px)");
}

// SideFold is the side of an issue or a pull request on a narrow screen:
// folded above it, saying in one line what it has.
// A reviewer is a person by login, or a team by its full name, owner/slug:
// a team has no avatar of its own, and its slug alone would name a user.
export type FoldReviewer = { name: string; team?: boolean; avatarUrl?: string };

export function SideFold(props: { labels: Label[]; assignees: string[]; reviewers?: FoldReviewer[]; children: React.ReactNode }) {
  const { labels, assignees, reviewers = [] } = props;
  const none = labels.length + assignees.length + reviewers.length === 0;
  return (
    <details className="side-fold">
      <summary>
        {none && <span className="color-fg-muted">{props.reviewers ? "No labels, assignees or reviewers" : "No labels or assignees"}</span>}
        {/* the labels scroll sideways in one line, the people beside them
            at the right end; with no labels, the people start at the left */}
        {labels.length > 0 && (
          <span className="side-fold-labels">
            {labels.map((l) => (
              <LabelChip key={l.name} name={l.name} color={l.color} />
            ))}
          </span>
        )}
        {assignees.length > 0 && (
          <span className="side-fold-people" aria-label={`Assigned to ${assignees.join(", ")}`}>
            <PersonIcon size={14} className="color-fg-muted" />
            {assignees.map((a) => (
              <Avatar key={a} login={a} size={20} />
            ))}
          </span>
        )}
        {reviewers.length > 0 && (
          <span className="side-fold-people" aria-label={`Reviewers ${reviewers.map((r) => (r.team ? `@${r.name}` : r.name)).join(", ")}`}>
            <EyeIcon size={14} className="color-fg-muted" />
            {reviewers.map((r) =>
              r.team && r.avatarUrl ? (
                <span key={`team-${r.name}`} title={`@${r.name}`}>
                  <Avatar login={r.name} src={r.avatarUrl} size={20} />
                </span>
              ) : r.team ? (
                <span key={`team-${r.name}`} className="avatar avatar-letter" style={{ width: 20, height: 20 }} title={`@${r.name}`}>
                  <PeopleIcon size={12} />
                </span>
              ) : (
                <Avatar key={r.name} login={r.name} src={r.avatarUrl} size={20} />
              ),
            )}
          </span>
        )}
        <ChevronDownIcon className="side-fold-chev" />
      </summary>
      {props.children}
    </details>
  );
}

// DetailBar is the bar of what is done most to an issue or a pull request,
// kept at the bottom of a narrow screen.
export function DetailBar({ children }: { children: React.ReactNode }) {
  return (
    <>
      <div className="detail-bar-space" />
      <div className="step-foot step-foot-row detail-bar">{children}</div>
    </>
  );
}

// toComment brings the comment box into view, ready to type.
export function toComment() {
  const box = document.querySelector<HTMLTextAreaElement>(".comment-box textarea");
  box?.scrollIntoView({ block: "center" });
  box?.focus();
}
