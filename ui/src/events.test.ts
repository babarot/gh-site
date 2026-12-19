import { QueryClient } from "@tanstack/react-query";
import { onConnect, onEvent } from "./events";
import type { Event, RateLimit } from "./gen/server";

// keys are what the pages may have fetched, each with something in it.
const keys: unknown[][] = [
  ["ratelimit"],
  ["viewer"],
  ["issue", "octo-org/tool#7"],
  ["issue", "octo-org/tool#8"],
  ["pull", "octo-org/tool#7"],
  ["threads", "octo-org/tool#7"],
  ["home"],
  ["inbox"],
  ["proposals"],
  ["trusted"],
  ["conversations"],
  ["conversation", "c-1"],
  ["conversation", "c-2"],
  ["bulk"],
  ["bulk", "j-1"],
  ["bulk", "j-2"],
  ["repos"],
  ["repos", "tool"],
  ["favorites"],
  ["list", "is:open is:pr", "", 100],
  ["list", "is:open is:issue", "", 100],
  ["session"],
  ["views"],
];

function fetched(): QueryClient {
  const queries = new QueryClient();
  for (const k of keys) {
    // a list's data says the query it was read for
    queries.setQueryData(k, k[0] === "list" ? { query: k[1] } : { k });
  }
  return queries;
}

// stale are the keys an event left to be read again.
function stale(queries: QueryClient): string[] {
  return keys.filter((k) => queries.getQueryState(k)?.isInvalidated).map((k) => k.join(" "));
}

function after(e: Event): string[] {
  const queries = fetched();
  onEvent(queries, e);
  return stale(queries);
}

describe("an event of the server", () => {
  it("reads again what it says changed, and nothing else", () => {
    expect(after({ type: "viewer" })).toEqual(["viewer"]);
    expect(after({ type: "issue", issue: "octo-org/tool#7" })).toEqual(["issue octo-org/tool#7", "pull octo-org/tool#7"]);
    expect(after({ type: "threads", issue: "octo-org/tool#7" })).toEqual(["threads octo-org/tool#7"]);
    expect(after({ type: "home" })).toEqual(["home"]);
    expect(after({ type: "inbox" })).toEqual(["inbox"]);
    expect(after({ type: "proposals" })).toEqual(["proposals"]);
    expect(after({ type: "trust", repo: "octo-org/tool" })).toEqual(["trusted"]);
    expect(after({ type: "conversation", conversation: "c-1" })).toEqual(["conversations", "conversation c-1"]);
    expect(after({ type: "conversation" })).toEqual(["conversations"]);
    expect(after({ type: "repos" })).toEqual(["repos", "repos tool"]);
    expect(after({ type: "favorites" })).toEqual(["home", "repos", "repos tool", "favorites"]);
  });

  it("reads again a bulk job, and the list of jobs but not the others", () => {
    expect(after({ type: "bulk", job: "j-1" })).toEqual(["bulk", "bulk j-1"]);
    expect(after({ type: "bulk" })).toEqual(["bulk"]);
  });

  it("reads again the lists read for the query it names", () => {
    expect(after({ type: "list", list: "is:open is:pr" })).toEqual(["list is:open is:pr  100"]);
    expect(after({ type: "list", list: "something else" })).toEqual([]);
  });

  it("leaves alone what it does not name", () => {
    expect(after({ type: "proposals", conversation: "c-1" })).toEqual([]);
    expect(after({ type: "issue" })).toEqual([]);
    expect(after({ type: "something new" })).toEqual([]);
  });

  it("puts the rate limit it carries in place, without reading it again", () => {
    const queries = fetched();
    const limit = { budget: "420 graphql points left" } as unknown as RateLimit;
    onEvent(queries, { type: "ratelimit", rateLimit: limit });
    expect(queries.getQueryData(["ratelimit"])).toEqual(limit);
    expect(stale(queries)).toEqual([]);
  });
});

describe("the stream of events, once it has connected", () => {
  it("reads again what may have changed while it was down", () => {
    const queries = fetched();
    onConnect(queries);
    expect(stale(queries)).toEqual([
      "ratelimit",
      "issue octo-org/tool#7",
      "issue octo-org/tool#8",
      "pull octo-org/tool#7",
      "threads octo-org/tool#7",
      "home",
      "inbox",
      "proposals",
      "bulk",
      "bulk j-1",
      "bulk j-2",
      "repos",
      "repos tool",
      "favorites",
      "list is:open is:pr  100",
      "list is:open is:issue  100",
    ]);
  });
});
