import { XIcon } from "@primer/octicons-react";
import { useEffect } from "react";

// Dialog is a box in the middle of the page, over a backdrop that dims it;
// on a phone, a sheet at the bottom. Escape, or a click on the backdrop,
// closes it. An Escape a popover in it took closes only the popover.
// Its children are a "dialog-body", and a "dialog-foot" if it has buttons.
export function Dialog({ label, title, onClose, children }: { label: string; title: React.ReactNode; onClose: () => void; children: React.ReactNode }) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && !e.isComposing && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  return (
    <div className="dialog-back" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dialog" role="dialog" aria-label={label}>
        <div className="dialog-head">
          <h2 className="f4">{title}</h2>
          <button className="btn-octicon" type="button" aria-label="Close" onClick={onClose}>
            <XIcon />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}
