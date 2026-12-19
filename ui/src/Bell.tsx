import { BellIcon, CheckCircleIcon, SyncIcon, XCircleIcon } from "@primer/octicons-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useState } from "react";
import { createPortal } from "react-dom";
import { api } from "./api";
import { BulkDialog, opLabels } from "./Bulk";
import type { BulkJob } from "./gen/server";
import { Popover } from "./Popover";
import { ago } from "./time";

// jobsKey is the list of the jobs gh-site keeps, for the bell.
export const jobsKey = ["bulk"];

// Bell says what gh-site does in the background, the changes made to many
// items at once: how far those running are, and how those that ended
// went. Its count is the jobs running and those that ended since it was
// last opened; opening it marks those as seen, on every device.
export function Bell() {
  const queries = useQueryClient();
  const jobs = useQuery({ queryKey: jobsKey, queryFn: () => api.bulkJobs() });
  const [open, setOpen] = useState(false);
  const [job, setJob] = useState<string | null>(null);
  const close = useCallback(() => setOpen(false), []);
  const list = jobs.data?.jobs ?? [];
  const count = list.filter((j) => j.state === "running" || !j.seen).length;
  const toggle = () => {
    if (!open && list.some((j) => j.state !== "running" && !j.seen))
      void api.seeBulk().then(() => queries.invalidateQueries({ queryKey: jobsKey, exact: true }));
    setOpen(!open);
  };
  return (
    <span className="hdr-bell">
      <button
        className="btn-octicon"
        type="button"
        aria-label={count ? `gh-site activity, ${count} new` : "gh-site activity"}
        title="gh-site activity"
        aria-expanded={open}
        onClick={toggle}
      >
        <BellIcon />
        {count > 0 && <span className="hdr-bell-count">{count}</span>}
      </button>
      {open && (
        <Popover title="gh-site activity" onClose={close}>
          {list.length === 0 ? (
            <p className="color-fg-muted f6 m-2">Nothing yet. Changes made to many items at once show here while they run, and for a day after.</p>
          ) : (
            <ul className="jobs">
              {list.map((j) => (
                <li key={j.id}>
                  <button type="button" className="job-row" onClick={() => (setOpen(false), setJob(j.id))}>
                    <JobRow j={j} />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Popover>
      )}
      {/* out of the header, whose layer is below the pages' bars */}
      {job && createPortal(<BulkDialog op="" items={[]} titles={new Map()} job={job} onJob={() => {}} onClose={() => setJob(null)} />, document.body)}
    </span>
  );
}

function JobRow({ j }: { j: BulkJob }) {
  const total = j.items.length;
  const n = (s: string) => j.items.filter((i) => i.state === s).length;
  const ended = total - n("pending") - n("running") - n("waiting");
  const failed = n("failed");
  const running = j.state === "running";
  return (
    <>
      <span className={`job-icon${running ? " color-fg-attention" : failed ? " color-fg-danger" : " color-fg-success"}`}>
        {running ? <SyncIcon /> : failed ? <XCircleIcon /> : <CheckCircleIcon />}
      </span>
      <span className="job-main">
        <b>{opLabels[j.op] ?? j.op}</b>
        <span className={failed && !running ? "color-fg-danger" : "color-fg-muted"}>
          {running ? `${ended} of ${total} done` : failed ? `${failed} of ${total} failed` : j.state === "canceled" ? `Stopped after ${n("done")} of ${total}` : `${total} ${total === 1 ? "item" : "items"} done`}
        </span>
        {running && (
          <span className="step-prog job-prog" aria-hidden="true">
            <i style={{ width: `${Math.round((100 * ended) / Math.max(total, 1))}%` }} />
          </span>
        )}
        <small className="color-fg-muted">
          {running ? "Running" : "Finished"} · {ago(j.endedAt || j.startedAt)}
        </small>
      </span>
      {!running && !j.seen && <span className="job-new" aria-label="New" />}
    </>
  );
}
