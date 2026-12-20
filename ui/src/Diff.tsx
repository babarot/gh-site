import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CommentIcon,
  CopyIcon,
  FileDirectoryIcon,
  FileIcon,
  SyncIcon,
  XIcon,
} from "@primer/octicons-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, Fragment, useContext, useEffect, useMemo, useRef, useState } from "react";
import { api } from "./api";
import { dropDraft, useDraft } from "./drafts";
import { Editor } from "./Editor";
import type { DiffFile, DiffLine, Hunk, PendingReview, Pull, Thread } from "./gen/server";
import { type Highlighter, useHighlighter } from "./highlight";
import { useWrites } from "./item/writes";
import { useSending } from "./useSending";
import { githubURL } from "./ItemRow";
import { Markdown } from "./Markdown";
import { ago } from "./time";
import * as Skel from "./Skeleton";
import { commitURL, Sha } from "./GitHub";

// largeFile is how many lines a file's diff has before it is folded until
// asked for.
export const largeFile = 400;

const viewKey = "gh-site:diff-view";

type View = "unified" | "split";

// Review is what the diff knows of the viewer's review: the pending one,
// if any, and where on the lines a comment is being written.
type Review = {
  pending?: PendingReview;
  // canComment is whether lines of this diff may be commented on
  canComment: boolean;
  head: string;
  repo: string;
  number: number;
  sel: Selection | null;
  pick: (path: string, side: Side, line: number) => void;
  close: () => void;
};

type Side = "LEFT" | "RIGHT";

// Selection is the lines a comment is being written on: one, or a range,
// of the diff at head.
type Selection = { head: string; path: string; side: Side; start: number; end: number };

const ReviewContext = createContext<Review | null>(null);

// PendingContext is the viewer's pending review, for the threads shown
// anywhere on the page.
export const PendingContext = createContext<PendingReview | undefined>(undefined);

function readView(): View {
  try {
    return localStorage.getItem(viewKey) === "split" ? "split" : "unified";
  } catch {
    return "unified";
  }
}

// diffKey is where a pull request's diff at a commit is kept.
export function diffKey(repo: string, number: number, head: string) {
  return ["diff", `${repo}#${number}`, head];
}

