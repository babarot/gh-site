import { CheckIcon, XIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api, type OptionKind } from "./api";
import type { IssueRef, Option } from "./gen/server";
import { LabelChip, StateIcon } from "./ItemRow";

// useDebounced is v once it has stayed the same for ms.
function useDebounced<T>(v: T, ms = 250): T {
  const [d, setD] = useState(v);
  useEffect(() => {
    const t = setTimeout(() => setD(v), ms);
    return () => clearTimeout(t);
  }, [v, ms]);
  return d;
}

// Popover is a box over the page, below what opened it; on a phone, a
// sheet at the bottom. Escape, or a click outside, closes it.
export function Popover({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    const down = (e: PointerEvent) => {
      const t = e.target as HTMLElement;
      // the button that opened it closes it by its own click
      if (ref.current && !ref.current.contains(t) && !t.closest?.('[aria-expanded="true"]')) onClose();
    };
    document.addEventListener("keydown", key);
    // after the click that opened it
    const t = setTimeout(() => document.addEventListener("pointerdown", down));
    return () => {
      clearTimeout(t);
      document.removeEventListener("keydown", key);
      document.removeEventListener("pointerdown", down);
    };
  }, [onClose]);
  return (
    <div className="popover-box" role="dialog" aria-label={title} ref={ref}>
      <div className="popover-head">
        <b>{title}</b>
        <button type="button" className="btn-octicon" aria-label="Close" onClick={onClose}>
          <XIcon />
        </button>
      </div>
      {children}
    </div>
  );
}

// remote kinds are narrowed by GitHub as the filter is typed; the others
// are read whole and narrowed here.
const remote: OptionKind[] = ["labels", "assignees", "reviewers"];

// Picker chooses options of a field. With onChange, several: what was
// added and taken away is given back when it closes. With onPick, one:
// given back when clicked.
export function Picker(props: {
  repo: string;
  kind: OptionKind;
  q?: string;
  title: string;
  // chosen says whether an option is chosen when the picker opens
  chosen: (o: Option) => boolean;
  only?: (o: Option) => boolean;
  onPick?: (o: Option) => void;
  onChange?: (add: Option[], remove: Option[]) => void;
  onClear?: () => void;
  clearLabel?: string;
  onClose: () => void;
}) {
  const { repo, kind, title, chosen, only, onPick, onChange, onClear, clearLabel, onClose } = props;
  const multi = !!onChange;
  const [filter, setFilter] = useState("");
  const q = useDebounced(filter.trim());
  const narrowed = remote.includes(kind) ? q : "";
  const opts = useQuery({
    queryKey: ["options", repo, kind, props.q ?? narrowed],
    queryFn: () => api.options(repo, kind, props.q ?? narrowed),
    staleTime: 5 * 60_000,
  });
  // the options clicked, by ID, and whether each is chosen now: the others
  // are as they were, also those GitHub does not list until searched for
  const [touched, setTouched] = useState<Map<string, { o: Option; on: boolean }>>(new Map());
  const all = opts.data?.options ?? [];
  const isOn = (o: Option) => touched.get(o.id)?.on ?? chosen(o);
  const shown = all.filter((o) => (!only || only(o)) && o.name.toLowerCase().includes(filter.trim().toLowerCase()));
  // flush gives back what changed, once: when the picker is closed, or
  // goes away as the button that opened it is clicked again
  const flushed = useRef(false);
  const flush = () => {
    if (flushed.current || !onChange) return;
    flushed.current = true;
    const t = [...touched.values()];
    const add = t.filter((x) => x.on && !chosen(x.o)).map((x) => x.o);
    const remove = t.filter((x) => !x.on && chosen(x.o)).map((x) => x.o);
    if (add.length || remove.length) onChange(add, remove);
  };
  const last = useRef(flush);
  last.current = flush;
  useEffect(() => {
    flushed.current = false;
    return () => last.current();
  }, []);
  const close = () => {
    flush();
    onClose();
  };
  const click = (o: Option) => {
    if (!multi) {
      onPick?.(o);
      onClose();
      return;
    }
    setTouched((t) => new Map(t).set(o.id, { o, on: !isOn(o) }));
  };
  return (
    <Popover title={title} onClose={close}>
      <input
        className="form-control input-sm width-full mb-2"
        placeholder="Filter"
        aria-label="Filter"
        value={filter}
        autoFocus
        onChange={(e) => setFilter(e.target.value)}
      />
      <div className="picker-list" role="listbox" aria-multiselectable={multi}>
        {onClear && (
          <button
            type="button"
            className="picker-item"
            onClick={() => {
              onClear();
              onClose();
            }}
          >
            <span className="picker-check" />
            <span className="color-fg-muted">{clearLabel ?? "Clear"}</span>
          </button>
        )}
        {opts.isPending && <p className="color-fg-muted f6 p-2 mb-0">Loading…</p>}
        {opts.isError && <p className="color-fg-danger f6 p-2 mb-0">{opts.error.message}</p>}
        {opts.data && shown.length === 0 && <p className="color-fg-muted f6 p-2 mb-0">Nothing matches</p>}
        {shown.map((o) => {
          const on = isOn(o);
          return (
            <button key={o.id} type="button" role="option" aria-selected={on} className="picker-item" onClick={() => click(o)}>
              <span className="picker-check">{on && <CheckIcon size={14} />}</span>
              <span className="picker-text">
                {kind === "labels" ? <LabelChip name={o.name} color={o.color ?? "ededed"} /> : <span className="text-bold">{o.name}</span>}
                {o.description && <span className="picker-desc">{o.description}</span>}
              </span>
            </button>
          );
        })}
      </div>
      {multi && (
        <div className="popover-foot">
          <button type="button" className="btn btn-sm btn-primary" onClick={close}>
            Done
          </button>
        </div>
      )}
    </Popover>
  );
}

// IssueFinder chooses an issue of repo, found by words in its title or by
// number.
export function IssueFinder(props: { repo: string; title: string; not?: string[]; onPick: (r: IssueRef) => void; onClose: () => void }) {
  const { repo, title, not = [], onPick, onClose } = props;
  const [text, setText] = useState("");
  const q = useDebounced(text.trim());
  const found = useQuery({
    queryKey: ["find", repo, q],
    queryFn: () => api.find(repo, q),
    enabled: q !== "",
    staleTime: 60_000,
  });
  const issues = (found.data?.issues ?? []).filter((r) => r.id && !not.includes(r.id));
  return (
    <Popover title={title} onClose={onClose}>
      <input
        className="form-control input-sm width-full mb-2"
        placeholder="Search by title or #number"
        aria-label="Search issues"
        value={text}
        autoFocus
        onChange={(e) => setText(e.target.value)}
      />
      <div className="picker-list" role="listbox">
        {q !== "" && found.isPending && <p className="color-fg-muted f6 p-2 mb-0">Searching…</p>}
        {found.isError && <p className="color-fg-danger f6 p-2 mb-0">{found.error.message}</p>}
        {found.data && issues.length === 0 && <p className="color-fg-muted f6 p-2 mb-0">No issues found</p>}
        {issues.map((r) => (
          <button
            key={r.id}
            type="button"
            role="option"
            aria-selected={false}
            className="picker-item"
            onClick={() => {
              onPick(r);
              onClose();
            }}
          >
            <span className="picker-check">
              <StateIcon item={r} />
            </span>
            <span className="picker-text">
              <span>{r.title}</span>
              <span className="picker-desc">
                {r.repo}#{r.number}
              </span>
            </span>
          </button>
        ))}
      </div>
    </Popover>
  );
}
