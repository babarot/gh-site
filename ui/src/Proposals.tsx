import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "./api";
import { BulkDialog, opLabels } from "./Bulk";
import type { Proposal } from "./gen/server";
import { Blank } from "./ListPage";
import { ItemLink } from "./ItemRow";
import { ago } from "./time";

// useProposals are what an AI outside gh-site proposed through gh site mcp.
export function useProposals() {
  return useQuery({ queryKey: ["proposals"], queryFn: api.proposals, staleTime: 30_000 });
}

// ProposalsPage lists what an AI outside gh-site proposed, for the user to
// review and run, or dismiss. Nothing of it runs on its own.
export function ProposalsPage() {
  const proposals = useProposals();
  const queries = useQueryClient();
  const dismiss = useMutation({
    mutationFn: (id: string) => api.dismissProposal(id),
    onSettled: () => queries.invalidateQueries({ queryKey: ["proposals"] }),
  });
  const [open, setOpen] = useState<{ p: Proposal; job?: string } | null>(null);
  const list = proposals.data?.proposals ?? [];
  return (
    <div className="proposals">
      <h2 className="f3 text-normal mb-1">Proposals</h2>
      <p className="f6 color-fg-muted mt-0">
        Changes an AI proposed through <code>gh site mcp</code>. Nothing is changed until you review one and run it.
      </p>
      {proposals.isError && <div className="flash flash-error">Could not read the proposals: {proposals.error.message}</div>}
      {proposals.data && list.length === 0 && <Blank title="No proposals">An AI's proposals show here.</Blank>}
      {list.map((p) => (
        <section key={p.id} className="proposal" aria-label={`${opLabels[p.op] ?? p.op} ${p.items.length}`}>
          <div className="proposal-head">
            <strong>
              {opLabels[p.op] ?? p.op} · {p.items.length}
            </strong>
            {p.label && <span className="f6 color-fg-muted">label {p.label}</span>}
            <span className="f6 color-fg-muted ml-auto">{ago(p.createdAt)}</span>
          </div>
          {p.summary && <p className="proposal-summary">{p.summary}</p>}
          {p.body && <pre className="proposal-body">{p.body}</pre>}
          <ul className="proposal-items">
            {p.items.map((it) => (
              <li key={`${it.repo}#${it.number}`}>
                <ItemLink item={it}>{it.title}</ItemLink> <span className="f6 color-fg-muted">
                  {it.repo}#{it.number}
                </span>
              </li>
            ))}
          </ul>
          <div className="proposal-acts">
            <button className="btn btn-sm" type="button" disabled={dismiss.isPending} onClick={() => dismiss.mutate(p.id)}>
              Dismiss
            </button>
            <button className="btn btn-sm btn-primary" type="button" onClick={() => setOpen({ p })}>
              Review and run…
            </button>
          </div>
        </section>
      ))}
      {open && (
        <BulkDialog
          op={open.p.op}
          job={open.job}
          items={open.p.items.map((it) => ({ repo: it.repo, number: it.number, id: it.id, pr: it.pr, head: it.head || undefined, steps: [] }))}
          args={{ label: open.p.label, body: open.p.body, project: open.p.project, field: open.p.field, option: open.p.option }}
          titles={new Map(open.p.items.map((it) => [`${it.repo}#${it.number}`, it.title]))}
          onJob={(id) => {
            setOpen({ p: open.p, job: id });
            dismiss.mutate(open.p.id);
          }}
          onClose={() => setOpen(null)}
        />
      )}
    </div>
  );
}
