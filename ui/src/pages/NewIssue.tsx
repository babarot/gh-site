import { GearIcon } from "@primer/octicons-react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { api } from "../api";
import { useDraft } from "../drafts";
import { Editor } from "../Editor";
import type { IssueRef, Option } from "../gen/server";
import { LabelChip, StateIcon } from "../ItemRow";
import { issueKey } from "../queries";
import { useSending } from "../useSending";
import { IssueFinder, Picker } from "../Picker";

// NewIssue writes an issue of a repository: its title, body, and what is
// set beside them. The title and body are kept as drafts until it is made.
export function NewIssue() {
  const { owner = "", name = "" } = useParams();
  const repo = `${owner}/${name}`;
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [title, setTitle, dropTitle] = useDraft(`new:${repo}:title`);
  const [body, setBody, dropBody] = useDraft(`new:${repo}:body`);
  const [labels, setLabels] = useState<Option[]>([]);
  const [assignees, setAssignees] = useState<Option[]>([]);
  const [milestone, setMilestone] = useState<Option | null>(null);
  const [type, setType] = useState<Option | null>(null);
  const [parent, setParent] = useState<IssueRef | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const sending = useSending();
  const busy = sending.on;
  const [error, setError] = useState<string | null>(null);
  const toggle = (k: string) => () => setOpen((o) => (o === k ? null : k));
  const close = () => setOpen(null);
  const merge = (now: Option[], add: Option[], remove: Option[]) => [
    ...now.filter((o) => !remove.some((r) => r.id === o.id)),
    ...add.filter((a) => !now.some((o) => o.id === a.id)),
  ];
  const create = () =>
    sending.run(async () => {
      if (!title.trim()) return;
      setError(null);
      try {
        const is = await api.write({
          repo,
          op: "create",
          title: title.trim(),
          body,
          labels: labels.map((o) => o.id),
          assignees: assignees.map((o) => o.id),
          milestone: milestone?.id,
          type: type?.id,
          parent: parent?.id,
        });
        // made, even when it could not be read after: it is not made again
        dropTitle();
        dropBody();
        if (!is.warning)
          qc.setQueryData(issueKey(is.item.repo, is.item.number), is);
        navigate(`/github.com/${is.item.repo}/issues/${is.item.number}`, {
          replace: true,
        });
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    });
  const section = (
    k: string,
    label: string,
    value: React.ReactNode,
    picker: React.ReactNode,
  ) => (
    <section className="side-box">
      <h3 className="side-box-title">
        <span className="flex-auto">{label}</span>
        <button
          type="button"
          className="btn-octicon"
          aria-label={`Edit ${label.toLowerCase()}`}
          aria-expanded={open === k}
          onClick={toggle(k)}
        >
          <GearIcon size={14} />
        </button>
      </h3>
      {open === k && picker}
      {value}
    </section>
  );
  return (
    <article className="issue">
      <div className="issue-crumb color-fg-muted f6">
        <Link to={`/github.com/${repo}/issues`} className="Link--secondary">
          {repo}
        </Link>
      </div>
      <h1 className="issue-title">New issue</h1>
      {error && (
        <div className="flash flash-error mb-3" role="alert">
          {error}
        </div>
      )}
      <div className="issue-grid">
        <form
          className="issue-main"
          onSubmit={(e) => {
            e.preventDefault();
            void create();
          }}
        >
          <input
            className="form-control width-full mb-3 new-title"
            aria-label="Title"
            placeholder="Title"
            value={title}
            readOnly={busy}
            autoFocus
            onChange={(e) => setTitle(e.target.value)}
          />
          <Editor
            repo={repo}
            value={body}
            onChange={setBody}
            onSubmit={() => void create()}
            label="Description"
            placeholder="Add a description"
            rows={12}
            readOnly={busy}
          />
          <div className="editor-foot">
            <Link className="btn btn-sm" to={`/github.com/${repo}/issues`}>
              Cancel
            </Link>
            <button
              type="submit"
              className="btn btn-sm btn-primary"
              disabled={!title.trim() || busy}
            >
              {busy ? "Creating…" : "Create"}
            </button>
          </div>
        </form>
        <aside className="issue-side">
          {section(
            "assignees",
            "Assignees",
            assignees.length ? (
              assignees.map((a) => <div key={a.id}>{a.name}</div>)
            ) : (
              <span className="color-fg-muted">No one assigned</span>
            ),
            <Picker
              repo={repo}
              kind="assignees"
              title="Assign up to 10 people"
              chosen={(o) => assignees.some((a) => a.id === o.id)}
              onChange={(add, remove) =>
                setAssignees((now) => merge(now, add, remove))
              }
              onClose={close}
            />,
          )}
          {section(
            "labels",
            "Labels",
            labels.length ? (
              <div className="side-labels">
                {labels.map((l) => (
                  <LabelChip
                    key={l.id}
                    name={l.name}
                    color={l.color ?? "ededed"}
                  />
                ))}
              </div>
            ) : (
              <span className="color-fg-muted">No labels</span>
            ),
            <Picker
              repo={repo}
              kind="labels"
              title="Apply labels"
              chosen={(o) => labels.some((l) => l.id === o.id)}
              onChange={(add, remove) =>
                setLabels((now) => merge(now, add, remove))
              }
              onClose={close}
            />,
          )}
          {section(
            "type",
            "Type",
            type ? (
              <span>{type.name}</span>
            ) : (
              <span className="color-fg-muted">No type</span>
            ),
            <Picker
              repo={repo}
              kind="types"
              title="Set the issue type"
              chosen={(o) => o.id === type?.id}
              onPick={setType}
              onClear={type ? () => setType(null) : undefined}
              clearLabel="No type"
              onClose={close}
            />,
          )}
          {section(
            "milestone",
            "Milestone",
            milestone ? (
              <span>{milestone.name}</span>
            ) : (
              <span className="color-fg-muted">No milestone</span>
            ),
            <Picker
              repo={repo}
              kind="milestones"
              title="Set the milestone"
              chosen={(o) => o.id === milestone?.id}
              onPick={setMilestone}
              onClear={milestone ? () => setMilestone(null) : undefined}
              clearLabel="No milestone"
              onClose={close}
            />,
          )}
          {section(
            "parent",
            "Parent issue",
            parent ? (
              <span className="d-flex">
                <span className="flex-auto">
                  <StateIcon item={parent} /> {parent.title}{" "}
                  <span className="color-fg-muted">#{parent.number}</span>
                </span>
                <button
                  type="button"
                  className="btn-link f6"
                  onClick={() => setParent(null)}
                >
                  Remove
                </button>
              </span>
            ) : (
              <span className="color-fg-muted">None</span>
            ),
            <IssueFinder
              repo={repo}
              title="Add a parent issue"
              onPick={setParent}
              onClose={close}
            />,
          )}
        </aside>
      </div>
    </article>
  );
}