// DiffView is the diff at head, the commit the page keeps showing when the
// pull request is pushed to, until onHead is given the new one.
// readOnly shows the diff only, as a list's preview does: no line is
// commented on there, and the pending review is the pull request page's.
export function DiffView(props: {
  p: Pull;
  threads?: Thread[];
  pending?: PendingReview;
  head: string;
  onHead: (head: string) => void;
  readOnly?: boolean;
  // review is the button to review the changes, at the end of the toolbar
  review?: React.ReactNode;
}) {
  const { p, threads, head, onHead: setHead, readOnly } = props;
  const pending = readOnly ? undefined : props.pending;
  const it = p.item;
  const { run, busy } = useWrites();
  const [sel, setSel] = useState<Selection | null>(null);
  const [discarding, setDiscarding] = useState(false);
  // a range is made by a second line on the same side of the same file
  const pick = (path: string, side: Side, line: number) =>
    setSel((s) =>
      s && s.head === head && s.path === path && s.side === side && s.start === s.end && line !== s.start
        ? { head, path, side, start: Math.min(s.start, line), end: Math.max(s.start, line) }
        : { head, path, side, start: line, end: line },
    );
  // GitHub puts a comment on the lines of the head, whatever commit its
  // review is of: the lines of an older diff are not commented on
  const canComment = !readOnly && head === p.headOid;
  // lines chosen on another commit's diff are not those of this one
  const review: Review = { pending, canComment, head, repo: it.repo, number: it.number, sel: sel?.head === head ? sel : null, pick, close: () => setSel(null) };
  const [view, setView] = useState<View>(readView);
  const diff = useQuery({
    queryKey: diffKey(it.repo, it.number, head),
    queryFn: () => api.diff(it.repo, it.number, head),
    // a commit's diff does not change
    staleTime: Infinity,
  });
  const choose = (v: View) => {
    setView(v);
    try {
      localStorage.setItem(viewKey, v);
    } catch {
      // kept for this page only
    }
  };
  // threads are on the lines of the pull request's head as read: shown on
  // this diff only when it is that head's
  const onLines = head === p.headOid ? (threads ?? []) : [];
  // GitHub keeps what is viewed for the head: on an older diff it says
  // nothing of the lines shown, and a mark there would be of lines not seen
  const viewed = useViewed(p, !readOnly && head === p.headOid);
  const files = diff.data && !diff.data.tooLarge ? diff.data.files : null;
  const seen = files && viewed.paths ? files.filter((f) => viewed.paths!.has(f.path)).length : 0;
  return (
    <ReviewContext.Provider value={review}>
      <div className="diff">
        {pending && (
          <div className="flash mb-3 d-flex flex-items-center flex-wrap" role="status">
            <span className="flex-auto">
              You have a pending review: {pending.comments} {pending.comments === 1 ? "comment" : "comments"}. Send it with Review changes.
            </span>
            {discarding ? (
              <>
                <button type="button" className="btn btn-sm btn-danger mr-2" disabled={busy}
                  onClick={() => void run({ op: "discard", target: pending.id }).then(() => setDiscarding(false))}>
                  Discard it
                </button>
                <button type="button" className="btn btn-sm" onClick={() => setDiscarding(false)}>
                  Keep
                </button>
              </>
            ) : (
              <button type="button" className="btn btn-sm" onClick={() => setDiscarding(true)}>
                Discard…
              </button>
            )}
          </div>
        )}
        {head !== p.headOid && (
          <div className="flash flash-warn mb-3 d-flex flex-items-center" role="status">
            <span className="flex-auto">
              New commits were pushed since this diff was read. It shows <code>{head.slice(0, 7)}</code>; the head is now{" "}
              <code>{p.headOid.slice(0, 7)}</code>. Lines are commented on in the new diff.
            </span>
            <button type="button" className="btn btn-sm" onClick={() => setHead(p.headOid)}>
              <SyncIcon size={14} /> Show the new diff
            </button>
          </div>
        )}
        {viewed.error && (
          <div className="flash flash-error mb-3" role="alert">
            {viewed.error}
          </div>
        )}
        <div className="diff-bar">
          {files && (
            <select
              className="form-select diff-jump"
              aria-label="Jump to a file"
              value=""
              onChange={(e) => document.getElementById(`diff-${e.target.value}`)?.scrollIntoView()}
            >
              <option value="" disabled>
                {files.length} {files.length === 1 ? "file" : "files"}
              </option>
              {files.map((f, i) => (
                <option key={i} value={i}>
                  {viewed.paths?.has(f.path) ? "✓ " : ""}
                  {f.path}
                </option>
              ))}
            </select>
          )}
          <span className="f6 flex-auto diff-at">
            {files && (
              <>
                {files.length} {files.length === 1 ? "file" : "files"} at <Sha href={commitURL(it.repo, head)} oid={head} />
              </>
            )}
          </span>
          <div className="BtnGroup diff-views" role="group" aria-label="Diff view">
            <button type="button" className="btn btn-sm BtnGroup-item" aria-pressed={view === "unified"} onClick={() => choose("unified")}>
              Unified
            </button>
            <button type="button" className="btn btn-sm BtnGroup-item" aria-pressed={view === "split"} onClick={() => choose("split")}>
              Split
            </button>
          </div>
          {files && viewed.paths && (
            <span className="diff-progress f6 color-fg-muted">
              {seen} / {files.length} viewed
              <span className="diff-progress-bar" aria-hidden="true">
                <i style={{ width: `${files.length ? Math.round((100 * seen) / files.length) : 0}%` }} />
              </span>
            </span>
          )}
          {props.review}
        </div>
        {diff.isPending && (
          <Skel.Pending label="Reading the diff">
            <Skel.Diff lines={12} />
            <Skel.Diff lines={6} />
          </Skel.Pending>
        )}
        {diff.isError && (
          <div className="flash flash-error" role="alert">
            Could not read the diff: {diff.error.message}
          </div>
        )}
        {diff.data?.tooLarge && (
          <div className="flash flash-warn" role="alert">
            GitHub does not give a diff this large. <a href={`${githubURL(it)}/files`}>See the files on GitHub</a>
          </div>
        )}
        {files && diff.data && (
          <div className="diff-grid">
            <FileTree files={files} viewed={viewed.paths} />
            <div className="diff-files">
              {files.map((f, i) => (
                <FileDiff
                  key={`${head}-${i}`}
                  repo={it.repo}
                  number={it.number}
                  base={diff.data.base}
                  head={head}
                  index={i}
                  file={f}
                  view={view}
                  threads={onLines.filter((t) => t.path === f.path && !t.outdated && (t.line ?? 0) > 0)}
                  viewed={viewed.paths ? viewed.paths.has(f.path) : undefined}
                  onViewed={(v) => viewed.set(f.path, v)}
                />
              ))}
            </div>
          </div>
        )}
      </div>
    </ReviewContext.Provider>
  );
}

