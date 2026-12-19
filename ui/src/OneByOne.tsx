import { ArrowLeftIcon, CheckCircleIcon, CheckIcon, ChevronLeftIcon, ChevronRightIcon, EyeIcon, GitMergeIcon, KebabHorizontalIcon, SkipIcon, SyncIcon, XIcon } from "@primer/octicons-react";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { Popover } from "./Popover";
import { opLabels, opsFor, type Chosen } from "./Bulk";
import type { Row } from "./gen/server";
import { ItemLink, StateIcon } from "./ItemRow";
import { ItemPreview } from "./Preview";

// Step is where one by one is: the index of the item shown, or "done" for
// the summary of what was chosen.
export type Step = number | "done";

// OneByOne shows a list's items one at a time, each with its preview, to
// choose or skip it, and then what was chosen, to run a change on it. With
// a finger (touch), its buttons are in a bar fixed at the bottom and Done
// goes to the summary; with a mouse, they are above the item and Done
// opens the confirmation at once, as the list's own bar would.
export function OneByOne(props: {
  rows: Row[];
  // total is how many the list has, read or not
  total: number;
  step: Step;
  chosen: Map<string, Chosen>;
  // seen are the items shown, so the summary can say which were not
  seen: Set<string>;
  touch: boolean;
  action?: string;
  onStep: (step: Step) => void;
  onChoose: (row: Row, on: boolean) => void;
  onChooseMany: (rows: Row[], on: boolean) => void;
  // onMergeable chooses those of rows that can be merged now
  onMergeable: (rows: Row[]) => Promise<void>;
  onOp: (op: string) => void;
  onExit: () => void;
  onShown: (id: string, head: string) => void;
}) {
  const { rows, step, chosen, seen, touch, onStep, onChoose } = props;
  const n = rows.length;
  const all = Math.max(n, props.total);
  const notSeen = rows.findIndex((r) => !seen.has(r.item.id));
  const chosenRows = rows.filter((r) => chosen.has(r.item.id));
  const ops = chosenRows.length ? opsFor([...chosen.values()], props.action) : { rest: [] as string[] };

  // the top bar: where it is, how far, and Done and the rest; it stays
  // under the header, whose height differs with the width
  const top = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const hdr = document.querySelector<HTMLElement>(".hdr");
    if (!hdr || !top.current) return;
    const at = () => top.current && (top.current.style.top = `${hdr.offsetHeight}px`);
    at();
    const ro = new ResizeObserver(at);
    ro.observe(hdr);
    return () => ro.disconnect();
  });
  const exit = !touch && (
    <button className="btn-octicon step-exit" type="button" onClick={props.onExit}>
      <ArrowLeftIcon /> Back to the list
    </button>
  );
  const progress = (at: number) => (
    <>
      <span className="step-count">
        <b>{Math.min(at + 1, all)}</b> / {all}
      </span>
      <span className="step-prog" aria-hidden="true">
        <i style={{ width: `${Math.round((100 * at) / Math.max(all, 1))}%` }} />
      </span>
    </>
  );

  if (step === "done" || n === 0) {
    const cont = notSeen >= 0 && <NotSeen rows={rows} total={all} seen={seen} chosen={chosen} from={notSeen} onStep={onStep} />;
    const acts = chosenRows.length ? (
      <Ops lead={ops.lead} rest={ops.rest} onOp={props.onOp} />
    ) : (
      <button className="btn" type="button" onClick={props.onExit}>
        <ArrowLeftIcon /> Back to the list
      </button>
    );
    return (
      <div className={`step step-sum${touch ? " step-touch" : ""}`}>
        <div className="step-top" ref={top}>
          <div className="step-bar">
            {exit}
            {progress(all)}
            <span className="step-count">
              <b>{chosenRows.length}</b> selected
            </span>
          </div>
          <div className="step-sum-head">
            <div>
              <h3>{chosenRows.length ? `${chosenRows.length} of ${all} selected` : "Nothing selected"}</h3>
              <p className="color-fg-muted f6 mb-0">
                {chosenRows.length ? `${touch ? "Tap" : "Click"} × to drop one, or run a change on them.` : "Go back to choose some."}
              </p>
            </div>
            <button className="btn btn-sm" type="button" onClick={() => onStep(0)}>
              <SyncIcon size={14} /> Start over
            </button>
            {!touch && <span className="step-acts">{acts}</span>}
          </div>
          {!touch && cont}
        </div>
        {chosenRows.length > 0 && (
          <ul className="Box step-sum-list">
            {chosenRows.map((r) => (
              <li key={r.item.id} className="Box-row step-sum-row">
                <StateIcon item={r.item} />
                <div className="flex-auto min-width-0">
                  <div className="f6 color-fg-muted">
                    {r.item.repo}#{r.item.number}
                  </div>
                  <ItemLink item={r.item} className="Link--primary text-bold step-sum-title">
                    {r.item.title}
                  </ItemLink>
                </div>
                <button className="btn-octicon" type="button" aria-label={`Drop ${r.item.repo}#${r.item.number}`} onClick={() => onChoose(r, false)}>
                  <XIcon />
                </button>
              </li>
            ))}
          </ul>
        )}
        {touch && (
          <div className="step-foot">
            {cont}
            <div className="step-foot-row">{acts}</div>
          </div>
        )}
      </div>
    );
  }

  const i = Math.min(step, n - 1);
  const row = rows[i];
  const on = chosen.has(row.item.id);
  const next = () => onStep(i + 1 < n ? i + 1 : "done");
  const done = () => {
    // with a mouse, Done is the list's bar: it opens the confirmation
    if (!touch && ops.lead) props.onOp(ops.lead);
    else onStep("done");
  };
  const nav = (
    <>
      <button className="btn step-prev" type="button" aria-label="Previous" disabled={i === 0} onClick={() => onStep(i - 1)}>
        <ChevronLeftIcon />
      </button>
      <button
        className="btn"
        type="button"
        onClick={() => {
          if (on) onChoose(row, false);
          next();
        }}
      >
        {on ? "Unselect" : "Skip"} <ChevronRightIcon />
      </button>
      <button
        className={`btn${on ? " step-on" : " btn-primary"}`}
        type="button"
        onClick={() => {
          if (!on) onChoose(row, true);
          next();
        }}
      >
        <CheckIcon /> {on ? "Selected" : "Select"}
      </button>
    </>
  );
  const left = rows.slice(i);
  return (
    <div className={`step${touch ? " step-touch" : ""}`}>
      <div className="step-top" ref={top}>
        <div className="step-bar">
          {exit}
          {progress(i)}
          {!touch && <span className="step-nav">{nav}</span>}
          <button className={`btn btn-sm${touch && chosen.size ? " btn-primary" : ""}`} type="button" onClick={done}>
            Done{chosen.size ? ` · ${chosen.size}` : ""}
          </button>
          <Rest
            title={`${all - i} left, from #${row.item.number}`}
            count={all - i}
            chosenLeft={left.filter((r) => chosen.has(r.item.id)).length}
            onAll={() => {
              props.onChooseMany(left, true);
              onStep("done");
            }}
            onMergeable={() => props.onMergeable(left).then(() => onStep("done"))}
            onSkip={() => {
              props.onChooseMany(left, false);
              onStep("done");
            }}
          />
        </div>
      </div>
      <ItemPreview key={row.item.id} item={row.item} next={rows[i + 1]?.item} className="step-preview" onShown={props.onShown} />
      {touch && <div className="step-foot step-foot-row">{nav}</div>}
    </div>
  );
}

