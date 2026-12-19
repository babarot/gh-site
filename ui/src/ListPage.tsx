import { useQuery, useQueryClient } from "@tanstack/react-query";
import { BulkDialog, LastJob, opLabels, opsFor, type Chosen } from "./Bulk";
import type { BulkItem } from "./gen/server";
import { CheckIcon, EyeIcon, IssueOpenedIcon } from "@primer/octicons-react";
import { Fragment, useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";
import { api } from "./api";
import type { PRStatus, Pull, Row, SearchResult, View } from "./gen/server";
import { useUnread } from "./unread";
import { ItemRow, itemPath } from "./ItemRow";
import { NotSeen, OneByOne, type Step } from "./OneByOne";
import { ItemPreview } from "./Preview";
import { pullKey } from "./PullPage";
import { scopeLabel, useScope } from "./scope";
import { ago } from "./time";
import { useStatuses } from "./useStatuses";

const defaultLimit = 100;

// refreshEvery is how often a list on screen asks the server again: as
// often as the server reads a page of it from GitHub again.
const refreshEvery = 60_000;

// sectionWords put a view's section before its name in its heading.
const sectionWords: Record<string, string> = { pulls: "PRs · ", issues: "Issues · " };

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
  const title = view && q === view.query ? `${sectionWords[view.section] ?? ""}${view.name}` : "Search";
  return (
    <SearchList
      key={id ?? "search"}
      heading={<h2 className="f3">{title}</h2>}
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
  const onScreen = useStatuses(listRef, list.data);
  // more are statuses read for items not scrolled to: the mergeable ones
  // chosen at once
  const [more, setMore] = useState<Record<string, PRStatus>>({});
  const statuses = { ...more, ...onScreen };

  const data = list.data;
  const [chosen, setChosen] = useState<Map<string, Chosen>>(new Map());
  const [dialog, setDialog] = useState<{ op: string; job?: string } | null>(null);
  const [lastJob, setLastJob] = useState<string | null>(null);
  // a pull request's head is pinned when it is chosen: the commit whose
  // diff its preview shows, else its status in the list, else the pull
  // request as read
  const shown = useRef(new Map<string, string>());
  const onShown = useCallback((id: string, head: string) => void shown.current.set(id, head), []);
  const chosenOf = (row: Row): Chosen => {
    const it = row.item;
    const head = shown.current.get(it.id) || statuses[it.id]?.headOid || queries.getQueryData<Pull>(pullKey(it.repo, it.number))?.headOid || "";
    return { repo: it.repo, number: it.number, id: it.id, pr: it.pr, state: it.state, head };
  };
  const chooseMany = (rows: Row[], on: boolean) =>
    setChosen((m) => {
      const next = new Map(m);
      for (const r of rows) {
        if (on) next.set(r.item.id, chosenOf(r));
        else next.delete(r.item.id);
      }
      return next;
    });
  const choose = (row: Row, on: boolean) => chooseMany([row], on);
  const chooseAll = (on: boolean) => {
    if (!on || !data) return setChosen(new Map());
    setChosen(new Map(data.rows.map((r) => [r.item.id, chosenOf(r)])));
  };
  // chooseMergeable reads the statuses of rows' pull requests and chooses
  // those that merge now: open, no draft, no conflict, no check failing
  const chooseMergeable = async (rows: Row[]) => {
    const prs = rows.filter((r) => r.item.pr && r.item.state === "OPEN" && !r.item.draft);
    const read: Record<string, PRStatus> = {};
    for (let i = 0; i < prs.length; i += 100) Object.assign(read, (await api.statuses(prs.slice(i, i + 100).map((r) => r.item.id))).statuses);
    setMore((m) => ({ ...m, ...read }));
    const ok = prs.filter((r) => read[r.item.id]?.mergeable === "MERGEABLE" && ["SUCCESS", ""].includes(read[r.item.id]?.checks ?? "x"));
    setChosen((m) => {
      const next = new Map(m);
      // chosen without looking, as their statuses were read
    for (const r of ok) next.set(r.item.id, { ...chosenOf(r), head: read[r.item.id].headOid });
      return next;
    });
  };

  // With a mouse and room for both, the list is narrow and the item in it
  // focused is previewed beside it. With a finger, the list is the list,
  // and one by one shows the items, each with its preview.
  const split = useMedia("(pointer: fine) and (min-width: 1012px)");
  const touch = useMedia("(pointer: coarse)");
  const [onlyChosen, setOnlyChosen] = useState(false);
  const rows = data ? (onlyChosen ? data.rows.filter((r) => chosen.has(r.item.id)) : data.rows) : [];
  const [focusID, setFocusID] = useState<string | null>(null);
  const focus = Math.max(0, rows.findIndex((r) => r.item.id === focusID));
  const focused = rows[focus];
  const previewRef = useRef<HTMLDivElement>(null);
  const navigate = useNavigate();

  // one by one is in the URL, so going back leaves it
  const [params, setParams] = useSearchParams();
  const stepParam = params.get("step");
  const step: Step | null = stepParam === null ? null : stepParam === "done" ? "done" : Math.max(0, Number(stepParam) - 1 || 0);
  const [seen, setSeen] = useState<Set<string>>(new Set());
  const all = data?.rows ?? [];
  const toStep = (s: Step | null) =>
    setParams(
      (p) => {
        if (s === null) p.delete("step");
        else p.set("step", s === "done" ? "done" : String(s + 1));
        return p;
      },
      { replace: stepParam !== null && s !== null },
    );
  useEffect(() => {
    if (typeof step !== "number" || !all[step]) return;
    const id = all[step].item.id;
    setSeen((s) => (s.has(id) ? s : new Set(s).add(id)));
  }, [step, all]);
  // one by one reads the next page before it gets to the end of this one;
  // after a failure, only when asked again
  useEffect(() => {
    if (typeof step === "number" && data?.more && !pageError && step >= all.length - 5) loadPage((all.at(-1)?.page ?? 1) + 1);
  }, [step, data?.more, all, loadPage, pageError]);

  // selectNext chooses the item previewed, or unchooses it, and goes on
  const move = (i: number) => {
    const r = rows[Math.min(rows.length - 1, Math.max(0, i))];
    if (!r) return;
    setFocusID(r.item.id);
    listRef.current?.querySelector(`[data-id="${CSS.escape(r.item.id)}"]`)?.scrollIntoView({ block: "nearest" });
    previewRef.current?.scrollTo({ top: 0 });
  };
  const selectNext = () => {
    if (!focused) return;
    const on = !chosen.has(focused.item.id);
    choose(focused, on);
    if (on) move(focus + 1);
  };
  // the keys of the list beside its preview
  useEffect(() => {
    if (!split || step !== null || dialog || !rows.length) return;
    const onKey = (e: KeyboardEvent) => {
      const t = e.target;
      if (e.metaKey || e.ctrlKey || e.altKey || (t instanceof Element && t.closest("input, textarea, select, [contenteditable], [role=dialog]"))) return;
      const page = (dir: number) => previewRef.current?.scrollBy({ top: dir * previewRef.current.clientHeight * 0.8 });
      if (e.key === "j") move(focus + 1);
      else if (e.key === "k") move(focus - 1);
      else if (e.key === " ") selectNext();
      else if (e.key === "d") page(1);
      else if (e.key === "u") page(-1);
      else if (e.key === "o") navigate(itemPath(focused.item));
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const unseen = all.findIndex((r) => !seen.has(r.item.id));
  const dialogs = dialog && (
    <ChosenDialog
      op={dialog.op}
      job={dialog.job}
      chosen={[...chosen.values()]}
      titles={new Map(data?.rows.map((r) => [`${r.item.repo}#${r.item.number}`, r.item.title]))}
      notice={
        step !== null && !dialog.job && unseen >= 0 ? (
          <NotSeen rows={all} total={data?.total ?? all.length} seen={seen} chosen={chosen} from={unseen} onStep={(s) => (setDialog(null), toStep(s))} />
        ) : undefined
      }
      onJob={(id) => {
        setLastJob(id);
        setChosen(new Map());
        setDialog({ op: dialog.op, job: id });
      }}
      onClose={() => setDialog(null)}
    />
  );

  if (step !== null && data) {
    return (
      <div className="list">
        {dialogs}
        {pageError && (
          <div className="flash flash-error mb-2 d-flex" role="alert">
            <span className="flex-auto">Could not read more: {pageError}</span>
            <button className="btn btn-sm" type="button" onClick={() => (setPageError(null), loadPage((all.at(-1)?.page ?? 1) + 1))}>
              Try again
            </button>
          </div>
        )}
        <OneByOne
          rows={all}
          total={data.total}
          step={step}
          chosen={chosen}
          seen={seen}
          touch={touch}
          action={props.action}
          onStep={toStep}
          onChoose={choose}
          onChooseMany={chooseMany}
          onMergeable={chooseMergeable}
          onOp={(op) => setDialog({ op })}
          onExit={() => toStep(null)}
          onShown={onShown}
        />
      </div>
    );
  }

  const bar = data && (
    <BulkBar
      chosen={[...chosen.values()]}
      total={data.rows.length}
      action={props.action}
      lastJob={lastJob}
      onAll={chooseAll}
      onOp={(op) => setDialog({ op })}
      onLastJob={() => lastJob && setDialog({ op: "", job: lastJob })}
      onlyChosen={onlyChosen}
      onOnlyChosen={() => setOnlyChosen((o) => !o)}
      onOneByOne={() => toStep(0)}
      q={q}
      scope={scope}
      onQuery={props.onQuery}
    />
  );
  const listing = (
    <>
      {list.isPending && q !== "" && <p className="color-fg-muted p-3">Loading…</p>}
      {list.isError && (
        <div className="flash flash-error" role="alert">
          Could not read the list: {list.error.message}
        </div>
      )}
      {data && data.rows.length === 0 && <Blank title="Nothing here">No issue or pull request matches {data.query}.</Blank>}
      {data && rows.length > 0 && (
        <Rows
          data={{ ...data, rows }}
          statuses={statuses}
          listRef={listRef}
          loading={loading}
          onPage={loadPage}
          chosen={chosen}
          onChoose={choose}
          focused={split ? focused?.item.id : undefined}
          onFocus={split ? (r) => setFocusID(r.item.id) : undefined}
          compact={split}
        />
      )}
      {pageError && (
        <div className="flash flash-error mt-2" role="alert">
          Could not read more: {pageError}
        </div>
      )}
    </>
  );
  return (
    <div className={split && data && data.rows.length > 0 ? "list list-split" : "list"}>
      <div className="list-head">
        {heading}
        <QueryForm q={q} onSubmit={onQuery} />
        {data && <ListInfo data={data} scope={scope} login={login} />}
      </div>
      {dialogs}
      {split && data && data.rows.length > 0 ? (
        <div className="split">
          <div className="split-list">
            {bar}
            {listing}
          </div>
          {focused && (
            <ItemPreview
              key={focused.item.id}
              item={focused.item}
              ref={previewRef}
              className="split-preview"
              onShown={onShown}
              selected={chosen.has(focused.item.id)}
              onSelectNext={selectNext}
            />
          )}
        </div>
      ) : (
        <>
          {bar}
          {listing}
        </>
      )}
    </div>
  );
}

// useMedia is whether the media query matches, as it changes.
function useMedia(query: string): boolean {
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
  onlyChosen: boolean;
  onOnlyChosen: () => void;
  onOneByOne: () => void;
  q: string;
  scope: string;
  onQuery: (q: string) => void;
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
        {chosen.length > 0 ? "" : <span className="bulk-all-text">Select</span>}
      </label>
      {chosen.length > 0 && (
        <button className="btn-link bulk-only" type="button" aria-pressed={props.onlyChosen} onClick={props.onOnlyChosen}>
          {chosen.length} selected{props.onlyChosen ? " · show all" : ""}
        </button>
      )}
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
      {chosen.length === 0 && <OpenClosed q={props.q} scope={props.scope} onQuery={props.onQuery} />}
      {chosen.length === 0 && total > 0 && (
        <button className="btn btn-sm" type="button" aria-label="One by one" onClick={props.onOneByOne}>
          <EyeIcon size={14} /> <span className="obo-text">One by one</span>
        </button>
      )}
      {lastJob && (
        <span className="bulk-last">
          <LastJob id={lastJob} onOpen={props.onLastJob} />
        </span>
      )}
    </div>
  );
}

// withState is q for the open or the closed ones.
export function withState(q: string, state: "open" | "closed"): string {
  return `${q.replace(/(^|\s)is:(open|closed)(?=\s|$)/g, " ").replace(/\s+/g, " ").trim()} is:${state}`.trim();
}

// OpenClosed switches the list between the open and the closed ones, with
// how many each has in the scope.
function OpenClosed({ q, scope, onQuery }: { q: string; scope: string; onQuery: (q: string) => void }) {
  const open = withState(q, "open"),
    closed = withState(q, "closed");
  const counts = useQuery({
    queryKey: ["qcounts", scope, open, closed],
    queryFn: () => api.countQueries(scope, [open, closed]),
    staleTime: 60_000,
  }).data?.queries;
  const on = /(^|\s)is:closed(\s|$)/.test(q) ? "closed" : /(^|\s)is:open(\s|$)/.test(q) ? "open" : "";
  const n = (k: string) => (counts?.[k] !== undefined ? `${counts[k].toLocaleString("en-US")} ` : "");
  return (
    <span className="open-closed">
      <button type="button" className={on === "open" ? "on" : undefined} aria-pressed={on === "open"} onClick={() => on !== "open" && onQuery(open)}>
        <IssueOpenedIcon size={14} /> {n(open)}Open
      </button>
      <button type="button" className={on === "closed" ? "on" : undefined} aria-pressed={on === "closed"} onClick={() => on !== "closed" && onQuery(closed)}>
        <CheckIcon size={14} /> {n(closed)}Closed
      </button>
    </span>
  );
}

// ChosenDialog turns what is chosen into a job's items: a pull request
// whose head was not read is left out, as it cannot be pinned.
function ChosenDialog(props: {
  op: string;
  job?: string;
  chosen: Chosen[];
  titles: Map<string, string>;
  notice?: React.ReactNode;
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
    <BulkDialog
      op={op}
      items={items}
      skipped={skipped}
      titles={props.titles}
      job={props.job}
      notice={props.notice}
      onJob={props.onJob}
      onClose={props.onClose}
    />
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
      <button className="btn qform-go" type="submit">
        Search
      </button>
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
  onChoose: (row: Row, on: boolean) => void;
  focused?: string;
  onFocus?: (row: Row) => void;
  compact?: boolean;
}) {
  const { data, statuses, listRef, loading, onPage, chosen, onChoose, focused, onFocus, compact } = props;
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
        focused={focused === r.item.id}
        onFocus={onFocus && (() => onFocus(r))}
        compact={compact}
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
