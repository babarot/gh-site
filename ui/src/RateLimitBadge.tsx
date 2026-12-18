import type { RateLimit } from "./gen/server";

const number = new Intl.NumberFormat("en-US");

function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

// RateLimitBadge shows the GraphQL points left this hour, which gh-site
// shares with gh and the other tools on the same token.
export function RateLimitBadge({ limit }: { limit: RateLimit | null }) {
  const g = limit?.graphql;
  if (!g?.known) return null;
  const low = g.held !== undefined && g.held !== "";
  const title = [
    `GraphQL: ${number.format(g.remaining)} of ${number.format(g.limit)} points left` + (g.resetAt ? `, back at ${clock(g.resetAt)}` : ""),
    limit && limit.rest.known ? `REST: ${number.format(limit.rest.remaining)} of ${number.format(limit.rest.limit)} left` : "",
    limit ? `gh-site spent ${number.format(limit.spent)} of ${number.format(limit.budget)} in the background this hour` : "",
  ]
    .filter(Boolean)
    .join("\n");
  return (
    <span className={low ? "points low" : "points"} title={title} aria-label={title}>
      {number.format(g.remaining)} pts
    </span>
  );
}

// RateLimitNotice says why GitHub requests wait or are held, when they do.
export function RateLimitNotice({ limit }: { limit: RateLimit | null }) {
  if (!limit) return null;
  const paused = [limit.graphql, limit.rest].map((a) => a.pausedUntil).filter((t): t is string => !!t);
  if (paused.length > 0) {
    const until = paused.sort().at(-1)!;
    return (
      <p className="notice" role="status">
        GitHub asked to wait: requests go again at {clock(until)}.
      </p>
    );
  }
  const held = limit.graphql.held || limit.rest.held;
  if (held) {
    return (
      <p className="notice" role="status">
        Refreshing in the background is paused: {held}.
      </p>
    );
  }
  return null;
}
