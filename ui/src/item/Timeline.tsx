import {
  CrossReferenceIcon,
  EyeIcon,
  GitBranchIcon,
  GitCommitIcon,
  GitMergeIcon,
  GitPullRequestDraftIcon,
  IssueClosedIcon,
  IssueOpenedIcon,
  IssueReopenedIcon,
  IssueTrackedByIcon,
  IssueTracksIcon,
  LockIcon,
  MilestoneIcon,
  PencilIcon,
  PersonIcon,
  PinIcon,
  RepoPushIcon,
  SkipIcon,
  TagIcon,
  UnlockIcon,
  XIcon,
} from "@primer/octicons-react";
import { Link } from "react-router";
import { Avatar } from "../Avatar";
import { BranchLink, commitURL, Person, Sha } from "../GitHub";
import type { IssueEvent, IssueRef } from "../gen/server";
import { ItemLink, LabelChip, StateIcon } from "../ItemRow";
import { ago } from "../time";

// RefLink is an issue or pull request an event or the sidebar names.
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

// what says what an event of repo's did, after who did it; Icon is drawn
// beside it.
function what(e: IssueEvent, repo: string): [typeof TagIcon, React.ReactNode] | null {
  const ref = e.ref ? <RefLink r={e.ref} /> : null;
  const sha = (oid: string, url?: string) => <Sha href={url || commitURL(repo, oid)} oid={oid} />;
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
      return [PersonIcon, e.subject === e.actor ? "self-assigned this" : <>assigned <Person login={e.subject ?? ""} /></>];
    case "UnassignedEvent":
      return [PersonIcon, e.subject === e.actor ? "removed their assignment" : <>unassigned <Person login={e.subject ?? ""} /></>];
    case "ClosedEvent":
      return [
        e.reason === "NOT_PLANNED" || e.reason === "DUPLICATE" ? SkipIcon : IssueClosedIcon,
        <>
          closed this {reasons[e.reason ?? ""] ?? ""}
          {ref && <> in {ref}</>}
          {e.commit && (
            <>
              {" "}
              in {sha(e.commit, e.commitUrl)}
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
          added a commit that references this issue {sha(e.commit ?? "", e.commitUrl)} <span className="color-fg-muted">{e.commitTitle}</span>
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
      return [
        RepoPushIcon,
        <>
          transferred this issue from{" "}
          <Link to={`/github.com/${e.subject}/issues`} className="gh-person">
            {e.subject}
          </Link>
        </>,
      ];
    case "MergedEvent":
      return [
        GitMergeIcon,
        <>
          merged commit {sha(e.commit ?? "", e.commitUrl)} into <BranchLink repo={repo} name={e.subject ?? ""} />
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
      return [
        XIcon,
        <>
          dismissed <Person login={e.subject ?? ""} />
          's review
        </>,
      ];
    case "HeadRefForcePushedEvent":
      return [
        RepoPushIcon,
        <>
          force-pushed the branch from {sha(e.from ?? "")} to {sha(e.to ?? "")}
        </>,
      ];
    case "HeadRefDeletedEvent":
      return [GitBranchIcon, <>deleted the <code className="branch">{e.subject}</code> branch</>];
    case "BaseRefChangedEvent":
      return [
        GitBranchIcon,
        <>
          changed the base branch from <BranchLink repo={repo} name={e.from ?? ""} /> to <BranchLink repo={repo} name={e.to ?? ""} />
        </>,
      ];
  }
  return null;
}

// EventRow is an event of repo's timeline other than a comment.
export function EventRow({ e, repo }: { e: IssueEvent; repo: string }) {
  const w = what(e, repo);
  if (!w) return null;
  const [Icon, text] = w;
  return (
    <div className="tl-event">
      <span className="tl-badge">
        <Icon size={16} />
      </span>
      <div className="tl-event-text">
        <Avatar login={e.actor} src={e.actorAvatarUrl} size={16} /> <Person login={e.actor} bot={!!e.actorAvatarUrl} /> {text} <span className="color-fg-muted">{ago(e.at)}</span>
      </div>
    </div>
  );
}
