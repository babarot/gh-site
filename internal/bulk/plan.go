package bulk

import (
	"slices"

	"github.com/babarot/gh-site/internal/model"
)

// Ops a job makes on each of its items.
const (
	OpApprove      = "approve"
	OpMerge        = "merge"
	OpApproveMerge = "approveMerge"
	OpAddLabel     = "addLabel"
	OpRemoveLabel  = "removeLabel"
	OpAssign       = "assign"
	OpUnassign     = "unassign"
	OpComment      = "comment"
	OpClose        = "close"
	OpReopen       = "reopen"
	OpSetField     = "setField"
	// OpRead and OpDone mark notification threads read or done.
	OpRead = "read"
	OpDone = "done"
)

// PullOps are the ops of pull requests only, which are planned from what
// each is now and pinned to the head it was chosen at.
var PullOps = []string{OpApprove, OpMerge, OpApproveMerge}

// Ops are every op a job makes.
var Ops = []string{OpApprove, OpMerge, OpApproveMerge, OpAddLabel, OpRemoveLabel, OpAssign, OpUnassign,
	OpComment, OpClose, OpReopen, OpSetField, OpRead, OpDone}

// Steps of an item.
const (
	StepApprove = "approve"
	StepWait    = "wait"
	StepMerge   = "merge"
)

// Why an item is not written to.
const (
	SkipMoved     = "Updated after it was chosen"
	SkipOwn       = "Can't approve your own pull request"
	SkipDraft     = "Draft"
	SkipFailing   = "Checks failing"
	SkipChanges   = "Changes requested"
	SkipApproval  = "Needs approval"
	SkipConflicts = "Conflicts with the base branch"
	SkipClosed    = "Closed"
	SkipMerged    = "Already merged"
	SkipApproved  = "Already approved"
)

// next is what to do next to the pull request p for op: a step, or why
// none is made. done is set when op has nothing left to do.
func next(op string, p model.Pull, head string) (step, skip string, done bool) {
	if p.Merged || p.State == "MERGED" {
		if op == OpApprove {
			return "", SkipMerged, false
		}
		return "", "", true
	}
	if p.State == "CLOSED" {
		return "", SkipClosed, false
	}
	if p.HeadOID != head {
		return "", SkipMoved, false
	}
	approved := p.ViewerReview == "APPROVED"
	if op == OpApprove {
		switch {
		case p.Mine:
			return "", SkipOwn, false
		case approved:
			return "", "", true
		}
		return StepApprove, "", false
	}
	switch {
	case p.Draft:
		return "", SkipDraft, false
	case p.Checks.State == "FAILURE" || p.Checks.State == "ERROR":
		return "", SkipFailing, false
	case p.ReviewDecision == "CHANGES_REQUESTED":
		return "", SkipChanges, false
	}
	if op == OpApproveMerge && !p.Mine && !approved {
		return StepApprove, "", false
	}
	if p.ReviewDecision == "REVIEW_REQUIRED" {
		// the viewer's approval is not enough, or GitHub has not counted
		// it yet
		return "", SkipApproval, false
	}
	if p.Checks.State == "PENDING" || p.Checks.State == "EXPECTED" {
		return StepWait, "", false
	}
	if p.Mergeable == "CONFLICTING" {
		return "", SkipConflicts, false
	}
	return StepMerge, "", false
}

// planPull is the steps op would make on p, as it is now: those it would
// make after one another, if each did what it is for.
func planPull(op string, p model.Pull, head string) (steps []string, skip string) {
	step, skip, done := next(op, p, head)
	if skip != "" || done {
		if done && op == OpApprove {
			return nil, SkipApproved
		}
		if done {
			return nil, SkipMerged
		}
		return nil, skip
	}
	steps = []string{step}
	if step == StepApprove && op == OpApproveMerge {
		// as it will be once approved
		after := p
		after.ViewerReview, after.ReviewDecision = "APPROVED", "APPROVED"
		rest, skip := planPull(op, after, head)
		if skip != "" {
			return nil, skip
		}
		steps = append(steps, rest...)
	}
	if step == StepWait {
		steps = append(steps, StepMerge)
	}
	return steps, ""
}

// method is how a pull request is merged: the one asked for when the
// repository allows it, else squash, merge and rebase, in that order.
func method(asked string, allowed []string) string {
	if asked != "" && slices.Contains(allowed, asked) {
		return asked
	}
	for _, m := range []string{"SQUASH", "MERGE", "REBASE"} {
		if slices.Contains(allowed, m) {
			return m
		}
	}
	return ""
}
