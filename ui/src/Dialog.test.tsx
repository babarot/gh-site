import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { Dialog } from "./Dialog";
import { Popover } from "./Popover";

// a dialog with a button that opens a popover in it
function Shown({ onClose }: { onClose: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog label="Change" title="Change" onClose={onClose}>
      <div className="dialog-body">
        <button type="button" aria-expanded={open} onClick={() => setOpen(true)}>
          Choose
        </button>
        {open && (
          <Popover title="Choices" onClose={() => setOpen(false)}>
            <p>one</p>
          </Popover>
        )}
      </div>
    </Dialog>
  );
}

describe("a dialog", () => {
  it("closes on Escape, and on a click on the backdrop but not in it", () => {
    const onClose = vi.fn();
    const { container } = render(<Shown onClose={onClose} />);
    fireEvent.click(screen.getByRole("dialog", { name: "Change" }));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(container.querySelector(".dialog-back")!);
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("stays open when Escape closes a popover in it", () => {
    const onClose = vi.fn();
    render(<Shown onClose={onClose} />);
    fireEvent.click(screen.getByRole("button", { name: "Choose" }));
    expect(screen.getByRole("dialog", { name: "Choices" })).toBeTruthy();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "Choices" })).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });
});
