import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";
import { api } from "./api";
import type { InboxMark } from "./gen/server";

// useInbox is the user's GitHub notifications, kept fresh by the server's
// events.
export function useInbox() {
  return useQuery({ queryKey: ["inbox"], queryFn: api.inbox, staleTime: 60_000 });
}

// useUnread is the issues and pull requests with an unread notification,
// as owner/name#number, and the number of unread notifications: one
// meaning of unread everywhere, GitHub's.
export function useUnread(): { items: Set<string>; repos: Map<string, number>; count: number } {
  const inbox = useInbox();
  return useMemo(() => {
    const items = new Set<string>();
    const repos = new Map<string, number>();
    let count = 0;
    for (const n of inbox.data?.notifications ?? []) {
      if (!n.unread) continue;
      count++;
      repos.set(n.repo, (repos.get(n.repo) ?? 0) + 1);
      if (n.number) items.add(`${n.repo}#${n.number}`);
    }
    return { items, repos, count };
  }, [inbox.data]);
}

// useMarkInbox marks notifications read or done; the page shows the inbox
// the server answers with.
export function useMarkInbox() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (m: InboxMark) => api.markInbox(m),
    onSuccess: (next) => qc.setQueryData(["inbox"], next),
  });
}

// useReadOnOpen marks the notifications of the issue or pull request shown
// read, once, unless the config file turned it off.
export function useReadOnOpen(repo: string, number: number) {
  const inbox = useInbox();
  const { items } = useUnread();
  const mark = useMarkInbox();
  const done = useRef("");
  const key = `${repo}#${number}`;
  const unread = items.has(key);
  const on = inbox.data?.readOnOpen ?? false;
  useEffect(() => {
    if (!on || !unread || done.current === key) return;
    done.current = key;
    mark.mutate({ op: "readItem", repo, number });
  }, [on, unread, key, repo, number, mark]);
}
