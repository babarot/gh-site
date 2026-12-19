import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckIcon, ClockIcon, DotFillIcon, SkipIcon, XIcon } from "@primer/octicons-react";
import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { BulkItem, BulkJob, BulkRequest, Option } from "./gen/server";

// The changes a bulk job makes, as the server names them, and what the
// page calls them.
export const opLabels: Record<string, string> = {
  approveMerge: "Approve and merge",
  approve: "Approve",
  merge: "Merge",
  addLabel: "Add label",
  removeLabel: "Remove label",
  assign: "Assign me",
  unassign: "Unassign me",
  comment: "Comment",
  close: "Close",
  reopen: "Reopen",
  setField: "Set Project field",
  read: "Mark as read",
  done: "Done",
};

const pullOps = ["approveMerge", "approve", "merge"];
const issueOps = ["setField"];
const bothOps = ["addLabel", "removeLabel", "assign", "unassign", "comment", "close", "reopen"];

// Chosen is an issue or pull request chosen in a list: head is the commit
// a pull request was at when it was shown, "" when its status was not read.
export type Chosen = { repo: string; number: number; id: string; pr: boolean; state: string; head: string };

// opsFor are the changes that can be made to all of what is chosen: the
// one offered first (the view's, or for pull requests Approve and merge),
// if any, and the rest.
export function opsFor(chosen: Chosen[], first?: string): { lead?: string; rest: string[] } {
  const prs = chosen.every((c) => c.pr);
  const issues = chosen.every((c) => !c.pr);
  const ops = [...(prs ? pullOps : []), ...bothOps, ...(issues ? issueOps : [])];
  const lead = first && ops.includes(first) ? first : prs ? "approveMerge" : undefined;
  return { lead, rest: ops.filter((o) => o !== lead) };
}

const stepLabels: Record<string, string> = { approve: "Approve", wait: "Wait for checks", merge: "Merge" };

function StepChip({ name, state, op }: { name: string; state: string; op: string }) {
  const icon =
    state === "done" ? (
      <CheckIcon size={12} />
    ) : state === "failed" ? (
      <XIcon size={12} />
    ) : state === "running" ? (
      <DotFillIcon size={12} />
    ) : state === "canceled" ? (
      <SkipIcon size={12} />
    ) : (
      <ClockIcon size={12} />
    );
  return (
    <span className={`bulk-step bulk-step-${state || "pending"}`}>
      {icon} {stepLabels[name] ?? opLabels[op] ?? name}
    </span>
  );
}

function itemName(it: BulkItem, titles: Map<string, string>): string {
  if (it.thread) return titles.get(it.thread) ?? `Notification ${it.thread}`;
  return titles.get(`${it.repo}#${it.number}`) ?? `${it.repo}#${it.number}`;
}

const itemStates: Record<string, string> = {
  pending: "Waiting",
  running: "Running",
  waiting: "Waiting for checks",
  done: "Done",
  skipped: "Skipped",
  failed: "Failed",
  canceled: "Canceled",
};

