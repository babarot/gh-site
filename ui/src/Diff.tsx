import { ChevronDownIcon, ChevronRightIcon, FileDiffIcon, SyncIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { api } from "./api";
import type { DiffFile, DiffLine, Hunk, Pull, Thread } from "./gen/server";
import { type Highlighter, useHighlighter } from "./highlight";
import { githubURL } from "./ItemRow";
import { Markdown } from "./Markdown";
import { ago } from "./time";

// largeFile is how many lines a file's diff has before it is folded until
// asked for.
export const largeFile = 400;

const viewKey = "gh-site:diff-view";

type View = "unified" | "split";

function readView(): View {
  try {
    return localStorage.getItem(viewKey) === "split" ? "split" : "unified";
  } catch {
    return "unified";
  }
}

// DiffView is the diff of a pull request at the head commit it was first
// shown at. A push after does not change it: the page says there are new
// commits, and shows them when asked.
// DiffView is the diff at head, the commit the page keeps showing when the
// pull request is pushed to, until onHead is given the new one.
export function DiffView({ p, threads, head, onHead: setHead }: { p: Pull; threads?: Thread[]; head: string; onHead: (head: string) => void }) {
  const it = p.item;
  const [view, setView] = useState<View>(readView);
  const diff = useQuery({
    queryKey: ["diff", `${it.repo}#${it.number}`, head],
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
  return (
    <div className="diff">
      {head !== p.headOid && (
        <div className="flash flash-warn mb-3 d-flex flex-items-center" role="status">
          <span className="flex-auto">
            New commits were pushed since this diff was read. It shows <code>{head.slice(0, 7)}</code>; the head is now{" "}
            <code>{p.headOid.slice(0, 7)}</code>.
          </span>
          <button type="button" className="btn btn-sm" onClick={() => setHead(p.headOid)}>
            <SyncIcon size={14} /> Show the new diff
          </button>
        </div>
      )}
      <div className="diff-bar">
        <span className="f6 flex-auto">
          {diff.data && !diff.data.tooLarge && (
            <>
              {diff.data.files.length} {diff.data.files.length === 1 ? "file" : "files"} at <code>{head.slice(0, 7)}</code>
            </>
          )}
        </span>
        <div className="BtnGroup" role="group" aria-label="Diff view">
          <button type="button" className="btn btn-sm BtnGroup-item" aria-pressed={view === "unified"} onClick={() => choose("unified")}>
            Unified
          </button>
          <button type="button" className="btn btn-sm BtnGroup-item" aria-pressed={view === "split"} onClick={() => choose("split")}>
            Split
          </button>
        </div>
      </div>
      {diff.isPending && <p className="color-fg-muted">Loading the diff…</p>}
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
      {diff.data && !diff.data.tooLarge && (
        <>
          <FileList files={diff.data.files} />
          {diff.data.files.map((f, i) => (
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
            />
          ))}
        </>
      )}
    </div>
  );
}

const statusMark: Record<string, [string, string]> = {
  added: ["A", "color-fg-success"],
  removed: ["D", "color-fg-danger"],
  modified: ["M", "color-fg-attention"],
  renamed: ["R", "color-fg-accent"],
  copied: ["C", "color-fg-accent"],
};

function FileList({ files }: { files: DiffFile[] }) {
  return (
    <details className="diff-files">
      <summary className="f6">
        <FileDiffIcon size={14} /> Files
      </summary>
      <ul>
        {files.map((f, i) => {
          const [mark, cls] = statusMark[f.status] ?? ["M", ""];
          return (
            <li key={i}>
              <span className={`text-mono ${cls}`}>{mark}</span>{" "}
              <a href={`#diff-${i}`} className="Link--primary">
                {f.path}
              </a>{" "}
              <span className="color-fg-success">+{f.additions}</span> <span className="color-fg-danger">−{f.deletions}</span>
            </li>
          );
        })}
      </ul>
    </details>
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

function FileDiff(props: { repo: string; number: number; base: string; head: string; index: number; file: DiffFile; view: View; threads: Thread[] }) {
  const { repo, number, base, head, index, file, view, threads } = props;
  const large = file.lines > largeFile;
  const [open, setOpen] = useState(true);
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
      <button type="button" className="diff-file-head" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Chevron size={16} />
        <span className="diff-path text-mono">
          {file.oldPath && (
            <>
              <span className="color-fg-muted">{file.oldPath}</span> →{" "}
            </>
          )}
          {file.path}
        </span>
        <span className="f6 diff-count">
          <span className="color-fg-success">+{file.additions}</span> <span className="color-fg-danger">−{file.deletions}</span>
        </span>
      </button>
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
  const cols = view === "split" ? 4 : 3;
  const threadRow = (ts: Thread[] | undefined, key: string) =>
    ts && (
      <tr key={key} className="diff-thread-row">
        <td colSpan={cols}>
          {ts.map((t) => (
            <ThreadBox key={t.id} t={t} />
          ))}
        </td>
      </tr>
    );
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
                      <td className="diff-num">{l.o || ""}</td>
                      <td className="diff-num">{l.n || ""}</td>
                      <td className="diff-code">
                        <span className="diff-sign">{l.k === "\\" ? "" : l.k}</span>
                        <Code line={l} hl={hl} />
                      </td>
                    </tr>
                    {l.k !== "+" && l.o ? threadRow(at.get(`LEFT:${l.o}`), `tl-${li}`) : null}
                    {l.k !== "-" && l.n ? threadRow(at.get(`RIGHT:${l.n}`), `tr-${li}`) : null}
                  </Fragment>
                ))
              : pairs(h.lines).map(([a, b], ri) => (
                  <Fragment key={ri}>
                    <tr>
                      <td className={`diff-num ${a ? rowClass[a.k] : "diff-empty"}`}>{a?.o || ""}</td>
                      <td className={`diff-code ${a ? rowClass[a.k] : "diff-empty"}`}>{a && <Code line={a} hl={hl} />}</td>
                      <td className={`diff-num ${b ? rowClass[b.k] : "diff-empty"}`}>{b?.n || ""}</td>
                      <td className={`diff-code ${b ? rowClass[b.k] : "diff-empty"}`}>{b && <Code line={b} hl={hl} />}</td>
                    </tr>
                    {a?.o ? threadRow(at.get(`LEFT:${a.o}`), `tl-${ri}`) : null}
                    {b?.n ? threadRow(at.get(`RIGHT:${b.n}`), `tr-${ri}`) : null}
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
  return (
    <div className={`thread${t.resolved ? " thread-resolved" : ""}`}>
      <button type="button" className="thread-head" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <span className="flex-auto text-left">
          {hunk && <span className="text-mono f6">{t.path}</span>}
          {!hunk && <span className="f6">{t.comments.length > 0 ? `${t.comments[0].actor || "ghost"}: ${t.total} ${t.total === 1 ? "comment" : "comments"}` : ""}</span>}
        </span>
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
        </>
      )}
    </div>
  );
}

