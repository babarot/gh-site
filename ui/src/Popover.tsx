import { XIcon } from "@primer/octicons-react";
import { useEffect, useRef } from "react";

// Popover is a box over the page, below what opened it; on a phone, a
// sheet at the bottom. Escape, or a click outside, closes it.
export function Popover({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      // taken here, so a dialog the popover is in stays open
      e.preventDefault();
      onClose();
    };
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
      {/* what scrolls is inside the box, so the box's blur stays behind all of it */}
      <div className="popover-in">
        <div className="popover-head">
          <b>{title}</b>
          <button type="button" className="btn-octicon" aria-label="Close" onClick={onClose}>
            <XIcon />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}
