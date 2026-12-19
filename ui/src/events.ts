import type { QueryClient } from "@tanstack/react-query";
import type { Event, SearchResult } from "./gen/server";

// onEvent brings what the pages fetched up to date with an event of the
// server: it reads again what the event says changed, or, for the rate
// limit, puts the event's value in place. Each event says what changed in
// its own way, so each is handled on its own.
export function onEvent(queries: QueryClient, e: Event) {
  if (e.type === "ratelimit" && e.rateLimit) queries.setQueryData(["ratelimit"], e.rateLimit);
  if (e.type === "viewer") void queries.invalidateQueries({ queryKey: ["viewer"] });
  if (e.type === "issue" && e.issue) {
    void queries.invalidateQueries({ queryKey: ["issue", e.issue] });
    void queries.invalidateQueries({ queryKey: ["pull", e.issue] });
  }
  if (e.type === "threads" && e.issue) void queries.invalidateQueries({ queryKey: ["threads", e.issue] });
  if (e.type === "home") void queries.invalidateQueries({ queryKey: ["home"] });
  if (e.type === "inbox") void queries.invalidateQueries({ queryKey: ["inbox"] });
  if (e.type === "proposals" && !e.conversation) void queries.invalidateQueries({ queryKey: ["proposals"] });
  if (e.type === "trust") void queries.invalidateQueries({ queryKey: ["trusted"] });
  if (e.type === "conversation") {
    void queries.invalidateQueries({ queryKey: ["conversations"] });
    if (e.conversation) void queries.invalidateQueries({ queryKey: ["conversation", e.conversation] });
  }
  if (e.type === "bulk") {
    if (e.job) void queries.invalidateQueries({ queryKey: ["bulk", e.job] });
    void queries.invalidateQueries({ queryKey: ["bulk"], exact: true });
  }
  if (e.type === "repos") void queries.invalidateQueries({ queryKey: ["repos"] });
  if (e.type === "favorites")
    void queries.invalidateQueries({ predicate: (q) => ["favorites", "home", "repos"].includes(q.queryKey[0] as string) });
  if (e.type === "list")
    void queries.invalidateQueries({
      predicate: (q) => q.queryKey[0] === "list" && (q.state.data as SearchResult | undefined)?.query === e.list,
    });
}

// onConnect reads again, each time the stream of events has connected,
// what may have changed while it was down.
export function onConnect(queries: QueryClient) {
  void queries.invalidateQueries({
    predicate: (q) => ["ratelimit", "list", "home", "repos", "favorites", "issue", "pull", "threads", "inbox", "bulk", "proposals"].includes(q.queryKey[0] as string),
  });
}