function Items(props: {
  items: BulkItem[];
  op: string;
  titles: Map<string, string>;
  showState: boolean;
  // left are the items left out of what runs, when they can be.
  left?: Set<number>;
  onLeave?: (i: number, out: boolean) => void;
}) {
  const { items, op, titles, showState, left, onLeave } = props;
  return (
    <ul className="bulk-items">
      {items.map((it, i) => (
        <li key={i} className={`bulk-item bulk-item-${it.state || "pending"}${left?.has(i) ? " bulk-item-left" : ""}`}>
          <div className="bulk-item-head">
            {onLeave && it.state !== "skipped" && (
              <input
                type="checkbox"
                checked={!left?.has(i)}
                onChange={(e) => onLeave(i, !e.target.checked)}
                aria-label={`Include ${itemName(it, titles)}`}
              />
            )}
            <span className="bulk-item-name">{itemName(it, titles)}</span>
            {it.thread ? null : (
              <span className="color-fg-muted f6">
                {it.repo}#{it.number}
              </span>
            )}
            {showState && it.state && <span className="bulk-item-state f6">{itemStates[it.state] ?? it.state}</span>}
          </div>
          {it.state === "skipped" || (it.result && it.state !== "done") ? (
            <div className="f6 color-fg-muted">{it.result}</div>
          ) : (
            <div className="bulk-steps">
              {it.steps.map((s, k) => (
                <StepChip key={k} name={s.name} state={showState ? s.state : "pending"} op={op} />
              ))}
              {it.method && it.steps.some((s) => s.name === "merge") && <span className="f6 color-fg-muted">{it.method.toLowerCase()}</span>}
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}

// ArgsForm asks what the change is made with: the label, the comment, or
// the Project field's option.
function ArgsForm({ op, repo, args, onArgs }: { op: string; repo: string; args: Partial<BulkRequest>; onArgs: (a: Partial<BulkRequest>) => void }) {
  const labels = useQuery({ queryKey: ["options", repo, "labels"], queryFn: () => api.options(repo, "labels"), enabled: op === "addLabel" || op === "removeLabel" });
  const projects = useQuery({ queryKey: ["options", repo, "projects"], queryFn: () => api.options(repo, "projects"), enabled: op === "setField" });
  const fields = useQuery({
    queryKey: ["options", repo, "fields", args.project],
    queryFn: () => api.options(repo, "fields", args.project ?? ""),
    enabled: op === "setField" && !!args.project,
  });
  if (op === "addLabel" || op === "removeLabel")
    return (
      <label className="bulk-arg">
        Label
        <input
          className="form-control"
          list="bulk-labels"
          aria-label="Label"
          value={args.label ?? ""}
          onChange={(e) => onArgs({ ...args, label: e.target.value })}
          placeholder="bug"
          autoComplete="off"
        />
        <datalist id="bulk-labels">
          {(labels.data?.options ?? []).map((l) => (
            <option key={l.id} value={l.name} />
          ))}
        </datalist>
        <span className="f6 color-fg-muted text-normal">By name, in each item's repository. The suggestions are {repo}'s.</span>
      </label>
    );
  if (op === "comment")
    return (
      <label className="bulk-arg">
        Comment
        <textarea className="form-control" rows={4} value={args.body ?? ""} onChange={(e) => onArgs({ ...args, body: e.target.value })} />
      </label>
    );
  if (op === "setField") {
    const opts: Option[] = fields.data?.options ?? [];
    return (
      <>
        <label className="bulk-arg">
          Project
          <select className="form-select" value={args.project ?? ""} onChange={(e) => onArgs({ ...args, project: e.target.value, field: "", option: "" })}>
            <option value="">Choose a Project of {repo}</option>
            {(projects.data?.options ?? []).map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
        {args.project && (
          <label className="bulk-arg">
            Value
            <select
              className="form-select"
              value={args.option ? `${args.field} ${args.option}` : ""}
              onChange={(e) => {
                const [field, option] = e.target.value.split(" ");
                onArgs({ ...args, field, option });
              }}
            >
              <option value="">Choose a field's value</option>
              {opts.map((o) => (
                <option key={o.id} value={`${o.fieldId} ${o.id}`}>
                  {o.field}: {o.name}
                </option>
              ))}
            </select>
          </label>
        )}
      </>
    );
  }
  return null;
}

function ready(op: string, a: Partial<BulkRequest>): boolean {
  if (op === "addLabel" || op === "removeLabel") return !!a.label?.trim();
  if (op === "comment") return !!a.body?.trim();
  if (op === "setField") return !!a.project && !!a.field && !!a.option;
  return true;
}

// BulkDialog confirms a change to many items, then follows the job that
// makes it until it ends. Closing it does not stop the job.
export function BulkDialog(props: {
  op: string;
  items: BulkItem[];
  titles: Map<string, string>;
  // skipped are items left out before asking the server, with why.
  skipped?: BulkItem[];
  job?: string;
  // args are what the change is made with, to begin with: a proposal's.
  args?: Partial<BulkRequest>;
  // notice is shown above what the dialog plans
  notice?: React.ReactNode;
  onJob: (id: string) => void;
  onClose: () => void;
}) {
  const { op, items, titles, onJob, onClose } = props;
  const [args, setArgs] = useState<Partial<BulkRequest>>(props.args ?? {});
  const [left, setLeft] = useState<Set<number>>(new Set());
  const [plan, setPlan] = useState<BulkItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const needsArgs = ["addLabel", "removeLabel", "comment", "setField"].includes(op);
  const request = (its: BulkItem[]): BulkRequest => ({ op, items: its, ...args }) as BulkRequest;

  const doPlan = () => {
    if (items.length === 0) return setPlan(props.skipped ?? []);
    setBusy(true);
    setError(null);
    api.planBulk(request(items)).then(
      (p) => {
        setPlan([...p.items, ...(props.skipped ?? [])]);
        setBusy(false);
      },
      (e: Error) => {
        setError(e.message);
        setBusy(false);
      },
    );
  };
  // what needs nothing more is planned at once
  const planned = useRef(false);
  useEffect(() => {
    if (!props.job && !needsArgs && !planned.current) {
      planned.current = true;
      doPlan();
    }
  });

  const run = () => {
    if (!plan) return;
    setBusy(true);
    setError(null);
    api.startBulk(request(plan.filter((p, i) => p.state !== "skipped" && p.steps.length > 0 && !left.has(i)))).then(
      (j) => {
        setBusy(false);
        onJob(j.id);
      },
      (e: Error) => {
        setError(e.message);
        setBusy(false);
      },
    );
  };

  const runnable = plan?.filter((p, i) => p.state !== "skipped" && p.steps.length > 0 && !left.has(i)).length ?? 0;
  const label = opLabels[op] ?? op;
  return (
    <div className="bulk-back" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="bulk-dialog" role="dialog" aria-label={label || "Bulk change"}>
        <div className="bulk-dialog-head">
          <h2 className="f4">{props.job ? <JobTitle id={props.job} /> : `${label} · ${items.length + (props.skipped?.length ?? 0)}`}</h2>
          <button className="btn-octicon" type="button" aria-label="Close" onClick={onClose}>
            <XIcon />
          </button>
        </div>
        {props.job ? (
          <JobView id={props.job} titles={titles} />
        ) : (
          <>
            <div className="bulk-dialog-body">
              {props.notice}
              {needsArgs && <ArgsForm op={op} repo={items[0]?.repo ?? ""} args={args} onArgs={(a) => (setArgs(a), setPlan(null))} />}
              {error && (
                <div className="flash flash-error" role="alert">
                  {error}
                </div>
              )}
              {busy && !plan && <p className="color-fg-muted">Reading each one as it is now…</p>}
              {plan && (
                <Items
                  items={plan}
                  op={op}
                  titles={titles}
                  showState={false}
                  left={left}
                  onLeave={(i, out) =>
                    setLeft((s) => {
                      const next = new Set(s);
                      if (out) next.add(i);
                      else next.delete(i);
                      return next;
                    })
                  }
                />
              )}
            </div>
            <div className="bulk-dialog-foot">
              {plan && runnable < plan.length && <span className="f6 color-fg-muted mr-auto">{plan.length - runnable} not run</span>}
              <button className="btn" type="button" onClick={onClose}>
                Cancel
              </button>
              {needsArgs && !plan ? (
                <button className="btn btn-primary" type="button" disabled={busy || !ready(op, args)} onClick={doPlan}>
                  Review
                </button>
              ) : (
                <button className="btn btn-primary" type="button" disabled={busy || runnable === 0} onClick={run}>
                  {label} {runnable}
                </button>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}

// JobTitle is what a job changes, and how many.
function JobTitle({ id }: { id: string }) {
  const job = useQuery({ queryKey: ["bulk", id], queryFn: () => api.bulkJob(id) });
  if (!job.data) return null;
  return (
    <>
      {opLabels[job.data.op] ?? job.data.op} · {job.data.items.length}
    </>
  );
}

// JobView follows a running job: the server tells when it moves on, and
// it is asked now and then besides.
function JobView({ id, titles }: { id: string; titles: Map<string, string> }) {
  const queries = useQueryClient();
  const job = useQuery({
    queryKey: ["bulk", id],
    queryFn: () => api.bulkJob(id),
    refetchInterval: (q) => (q.state.data?.state === "running" ? 5000 : false),
  });
  const [stopping, setStopping] = useState(false);
  const j = job.data;
  const ended = j && j.state !== "running";
  useEffect(() => {
    // what was changed shows in the lists and pages
    if (ended) void queries.invalidateQueries({ predicate: (q) => ["list", "home", "inbox", "issue", "pull"].includes(q.queryKey[0] as string) });
  }, [ended, queries]);
  if (job.isError) return <div className="flash flash-error">Could not read the job: {job.error.message}</div>;
  if (!j) return <p className="color-fg-muted p-3">Loading…</p>;
  return (
    <>
      <div className="bulk-dialog-body">
        <p className="f6 color-fg-muted" role="status">
          {summary(j)}
        </p>
        <Items items={j.items} op={j.op} titles={titles} showState />
      </div>
      <div className="bulk-dialog-foot">
        {j.state === "running" && (
          <button
            className="btn btn-danger"
            type="button"
            disabled={stopping}
            onClick={() => {
              setStopping(true);
              api.cancelBulk(id).then((next) => queries.setQueryData(["bulk", id], next), () => setStopping(false));
            }}
          >
            Stop
          </button>
        )}
      </div>
    </>
  );
}

// summary counts a job's items by how they went.
export function summary(j: BulkJob): string {
  const n = (s: string) => j.items.filter((i) => i.state === s).length;
  const parts = [`${n("done")} done`];
  if (n("failed")) parts.push(`${n("failed")} failed`);
  if (n("skipped")) parts.push(`${n("skipped")} skipped`);
  if (n("canceled")) parts.push(`${n("canceled")} canceled`);
  const left = n("pending") + n("running") + n("waiting");
  const head = j.state === "running" ? `Running, ${left} left` : j.state === "canceled" ? "Stopped" : "Finished";
  return `${head}: ${parts.join(", ")}`;
}

// LastJob is the job last started from a page, to open again.
export function LastJob({ id, onOpen }: { id: string; onOpen: () => void }) {
  const job = useQuery({ queryKey: ["bulk", id], queryFn: () => api.bulkJob(id) });
  if (!job.data) return null;
  return (
    <button className="btn-link f6" type="button" onClick={onOpen}>
      {opLabels[job.data.op] ?? job.data.op}: {summary(job.data)}
    </button>
  );
}