const statusMark: Record<string, [string, string]> = {
  added: ["A", "color-fg-success"],
  removed: ["D", "color-fg-danger"],
  modified: ["M", "color-fg-attention"],
  renamed: ["R", "color-fg-accent"],
  copied: ["C", "color-fg-accent"],
};

// useViewed is the paths of the pull request's files the viewer marked as
// viewed on GitHub, and how to mark one; paths is undefined until read, or
// when not asked for.
function useViewed(p: Pull, enabled: boolean) {
  const it = p.item;
  const qc = useQueryClient();
  // read again when the head moves: GitHub drops the mark of a file changed
  const key = ["viewed", `${it.repo}#${it.number}`, p.headOid];
  const q = useQuery({ queryKey: key, queryFn: () => api.viewed(it.repo, it.number), enabled, staleTime: 60_000 });
  const [error, setError] = useState<string | null>(null);
  const paths = useMemo(() => (q.data ? new Set(q.data.paths) : undefined), [q.data]);
  const set = (path: string, viewed: boolean) => {
    const before = qc.getQueryData<{ paths: string[] }>(key);
    const now = (before?.paths ?? []).filter((x) => x !== path);
    qc.setQueryData(key, { paths: viewed ? [...now, path] : now });
    setError(null);
    api.setViewed({ repo: it.repo, number: it.number, id: it.id, path, viewed }).catch((e: Error) => {
      qc.setQueryData(key, before);
      setError(`Could not mark ${path} as ${viewed ? "viewed" : "not viewed"}: ${e.message}`);
    });
  };
  return { paths: enabled ? paths : undefined, set, error };
}

// FileTree is the changed files by directory, beside the diff on a wide
// screen.
function FileTree({ files, viewed }: { files: DiffFile[]; viewed?: Set<string> }) {
  const dirs = new Map<string, [number, string, DiffFile][]>();
  files.forEach((f, i) => {
    const at = f.path.lastIndexOf("/");
    const dir = at < 0 ? "/" : f.path.slice(0, at);
    dirs.set(dir, [...(dirs.get(dir) ?? []), [i, f.path.slice(at + 1), f]]);
  });
  return (
    <nav className="diff-tree" aria-label="Files">
      {[...dirs].map(([dir, fs]) => (
        <Fragment key={dir}>
          <div className="diff-tree-dir">
            <FileDirectoryIcon size={14} /> <span className="diff-tree-name">{dir}</span>
          </div>
          {fs.map(([i, name, f]) => {
            const done = viewed?.has(f.path);
            const [mark, cls] = statusMark[f.status] ?? ["M", ""];
            return (
              <a key={i} href={`#diff-${i}`} className={`diff-tree-file${done ? " is-viewed" : ""}`} title={f.path}>
                {done ? <CheckIcon size={14} className="color-fg-success" /> : <FileIcon size={14} />}
                <span className="diff-tree-name">{name}</span>
                <span className={`text-mono f6 ${cls}`}>{mark}</span>
              </a>
            );
          })}
        </Fragment>
      ))}
    </nav>
  );
}

// useNear says whether an element is near the screen, so a file's diff is
// read only as it is scrolled to. Where it cannot be told, it is.
function useNear<T extends Element>(): [React.RefObject<T | null>, boolean] {
  const ref = useRef<T>(null);
  const [near, setNear] = useState(() => typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const el = ref.current;
    if (near || !el || typeof IntersectionObserver === "undefined") return;
    const o = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && setNear(true), { rootMargin: "800px 0px" });
    o.observe(el);
    return () => o.disconnect();
  }, [near]);
  return [ref, near];
}

