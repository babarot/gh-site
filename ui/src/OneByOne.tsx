import { CheckIcon, ChevronLeftIcon, ChevronRightIcon, EyeIcon, KebabHorizontalIcon, SyncIcon, XIcon } from "@primer/octicons-react";
import { useEffect, useRef, useState } from "react";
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

  if (step === "done" || n === 0) {
    return (
      <div className={`step-sum${touch ? " step-touch" : ""}`}>
        <div className="step-top">
          <div className="step-sum-head">
            <div>
              <h3 className="f4">{chosenRows.length ? `${chosenRows.length} of ${all} selected` : "Nothing selected"}</h3>
              <p className="color-fg-muted f6 mb-0">
                {chosenRows.length ? `${touch ? "Tap" : "Click"} × to drop one, or run a change on them.` : "Go back to choose some."}
              </p>
            </div>
            <button className="btn btn-sm" type="button" onClick={() => onStep(0)}>
              <SyncIcon size={14} /> Start over
            </button>
            <button className="btn-octicon" type="button" aria-label="Back to the list" onClick={props.onExit}>
              <XIcon />
            </button>
          </div>
          {notSeen >= 0 && <NotSeen rows={rows} total={all} seen={seen} chosen={chosen} from={notSeen} onStep={onStep} />}
        </div>
        <ul className="Box step-sum-list">
          {chosenRows.map((r) => (
            <li key={r.item.id} className="Box-row step-sum-row">
              <StateIcon item={r.item} />
              <div className="flex-auto min-width-0">
                <ItemLink item={r.item} className="Link--primary text-bold">
                  {r.item.title}
                </ItemLink>
                <div className="f6 color-fg-muted">
                  {r.item.repo}#{r.item.number}
                </div>
              </div>
              <button className="btn-octicon" type="button" aria-label={`Drop ${r.item.repo}#${r.item.number}`} onClick={() => onChoose(r, false)}>
                <XIcon />
              </button>
            </li>
          ))}
        </ul>
        {chosenRows.length > 0 && (
          <div className="step-bar">
            <Ops lead={ops.lead} rest={ops.rest} onOp={props.onOp} />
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
  const count = (
    <span className="step-count f6 color-fg-muted">
      {i + 1} / {all}
      {chosen.size > 0 && ` · ${chosen.size} selected`}
    </span>
  );
  const exit = (
    <button className="btn-octicon" type="button" aria-label="Back to the list" onClick={props.onExit}>
      <XIcon />
    </button>
  );
  const bar = (
    <div className="step-bar">
      {!touch && count}
      <button className="btn btn-sm" type="button" aria-label="Previous" disabled={i === 0} onClick={() => onStep(i - 1)}>
        <ChevronLeftIcon />
      </button>
      <button
        className="btn btn-sm"
        type="button"
        onClick={() => {
          if (on) onChoose(row, false);
          next();
        }}
      >
        {on ? "Unselect" : "Skip"} <ChevronRightIcon />
      </button>
      <button
        className={`btn btn-sm${on ? " step-on" : " btn-primary"}`}
        type="button"
        onClick={() => {
          if (!on) onChoose(row, true);
          next();
        }}
      >
        <CheckIcon /> {on ? "Selected" : "Select"}
      </button>
      <Rest
        onAll={() => {
          props.onChooseMany(rows.slice(i), true);
          onStep("done");
        }}
        onMergeable={() => props.onMergeable(rows.slice(i)).then(() => onStep("done"))}
        onSkip={() => onStep("done")}
      />
      <button className="btn btn-sm" type="button" onClick={done}>
        Done
      </button>
      {!touch && exit}
    </div>
  );
  return (
    <div className={`step${touch ? " step-touch" : ""}`}>
      {touch ? (
        <div className="step-top step-head">
          {count}
          {exit}
        </div>
      ) : (
        <div className="step-top">{bar}</div>
      )}
      <ItemPreview key={row.item.id} item={row.item} className="step-preview" onShown={props.onShown} />
      {touch && bar}
    </div>
  );
}

// Rest are the choices for the items not shown yet, at once.
function Rest({ onAll, onMergeable, onSkip }: { onAll: () => void; onMergeable: () => Promise<void>; onSkip: () => void }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [open]);
  return (
    <span className="step-rest" ref={ref}>
      <button className="btn btn-sm" type="button" aria-label="The rest" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <KebabHorizontalIcon />
      </button>
      {open && (
        <div className="step-menu" role="menu">
          <button type="button" role="menuitem" onClick={() => (setOpen(false), onAll())}>
            Select all remaining
          </button>
          <button
            type="button"
            role="menuitem"
            disabled={busy}
            onClick={() => {
              setBusy(true);
              void onMergeable().finally(() => (setBusy(false), setOpen(false)));
            }}
          >
            {busy ? "Reading their checks…" : "Select the mergeable ones"}
          </button>
          <button type="button" role="menuitem" onClick={() => (setOpen(false), onSkip())}>
            Skip all remaining
          </button>
        </div>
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
  return (
    <>
      {lead && (
        <button className="btn btn-primary" type="button" onClick={() => onOp(lead)}>
          {opLabels[lead]}
        </button>
      )}
      <select className="form-select" aria-label="More actions" value="" onChange={(e) => e.target.value && onOp(e.target.value)}>
        <option value="">{lead ? "More…" : "Actions…"}</option>
        {rest.map((o) => (
          <option key={o} value={o}>
            {opLabels[o]}
          </option>
        ))}
      </select>
    </>
  );
}