// Rest are the choices for the items not shown yet, at once: a menu below
// its button, or on a phone a sheet at the bottom.
function Rest(props: { title: string; count: number; chosenLeft: number; onAll: () => void; onMergeable: () => Promise<void>; onSkip: () => void }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const close = useCallback(() => setOpen(false), []);
  return (
    <span className="step-rest">
      <button className="btn btn-sm" type="button" aria-label="The rest" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <KebabHorizontalIcon />
      </button>
      {open && (
        <Popover title={props.title} onClose={close}>
          <div className="step-menu" role="menu">
            <button type="button" role="menuitem" onClick={() => (setOpen(false), props.onAll())}>
              <CheckCircleIcon size={20} />
              <span>
                Select all remaining ({props.count})<small>Choose this one and every one after it, then finish</small>
              </span>
            </button>
            <button
              type="button"
              role="menuitem"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                void props.onMergeable().finally(() => (setBusy(false), setOpen(false)));
              }}
            >
              <GitMergeIcon size={20} />
              <span>
                {busy ? "Reading their checks…" : "Select the mergeable ones"}
                <small>Only those with no failing checks, no conflicts and not a draft</small>
              </span>
            </button>
            <button type="button" role="menuitem" onClick={() => (setOpen(false), props.onSkip())}>
              <SkipIcon size={20} />
              <span>
                Skip all remaining
                <small>{props.chosenLeft ? `Unselect the ${props.chosenLeft} chosen among them, then finish` : "Leave them unselected and finish"}</small>
              </span>
            </button>
          </div>
        </Popover>
      )}
    </span>
  );
}

// NotSeen says how many items were not shown, and goes on from the first.
export function NotSeen(props: { rows: Row[]; total: number; seen: Set<string>; chosen: Map<string, Chosen>; from: number; onStep: (step: Step) => void }) {
  const { rows, seen, chosen, from } = props;
  const left = rows.filter((r) => !seen.has(r.item.id));
  const picked = left.filter((r) => chosen.has(r.item.id)).length;
  // the rows not read yet were not seen either
  const notSeen = left.length + Math.max(0, props.total - rows.length);
  return (
    <button className="step-cont" type="button" onClick={() => props.onStep(from)}>
      <EyeIcon />
      <span className="flex-auto">
        {notSeen} not seen{picked ? `, ${picked} chosen without looking` : ""}
      </span>
      <b>
        Continue from {from + 1} <ChevronRightIcon />
      </b>
    </button>
  );
}

function Ops({ lead, rest, onOp }: { lead?: string; rest: string[]; onOp: (op: string) => void }) {
  const more = (
    <select aria-label="More actions" value="" onChange={(e) => e.target.value && onOp(e.target.value)}>
      <option value="">{lead ? "More…" : "Actions…"}</option>
      {rest.map((o) => (
        <option key={o} value={o}>
          {opLabels[o]}
        </option>
      ))}
    </select>
  );
  if (!lead)
    return (
      <span className="btn btn-primary step-select">
        Actions… {more}
      </span>
    );
  return (
    <>
      <button className="btn btn-primary" type="button" onClick={() => onOp(lead)}>
        {opLabels[lead]}
      </button>
      {rest.length > 0 && (
        <span className="btn step-select step-more">
          <KebabHorizontalIcon />
          {more}
        </span>
      )}
    </>
  );
}
