import { CheckIcon, CopyIcon, DotFillIcon, LinkExternalIcon, XIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "./api";
import { Avatar } from "./Avatar";
import type { Commit, Pull } from "./gen/server";
import { ago } from "./time";
import * as Skel from "./Skeleton";
import { Person } from "./GitHub";

// CommitList is a pull request's commits, by the day they were made, the
// oldest first, as GitHub shows them.
export function CommitList({ p }: { p: Pull }) {
  const it = p.item;
  const q = useQuery({
    queryKey: ["commits", it.repo, it.number, p.headOid],
    queryFn: () => api.commits(it.repo, it.number, p.headOid),
    staleTime: 60_000,
  });
  if (q.isPending)
    return (
      <Skel.Pending label="Reading the commits">
        <Skel.Rows n={4} />
      </Skel.Pending>
    );
  if (q.isError) return <p className="color-fg-danger f6">Could not read the commits: {q.error.message}</p>;
  const { commits, total } = q.data;
  const days: [string, Commit[]][] = [];
  for (const c of commits) {
    const day = new Date(c.at).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });
    if (days.at(-1)?.[0] === day) days.at(-1)![1].push(c);
    else days.push([day, [c]]);
  }
  return (
    <div className="commits">
      {total > commits.length && (
        <p className="color-fg-muted f6">
          The last {commits.length} of {total} commits.{" "}
          <a href={`https://github.com/${it.repo}/pull/${it.number}/commits`} target="_blank" rel="noreferrer">
            All on GitHub
          </a>
        </p>
      )}
      {days.map(([day, cs]) => (
        <section key={day}>
          <h3 className="commits-day">Commits on {day}</h3>
          <div className="Box">
            {cs.map((c) => (
              <CommitRow key={c.oid} c={c} />
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

function CommitRow({ c }: { c: Commit }) {
  const [copied, setCopied] = useState(false);
  const copy = () =>
    void navigator.clipboard?.writeText(c.oid).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  return (
    <div className="Box-row commit-row">
      <div className="commit-main">
        <span className="commit-title">{c.headline}</span>
        <span className="commit-meta f6 color-fg-muted">
          <Avatar login={c.author} size={16} /> <Person login={c.author} /> committed {ago(c.at)}
        </span>
      </div>
      <CommitChecks state={c.checks} />
      <button type="button" className="btn btn-sm commit-sha" aria-label={`Copy ${c.oid.slice(0, 7)}`} onClick={copy}>
        <code>{copied ? "Copied" : c.oid.slice(0, 7)}</code> <CopyIcon size={14} />
      </button>
      {c.url && (
        <a className="btn-octicon" href={c.url} target="_blank" rel="noreferrer" aria-label={`Open ${c.oid.slice(0, 7)} on GitHub`}>
          <LinkExternalIcon size={16} />
        </a>
      )}
    </div>
  );
}

function CommitChecks({ state }: { state?: string }) {
  switch (state) {
    case "SUCCESS":
      return <CheckIcon className="color-fg-success" aria-label="Checks passed" />;
    case "FAILURE":
    case "ERROR":
      return <XIcon className="color-fg-danger" aria-label="Checks failed" />;
    case "PENDING":
    case "EXPECTED":
      return <DotFillIcon className="color-fg-attention" aria-label="Checks running" />;
  }
  return null;
}
