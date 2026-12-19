import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { PRStatus, SearchResult } from "./gen/server";

// every is how often the statuses of the pull requests on screen are asked
// for again: checks and reviews change without the pull request being
// updated. The server reads GitHub no more often than this.
const every = 60_000;

// useStatuses keeps the statuses of the pull requests whose rows are on
// screen in list, asking for them when rows come into view and every minute
// while the page is shown.
export function useStatuses(list: React.RefObject<HTMLElement | null>, data: SearchResult | undefined) {
  const [statuses, setStatuses] = useState<Record<string, PRStatus>>({});
  const visible = useRef(new Set<string>());
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => {
    const el = list.current;
    if (!el || !data || typeof IntersectionObserver === "undefined") return;
    let live = true;
    const ask = () => {
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => {
        if (document.visibilityState === "hidden") return;
        const ids = [...visible.current].slice(0, 100);
        if (ids.length === 0) return;
        api.statuses(ids).then(
          (r) => live && setStatuses((s) => ({ ...s, ...r.statuses })),
          () => {},
        );
      }, 250);
    };
    const io = new IntersectionObserver((entries) => {
      for (const e of entries) {
        const id = (e.target as HTMLElement).dataset.id;
        if (!id) continue;
        if (e.isIntersecting) visible.current.add(id);
        else visible.current.delete(id);
      }
      ask();
    });
    el.querySelectorAll<HTMLElement>("[data-pr]").forEach((r) => io.observe(r));
    const tick = window.setInterval(ask, every);
    const onShow = () => document.visibilityState === "visible" && ask();
    document.addEventListener("visibilitychange", onShow);
    return () => {
      live = false;
      io.disconnect();
      visible.current.clear();
      window.clearInterval(tick);
      window.clearTimeout(timer.current);
      document.removeEventListener("visibilitychange", onShow);
    };
  }, [list, data]);
  return statuses;
}