function FileDiff(props: {
  repo: string;
  number: number;
  base: string;
  head: string;
  index: number;
  file: DiffFile;
  view: View;
  threads: Thread[];
  // viewed is whether the viewer marked the file as viewed; undefined when
  // not known
  viewed?: boolean;
  onViewed: (viewed: boolean) => void;
}) {
  const { repo, number, base, head, index, file, view, threads, viewed, onViewed } = props;
  const large = file.lines > largeFile;
  const [open, setOpen] = useState(!viewed);
  const [copied, setCopied] = useState(false);
  // a file marked viewed on GitHub folds once that is known
  const [known, setKnown] = useState(viewed !== undefined);
  if (!known && viewed !== undefined) {
    setKnown(true);
    if (viewed) setOpen(false);
  }
  const copy = () =>
    void navigator.clipboard?.writeText(file.path).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  const [asked, setAsked] = useState(!large);
  const [ref, near] = useNear<HTMLDivElement>();
  const readable = !file.binary && file.lines > 0;
  const hunks = useQuery({
    queryKey: ["diffFile", `${repo}#${number}`, head, index],
    // asked by the commits the list was read with, so it is that list's
    queryFn: () => api.diffFile(repo, number, base, head, index),
    enabled: readable && open && asked && near,
    staleTime: Infinity,
  });
  const Chevron = open ? ChevronDownIcon : ChevronRightIcon;
  return (
    <div className="diff-file" id={`diff-${index}`} ref={ref}>
      <div className="diff-file-head">
        <button type="button" className="diff-file-toggle" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          <Chevron size={16} />
          <span className="diff-path text-mono">
            {file.oldPath && (
              <>
                <span className="color-fg-muted">{file.oldPath}</span> →{" "}
              </>
            )}
            {file.path}
          </span>
        </button>
        <button type="button" className="btn-octicon" aria-label={`Copy ${file.path}`} onClick={copy}>
          {copied ? <CheckIcon size={14} className="color-fg-success" /> : <CopyIcon size={14} />}
        </button>
        {threads.length > 0 && (
          <span className="f6 color-fg-muted diff-count" aria-label={`${threads.length} ${threads.length === 1 ? "thread" : "threads"}`}>
            <CommentIcon size={14} /> {threads.length}
          </span>
        )}
        <span className="f6 diff-count">
          <span className="color-fg-success">+{file.additions}</span> <span className="color-fg-danger">−{file.deletions}</span>
        </span>
        {viewed !== undefined && (
          <label className={`diff-viewed f6${viewed ? " is-viewed" : ""}`}>
            <input
              type="checkbox"
              checked={viewed}
              onChange={(e) => {
                onViewed(e.target.checked);
                setOpen(!e.target.checked);
              }}
            />{" "}
            Viewed
          </label>
        )}
      </div>
      {open && (
        <div className="diff-file-body">
          {file.binary && <p className="diff-note">Binary file not shown.</p>}
          {!file.binary && file.lines === 0 && (
            <p className="diff-note">{file.status === "renamed" ? "File renamed without changes." : "No changes to the content."}</p>
          )}
          {readable && !asked && (
            <div className="diff-note">
              Large diff: {file.lines.toLocaleString("en-US")} lines.{" "}
              <button type="button" className="btn btn-sm" onClick={() => setAsked(true)}>
                Load diff
              </button>
            </div>
          )}
          {readable && asked && hunks.isPending && <p className="diff-note">Loading…</p>}
          {readable && asked && hunks.isError && (
            <p className="diff-note color-fg-danger">
              Could not read it: {hunks.error.message}{" "}
              <button type="button" className="btn btn-sm" onClick={() => void hunks.refetch()}>
                Try again
              </button>
            </p>
          )}
          {hunks.data && <Hunks path={file.path} hunks={hunks.data.hunks ?? []} view={view} threads={threads} />}
        </div>
      )}
    </div>
  );
}

// threadsAt are the threads of a file by side and line.
function threadsAt(threads: Thread[]): Map<string, Thread[]> {
  const m = new Map<string, Thread[]>();
  for (const t of threads) {
    const k = `${t.side}:${t.line}`;
    m.set(k, [...(m.get(k) ?? []), t]);
  }
  return m;
}

