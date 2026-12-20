import { useEffect, useState } from "react";

// What a page shows while what it reads has not come: grey bars in the
// shape of what will be there, so nothing moves when it comes. They show
// only after a moment, so what comes at once (kept, or read ahead) shows no
// placeholder at all.

const lateBy = 200;

// useLate is false until ms have passed since the component came.
export function useLate(ms = lateBy): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setLate(true), ms);
    return () => clearTimeout(t);
  }, [ms]);
  return late;
}

// Pending holds the placeholders of what label names: read aloud as
// loading at once, drawn only after a moment.
export function Pending({ label, className, children }: { label: string; className?: string; children: React.ReactNode }) {
  const late = useLate();
  return (
    <div className={className} role="status" aria-busy="true" aria-label={label}>
      <span className="sr-only">Loading…</span>
      {late && children}
    </div>
  );
}

// Bar is a line of text not come yet, width wide.
export function Bar({ width, className }: { width: string; className?: string }) {
  return <span className={`skel${className ? ` ${className}` : ""}`} style={{ width }} aria-hidden="true" />;
}

// the widths of the bars, so bars one under another do not look alike
const textWidths = ["92%", "84%", "96%", "71%", "88%", "64%", "90%", "77%"];
const rowWidths = ["62%", "74%", "55%", "68%", "80%", "58%"];
const eventWidths = ["46%", "58%", "38%", "52%"];
const codeWidths = ["34%", "52%", "61%", "28%", "45%", "70%", "39%", "56%", "22%", "48%"];
const at = (ws: string[], i: number) => ws[i % ws.length];

// Text is a paragraph of n lines.
export function Text({ lines = 3 }: { lines?: number }) {
  return (
    <div className="skel-text">
      {Array.from({ length: lines }, (_, i) => (
        <Bar key={i} width={i === lines - 1 ? "48%" : at(textWidths, i)} />
      ))}
    </div>
  );
}

// Rows are n rows of a list: where each is, and its title.
export function Rows({ n = 6 }: { n?: number }) {
  return (
    <div className="skel-rows">
      {Array.from({ length: n }, (_, i) => (
        <div key={i} className="skel-row">
          <Bar width="28%" className="skel-sm" />
          <Bar width={at(rowWidths, i)} />
        </div>
      ))}
    </div>
  );
}

// Box is a comment or a description: a head, and its text.
export function Box({ lines = 4 }: { lines?: number }) {
  return (
    <div className="skel-box">
      <div className="skel-box-head">
        <Bar width="32%" className="skel-sm" />
      </div>
      <div className="skel-box-body">
        <Text lines={lines} />
      </div>
    </div>
  );
}

// Events are n lines of a timeline.
export function Events({ n = 3 }: { n?: number }) {
  return (
    <div className="skel-events">
      {Array.from({ length: n }, (_, i) => (
        <div key={i} className="skel-event">
          <span className="skel skel-dot" aria-hidden="true" />
          <Bar width={at(eventWidths, i)} className="skel-sm" />
        </div>
      ))}
    </div>
  );
}

// Diff is a file of a diff: its name, and lines of code.
export function Diff({ lines = 10 }: { lines?: number }) {
  return (
    <div className="skel-box">
      <div className="skel-box-head">
        <Bar width="40%" className="skel-sm" />
      </div>
      <div className="skel-diff">
        {Array.from({ length: lines }, (_, i) => (
          <Bar key={i} width={at(codeWidths, i)} className="skel-sm" />
        ))}
      </div>
    </div>
  );
}

// Side is the column beside an issue or pull request: a few sections.
export function Side() {
  return (
    <div className="skel-side">
      {["Labels", "Assignees", "Milestone"].map((s) => (
        <div key={s} className="skel-side-sec">
          <Bar width="40%" className="skel-sm" />
          <Bar width="70%" className="skel-sm" />
        </div>
      ))}
    </div>
  );
}
