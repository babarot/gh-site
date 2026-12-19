import { useQuery, useQueryClient } from "@tanstack/react-query";
import { BulkDialog, LastJob, opLabels, opsFor, type Chosen } from "./Bulk";
import type { BulkItem } from "./gen/server";
import { Fragment, useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { useParams, useSearchParams } from "react-router";
import { api } from "./api";
import type { PRStatus, SearchResult, View } from "./gen/server";
import { useUnread } from "./unread";
import { ItemRow } from "./ItemRow";
import { scopeLabel, useScope } from "./scope";
import { ago } from "./time";
import { useStatuses } from "./useStatuses";

const defaultLimit = 100;

// refreshEvery is how often a list on screen asks the server again: as
// often as the server reads a page of it from GitHub again.
const refreshEvery = 60_000;

export function listKey(q: string, scope: string, limit: number) {
  return ["list", q, scope, limit] as const;
}

// ListPage is a view from the sidebar (/views/:id), or a search (/search),
// narrowed to the scope. ?q= puts another query in place of the view's.
export function ListPage({ views, login }: { views: View[]; login?: string }) {
  const { id } = useParams();
  const [params, setParams] = useSearchParams();
  const [scope] = useScope();
  const view = id ? views.find((v) => v.id === id) : undefined;
  if (id && !view) {
    return <Blank title="No such view">There is no view named {id}. The views are in the sidebar.</Blank>;
  }
  const q = params.get("q") ?? view?.query ?? "";
  const limit = view && q === view.query ? view.limit : defaultLimit;
  const title = view && q === view.query ? view.name : "Search";
  return (
    <SearchList
      key={id ?? "search"}
      heading={<h2 className="f3 text-normal">{title}</h2>}
      q={q}
      scope={scope}
      limit={limit}
      login={login}
      action={view && q === view.query ? view.action : undefined}
      onQuery={(next) => setParams((p) => (next === view?.query ? p.delete("q") : p.set("q", next), p))}
    />
  );
}

// SearchList is a list of the issues and pull requests a query finds,
// with a box to change the query.
export function SearchList(props: {
  heading?: React.ReactNode;
  q: string;
  scope: string;
  limit?: number;
  login?: string;
  // action is the change offered first for what is chosen.
  action?: string;
  onQuery: (q: string) => void;
}) {
  const { heading, q, scope, login, onQuery } = props;
  const limit = props.limit ?? defaultLimit;
  const key = listKey(q, scope, limit);
  const queries = useQueryClient();
  // The server decides whether to read GitHub again; asking it is cheap.
  // So the list asks whenever it is opened, the page is shown again, and
  // every minute while it is shown.
  const list = useQuery({
    queryKey: key,
    queryFn: () => api.search({ q, scope, limit, page: 1 }),
    enabled: q !== "",
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: true,
    refetchInterval: refreshEvery,
  });

  const [loading, setLoading] = useState(0);
  const [pageError, setPageError] = useState<string | null>(null);
  const loadPage = useCallback(
    (page: number) => {
      if (loading) return;
      setLoading(page);
      api.search({ q, scope, limit, page }).then(
        (r) => {
          queries.setQueryData(listKey(q, scope, limit), r);
          setPageError(null);
          setLoading(0);
        },
        (err: unknown) => {
          setPageError(err instanceof Error ? err.message : String(err));
          setLoading(0);
        },
      );
    },
    [loading, q, scope, limit, queries],
  );

  const listRef = useRef<HTMLUListElement>(null);
  const statuses = useStatuses(listRef, list.data);

  const data = list.data;
  const [chosen, setChosen] = useState<Map<string, Chosen>>(new Map());
  const [dialog, setDialog] = useState<{ op: string; job?: string } | null>(null);
  const [lastJob, setLastJob] = useState<string | null>(null);
  const choose = (row: SearchResult["rows"][number], on: boolean) =>
    setChosen((m) => {
      const next = new Map(m);
      const it = row.item;
      if (on) next.set(it.id, { repo: it.repo, number: it.number, id: it.id, pr: it.pr, state: it.state, head: statuses[it.id]?.headOid ?? "" });
      else next.delete(it.id);
      return next;
    });
  const chooseAll = (on: boolean) => {
    if (!on || !data) return setChosen(new Map());
    const next = new Map<string, Chosen>();
    for (const r of data.rows)
      next.set(r.item.id, { repo: r.item.repo, number: r.item.number, id: r.item.id, pr: r.item.pr, state: r.item.state, head: statuses[r.item.id]?.headOid ?? "" });
    setChosen(next);
  };
  return (
    <div className="list">
      <div className="list-head">
        {heading}
        <QueryForm q={q} onSubmit={onQuery} />
        {data && <ListInfo data={data} scope={scope} login={login} />}
      </div>
      {data && data.rows.length > 0 && (
        <BulkBar
          chosen={[...chosen.values()]}
          total={data.rows.length}
          action={props.action}
          lastJob={lastJob}
          onAll={chooseAll}
          onOp={(op) => setDialog({ op })}
          onLastJob={() => lastJob && setDialog({ op: "", job: lastJob })}
        />
      )}
      {dialog && (
        <ChosenDialog
          op={dialog.op}
          job={dialog.job}
          chosen={[...chosen.values()]}
          titles={new Map(data?.rows.map((r) => [`${r.item.repo}#${r.item.number}`, r.item.title]))}
          onJob={(id) => {
            setLastJob(id);
            setChosen(new Map());
            setDialog({ op: dialog.op, job: id });
          }}
          onClose={() => setDialog(null)}
        />
      )}
      {list.isPending && q !== "" && <p className="color-fg-muted p-3">Loading…</p>}
      {list.isError && (
        <div className="flash flash-error" role="alert">
          Could not read the list: {list.error.message}
        </div>
      )}
      {data && data.rows.length === 0 && <Blank title="Nothing here">No issue or pull request matches {data.query}.</Blank>}
      {data && data.rows.length > 0 && (
        <Rows data={data} statuses={statuses} listRef={listRef} loading={loading} onPage={loadPage} chosen={chosen} onChoose={choose} />
      )}
      {pageError && (
        <div className="flash flash-error mt-2" role="alert">
          Could not read more: {pageError}
        </div>
      )}
    </div>
  );
}

// BulkBar chooses all, and offers the changes that can be made to what is
// chosen: the first as a button, the rest in a menu.
function BulkBar(props: {
  chosen: Chosen[];
  total: number;
  action?: string;
  lastJob: string | null;
  onAll: (on: boolean) => void;
  onOp: (op: string) => void;
  onLastJob: () => void;
}) {
  const { chosen, total, lastJob, onAll, onOp } = props;
  const ops = chosen.length ? opsFor(chosen, props.action) : { rest: [] };
  return (
    <div className="bulk-bar">
      <label className="bulk-all">
        <input
          type="checkbox"
          checked={chosen.length > 0 && chosen.length === total}
          ref={(el) => {
            if (el) el.indeterminate = chosen.length > 0 && chosen.length < total;
          }}
          onChange={(e) => onAll(e.target.checked)}
          aria-label="Select all"
        />
        {chosen.length > 0 ? `${chosen.length} selected` : "Select"}
      </label>
      {chosen.length > 0 && (
        <>
          {ops.lead && (
            <button className="btn btn-sm btn-primary" type="button" onClick={() => onOp(ops.lead!)}>
              {opLabels[ops.lead]}
            </button>
          )}
          <select className="form-select select-sm" aria-label="More actions" value="" onChange={(e) => e.target.value && onOp(e.target.value)}>
            <option value="">{ops.lead ? "More…" : "Actions…"}</option>
            {ops.rest.map((o) => (
              <option key={o} value={o}>
                {opLabels[o]}
              </option>
            ))}
          </select>
        </>
      )}
      {lastJob && (
        <span className="bulk-last">
          <LastJob id={lastJob} onOpen={props.onLastJob} />
        </span>
      )}
    </div>
  );
}

// ChosenDialog turns what is chosen into a job's items: a pull request
// whose head was not read is left out, as it cannot be pinned.
function ChosenDialog(props: {
  op: string;
  job?: string;
  chosen: Chosen[];
  titles: Map<string, string>;
  onJob: (id: string) => void;
  onClose: () => void;
}) {
  const { op, chosen } = props;
  const pinned = ["approveMerge", "approve", "merge"].includes(op);
  const items: BulkItem[] = [];
  const skipped: BulkItem[] = [];
  for (const c of chosen) {
    const it: BulkItem = { repo: c.repo, number: c.number, id: c.id, pr: c.pr, steps: [] };
    if (pinned && !c.head) skipped.push({ ...it, state: "skipped", result: "Its checks and head were not read yet: scroll to it, then choose it again" });
    else items.push(pinned ? { ...it, head: c.head } : it);
  }
  return (
    <BulkDialog op={op} items={items} skipped={skipped} titles={props.titles} job={props.job} onJob={props.onJob} onClose={props.onClose} />
  );
}

function QueryForm({ q, onSubmit }: { q: string; onSubmit: (q: string) => void }) {
  const [text, setText] = useState(q);
  useEffect(() => setText(q), [q]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (text.trim()) onSubmit(text.trim());
  };
  return (
    <form className="qform" onSubmit={submit}>
      <input className="form-control" value={text} onChange={(e) => setText(e.target.value)} aria-label="Query" spellCheck={false} />
    </form>
  );
}

function readAt(iso: string): string {
  const a = ago(iso);
  return a === "now" ? "read just now" : /^\d+[mhd]$/.test(a) ? `read ${a} ago` : `read on ${a}`;
}

function ListInfo({ data, scope, login }: { data: SearchResult; scope: string; login?: string }) {
  return (
    <p className="list-info color-fg-muted f6">
      {data.total.toLocaleString("en-US")} {data.total === 1 ? "result" : "results"}
      {scope !== "all" && !data.scoped && <> · the query names its own owner, so the scope {scopeLabel(scope, login)} is not applied</>}
      {data.fetchedAt && <> · {readAt(data.fetchedAt)}</>}
      {data.refreshing && <> · refreshing…</>}
    </p>
  );
}

// Rows are the list's rows. Rows read before the first page was read again
// are dim; scrolling to them reads their page again, and scrolling to the
// end reads the next page.
function Rows(props: {
  data: SearchResult;
  statuses: Record<string, PRStatus>;
  listRef: React.RefObject<HTMLUListElement | null>;
  loading: number;
  onPage: (page: number) => void;
  chosen: Map<string, Chosen>;
  onChoose: (row: SearchResult["rows"][number], on: boolean) => void;
}) {
  const { data, statuses, listRef, loading, onPage, chosen, onChoose } = props;
  const unread = useUnread();
  const firstStale = data.rows.findIndex((r) => r.stale);
  const lastPage = data.rows.at(-1)?.page ?? 1;
  const rows = data.rows.map((r, i) => (
    <Fragment key={r.item.id}>
      {i === firstStale && <WhenSeen onSeen={() => onPage(r.page)} />}
      <ItemRow
        row={r}
        status={statuses[r.item.id]}
        unread={unread.items.has(`${r.item.repo}#${r.item.number}`)}
        selected={chosen.has(r.item.id)}
        onSelect={(on) => onChoose(r, on)}
      />
    </Fragment>
  ));
  return (
    <>
      <ul className="Box irows" ref={listRef}>
        {rows}
      </ul>
      {data.more && firstStale < 0 && (
        <div className="more">
          <WhenSeen onSeen={() => onPage(lastPage + 1)} />
          <button className="btn btn-sm" type="button" disabled={loading > 0} onClick={() => onPage(lastPage + 1)}>
            {loading ? "Loading…" : "Load more"}
          </button>
        </div>
      )}
    </>
  );
}


// WhenSeen calls onSeen when it scrolls into view.
function WhenSeen({ onSeen }: { onSeen: () => void }) {
  const ref = useRef<HTMLLIElement>(null);
  const seen = useRef(onSeen);
  seen.current = onSeen;
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && seen.current(), { rootMargin: "300px" });
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return <li ref={ref} className="when-seen" aria-hidden="true" />;
}

export function Blank({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="blankslate">
      <h3 className="blankslate-heading">{title}</h3>
      <p>{children}</p>
    </div>
  );
}