function Code({ line, hl }: { line: DiffLine; hl: Highlighter | null }) {
  const html = line.k === "\\" ? null : hl?.(line.t);
  return html != null ? <span className="diff-text" dangerouslySetInnerHTML={{ __html: html }} /> : <span className="diff-text">{line.t}</span>;
}

const rowClass: Record<string, string> = { "+": "diff-add", "-": "diff-del", " ": "", "\\": "diff-noeol" };

function Hunks({ path, hunks, view, threads }: { path: string; hunks: Hunk[]; view: View; threads: Thread[] }) {
  const hl = useHighlighter(path);
  const at = useMemo(() => threadsAt(threads), [threads]);
  const review = useContext(ReviewContext);
  const sel = review?.sel?.path === path ? review.sel : null;
  const cols = view === "split" ? 4 : 3;
  const chosen = (side: Side, n: number | undefined) => !!sel && !!n && sel.side === side && n >= sel.start && n <= sel.end;
  // num is a line's number: a button to comment on it, where lines may be
  const num = (side: Side, n: number | undefined, cls: string) => (
    <td className={`diff-num ${cls}${chosen(side, n) ? " diff-chosen" : ""}`}>
      {n && review?.canComment ? (
        <button type="button" className="diff-num-btn" aria-label={`Comment on ${side === "LEFT" ? "old" : "new"} line ${n}`} onClick={() => review.pick(path, side, n)}>
          {n}
        </button>
      ) : (
        n || ""
      )}
    </td>
  );
  // the lines chosen, as the head has them, to suggest a change to
  const chosenText = () =>
    hunks.flatMap((h) => h.lines).filter((l) => sel && l.k !== "-" && l.k !== "\\" && l.n && l.n >= sel.start && l.n <= sel.end).map((l) => l.t);
  const threadRow = (side: Side, n: number | undefined, key: string) => {
    const ts = n ? at.get(`${side}:${n}`) : undefined;
    const form = review?.canComment && sel && n && sel.side === side && sel.end === n;
    return (
      (ts || form) && (
        <tr key={key} className="diff-thread-row">
          <td colSpan={cols}>
            {ts?.map((t) => (
              <ThreadBox key={t.id} t={t} />
            ))}
            {form && <LineForm path={path} sel={sel} lines={sel.side === "RIGHT" ? chosenText() : null} />}
          </td>
        </tr>
      )
    );
  };
  return (
    <table className={`diff-table diff-${view}`}>
      {view === "split" && (
        // a fixed table takes its widths from here: the numbers narrow
        <colgroup>
          <col className="diff-col-num" />
          <col />
          <col className="diff-col-num" />
          <col />
        </colgroup>
      )}
      <tbody>
        {hunks.map((h, hi) => (
          <Fragment key={hi}>
            <tr className="diff-hunk">
              <td colSpan={cols}>
                @@ -{h.oldStart},{h.oldLines} +{h.newStart},{h.newLines} @@ {h.section}
              </td>
            </tr>
            {view === "unified"
              ? h.lines.map((l, li) => (
                  <Fragment key={li}>
                    <tr className={rowClass[l.k]}>
                      {num("LEFT", l.k === "+" ? undefined : l.o, "")}
                      {num("RIGHT", l.k === "-" ? undefined : l.n, "")}
                      <td className="diff-code">
                        <span className="diff-sign">{l.k === "\\" ? "" : l.k}</span>
                        <Code line={l} hl={hl} />
                      </td>
                    </tr>
                    {l.k !== "+" && l.o ? threadRow("LEFT", l.o, `tl-${li}`) : null}
                    {l.k !== "-" && l.n ? threadRow("RIGHT", l.n, `tr-${li}`) : null}
                  </Fragment>
                ))
              : pairs(h.lines).map(([a, b], ri) => (
                  <Fragment key={ri}>
                    <tr>
                      {num("LEFT", a?.o, a ? rowClass[a.k] : "diff-empty")}
                      <td className={`diff-code ${a ? rowClass[a.k] : "diff-empty"}`}>{a && <Code line={a} hl={hl} />}</td>
                      {num("RIGHT", b?.n, b ? rowClass[b.k] : "diff-empty")}
                      <td className={`diff-code ${b ? rowClass[b.k] : "diff-empty"}`}>{b && <Code line={b} hl={hl} />}</td>
                    </tr>
                    {a?.o ? threadRow("LEFT", a.o, `tl-${ri}`) : null}
                    {b?.n ? threadRow("RIGHT", b.n, `tr-${ri}`) : null}
                  </Fragment>
                ))}
          </Fragment>
        ))}
      </tbody>
    </table>
  );
}

