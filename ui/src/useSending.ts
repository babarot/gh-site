import { useRef, useState } from "react";

// useSending is whether something is being sent: run sends once, and
// does nothing while it is sending.
export function useSending() {
  const busy = useRef(false);
  const [on, setOn] = useState(false);
  const run = async (f: () => Promise<unknown>) => {
    if (busy.current) return;
    busy.current = true;
    setOn(true);
    try {
      await f();
    } finally {
      busy.current = false;
      setOn(false);
    }
  };
  return { on, run };
}