// pairs sets a hunk's lines side by side: the base's on the left, the
// head's on the right, a run of deleted lines beside the added ones that
// follow it.
export function pairs(lines: DiffLine[]): [DiffLine | null, DiffLine | null][] {
  const out: [DiffLine | null, DiffLine | null][] = [];
  let i = 0;
  while (i < lines.length) {
    const l = lines[i];
    if (l.k === " ") {
      out.push([l, l]);
      i++;
      continue;
    }
    if (l.k === "\\") {
      // a note is on the side of the line before it
      const prev = lines[i - 1];
      out.push(prev?.k === "+" ? [null, l] : [l, null]);
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    const adds: DiffLine[] = [];
    while (i < lines.length && lines[i].k === "-") dels.push(lines[i++]);
    while (i < lines.length && lines[i].k === "+") adds.push(lines[i++]);
    for (let j = 0; j < Math.max(dels.length, adds.length); j++) out.push([dels[j] ?? null, adds[j] ?? null]);
  }
  return out;
}

// hunkTail is the last lines of a thread's diff hunk: those up to its line.
function hunkTail(h: string, n = 4): string[] {
  const lines = h.split("\n").filter((l) => !l.startsWith("@@"));
  return lines.slice(-n);
}

// ThreadBox is a conversation on lines: with hunk, the lines it is on.
export function ThreadBox({ t, hunk }: { t: Thread; hunk?: boolean }) {
  const [open, setOpen] = useState(!t.resolved);
  const pending = useContext(PendingContext);
  const draft = !!pending && t.review === pending.id;
  return (
    <div className={`thread${t.resolved ? " thread-resolved" : ""}`}>
      <button type="button" className="thread-head" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <span className="flex-auto text-left">
          {hunk && <span className="text-mono f6">{t.path}</span>}
          {!hunk && (
            <span className="f6">
              {t.comments.length > 0 ? `${t.comments[0].actor || "ghost"}: ${t.total} ${t.total === 1 ? "comment" : "comments"}` : ""}
              {t.startLine ? <span className="color-fg-muted"> on lines {t.startLine}–{t.line}</span> : null}
            </span>
          )}
        </span>
        {draft && <span className="lbl lbl-attention">Pending</span>}
        {t.outdated && <span className="lbl">outdated</span>}
        {t.resolved && <span className="lbl">resolved{t.resolvedBy ? ` by ${t.resolvedBy}` : ""}</span>}
      </button>
      {open && (
        <>
          {hunk && t.diffHunk && (
            <pre className="thread-hunk">
              {hunkTail(t.diffHunk).map((l, i) => (
                <div key={i} className={l.startsWith("+") ? "hunk-add" : l.startsWith("-") ? "hunk-del" : ""}>
                  {l || " "}
                </div>
              ))}
            </pre>
          )}
          {t.comments.map((c) => (
            <div key={c.id} className="thread-comment">
              <div className="f6">
                <b>{c.actor || "ghost"}</b> <span className="color-fg-muted">{ago(c.at)}</span>
                {c.edited && <span className="color-fg-muted"> · edited</span>}
              </div>
              <Markdown html={c.bodyHTML ?? ""} />
            </div>
          ))}
          {t.total > t.comments.length && <p className="f6 color-fg-muted m-0 p-2">{t.total - t.comments.length} more on GitHub</p>}
          <ThreadTools t={t} draft={draft} />
        </>
      )}
    </div>
  );
}

// ThreadTools reply to a thread, and resolve it or not.
function ThreadTools({ t, draft }: { t: Thread; draft: boolean }) {
  const { run, busy } = useWrites();
  const pending = useContext(PendingContext);
  const [writing, setWriting] = useState(false);
  const key = `reply:${t.id}`;
  const [text, setText, drop] = useDraft(key);
  const sending = useSending();
  const repo = useContext(ReviewContext)?.repo ?? "";
  if (!t.canReply && !t.canResolve && !t.canUnresolve) return null;
  const send = () =>
    void sending.run(async () => {
      if ((await run({ op: "reply", target: t.id, body: text })) !== null) {
        drop();
        setWriting(false);
      }
    });
  return (
    <div className="thread-tools">
      {writing ? (
        <div className="thread-reply">
          <Editor repo={repo} value={text} onChange={setText} onSubmit={() => text.trim() && send()} label="Reply" rows={3} autoFocus readOnly={sending.on} />
          <div className="editor-foot">
            <button type="button" className="btn btn-sm" disabled={sending.on} onClick={() => setWriting(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on || !text.trim()} onClick={send}>
              {pending ? "Add to the review" : "Reply"}
            </button>
          </div>
        </div>
      ) : (
        <div className="d-flex flex-items-center">
          {t.canReply && (
            <button type="button" className="btn btn-sm flex-auto text-left" onClick={() => setWriting(true)}>
              Reply…
            </button>
          )}
          {!draft && t.canResolve && !t.resolved && (
            <button type="button" className="btn btn-sm ml-2" disabled={busy} onClick={() => void run({ op: "resolve", target: t.id })}>
              Resolve conversation
            </button>
          )}
          {!draft && t.canUnresolve && t.resolved && (
            <button type="button" className="btn btn-sm ml-2" disabled={busy} onClick={() => void run({ op: "unresolve", target: t.id })}>
              Unresolve conversation
            </button>
          )}
        </div>
      )}
    </div>
  );
}

// LineForm writes a comment on the lines chosen, to the pending review,
// begun with it when there is none. lines are the head's lines chosen, to
// suggest a change to; null on the old side.
function LineForm({ path, sel, lines }: { path: string; sel: Selection; lines: string[] | null }) {
  const review = useContext(ReviewContext)!;
  const { run, busy } = useWrites();
  // a draft is of the lines of one commit
  const key = `line:${review.repo}#${review.number}:${sel.head}:${path}:${sel.side}:${sel.start}-${sel.end}`;
  const [text, setText] = useDraft(key);
  const sending = useSending();
  const range = sel.start < sel.end;
  const where = `${sel.side === "LEFT" ? "old" : "new"} ${range ? `lines ${sel.start}–${sel.end}` : `line ${sel.end}`}`;
  const suggest = () => lines && setText(`${text}${text && !text.endsWith("\n") ? "\n" : ""}\`\`\`suggestion\n${lines.join("\n")}\n\`\`\`\n`);
  const send = () =>
    void sending.run(async () => {
      const next = await run({
        op: "thread",
        review: review.pending?.id,
        // sent only while the head is still the commit of the lines chosen
        head: sel.head,
        path,
        line: sel.end,
        side: sel.side,
        startLine: range ? sel.start : undefined,
        startSide: range ? sel.side : undefined,
        body: text,
      });
      if (next !== null) {
        dropDraft(key);
        review.close();
      }
    });
  return (
    <div className="line-form">
      <div className="line-form-head f6">
        <span className="flex-auto">
          Comment on {where}
          {!range && <span className="color-fg-muted"> · tap another line number on this side for a range</span>}
        </span>
        <button type="button" className="btn-octicon" aria-label="Close" onClick={review.close}>
          <XIcon size={14} />
        </button>
      </div>
      <Editor repo={review.repo} value={text} onChange={setText} onSubmit={() => text.trim() && send()} label="Comment on lines" rows={4} autoFocus readOnly={sending.on} />
      <div className="editor-foot">
        {lines && (
          <button type="button" className="btn btn-sm mr-auto" disabled={sending.on} onClick={suggest}>
            Suggest a change
          </button>
        )}
        <button type="button" className="btn btn-sm" disabled={sending.on} onClick={review.close}>
          Cancel
        </button>
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on || !text.trim()} onClick={send}>
          {review.pending ? "Add review comment" : "Start a review"}
        </button>
      </div>
    </div>
  );
}

