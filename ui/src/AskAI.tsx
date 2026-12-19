import { ArrowLeftIcon, CheckIcon, HistoryIcon, PlusIcon, ToolsIcon, TrashIcon, XIcon } from "@primer/octicons-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { matchPath, useLocation, useSearchParams } from "react-router";
import { api, followTurn } from "./api";
import type { About, Conversation, Part, Turn, TurnDelta, View } from "./gen/server";
import { BulkDialog, opLabels } from "./Bulk";
import { ItemLink } from "./ItemRow";
import { Markdown } from "./Markdown";
import { ago } from "./time";

const openKey = "gh-site:ai";
const conversationKey = "gh-site:ai-conversation";

// useAIPanel is whether the Ask AI panel is open, kept in the browser.
export function useAIPanel(): [boolean, (open: boolean) => void] {
  const [open, setOpen] = useState(() => localStorage.getItem(openKey) === "open");
  return [
    open,
    (o: boolean) => {
      localStorage.setItem(openKey, o ? "open" : "closed");
      setOpen(o);
    },
  ];
}

// Chip is a thing on the page told to the AI: an issue or pull request, a
// list's query, a repository.
type Chip = { key: string; label: string; about: About };

// usePageContext is what the page shows, as chips.
export function usePageContext(views: View[]): Chip[] {
  const { pathname } = useLocation();
  const [params] = useSearchParams();
  return useMemo(() => {
    const item = matchPath("/github.com/:owner/:name/:kind/:number/*", pathname);
    if (item && (item.params.kind === "pull" || item.params.kind === "issues") && /^\d+$/.test(item.params.number ?? "")) {
      const repo = `${item.params.owner}/${item.params.name}`;
      const ref = `${repo}#${item.params.number}`;
      return [{ key: ref, label: ref, about: { items: [ref], repo } }];
    }
    const repo = matchPath("/github.com/:owner/:name/*", pathname);
    if (repo && repo.params.owner !== "notifications") {
      const name = `${repo.params.owner}/${repo.params.name}`;
      return [{ key: name, label: name, about: { repo: name } }];
    }
    const view = matchPath("/views/:id", pathname);
    const q = view ? views.find((v) => v.id === view.params.id)?.query : pathname === "/search" ? params.get("q") : null;
    if (q) return [{ key: `q:${q}`, label: q, about: { query: q } }];
    return [];
  }, [pathname, params, views]);
}

function merge(chips: Chip[]): About {
  const a: About = {};
  for (const c of chips) {
    if (c.about.repo) a.repo = c.about.repo;
    if (c.about.query) a.query = c.about.query;
    if (c.about.items) a.items = [...(a.items ?? []), ...c.about.items];
  }
  return a;
}

function suggestions(about: About): string[] {
  if (about.items?.length === 1) return ["Summarize this", "Is it ready to merge?"];
  if (about.query) return ["Which of these need me first?", "Summarize this list"];
  if (about.repo) return ["What needs my attention here?", "Summarize the open pull requests"];
  return ["What needs my attention today?", "Summarize my unread notifications"];
}

// apply puts a change of the running turn into the conversation.
export function apply(c: Conversation, d: TurnDelta): Conversation {
  const turns = [...c.turns];
  if (d.type === "turn" && d.turn) {
    const t = d.turn;
    const i = turns.findIndex((x) => x.seq === t.seq);
    if (i >= 0) turns[i] = t;
    else turns.push(t);
    return { ...c, turns };
  }
  const last = turns.at(-1);
  if (!last) return c;
  const parts = [...last.parts];
  if (d.type === "text" && parts[d.index]) parts[d.index] = { ...parts[d.index], text: (parts[d.index].text ?? "") + (d.text ?? "") };
  else if (d.type === "part" && d.part) parts[d.index] = d.part;
  turns[turns.length - 1] = { ...last, parts, notes: d.type === "notes" ? d.notes : last.notes };
  return { ...c, turns };
}

// AskAI is the panel to talk with an AI's CLI about what the page shows.
export function AskAI({ views, onClose }: { views: View[]; onClose: () => void }) {
  const queries = useQueryClient();
  const agents = useQuery({ queryKey: ["agents"], queryFn: api.agents, staleTime: Infinity });
  const [id, setIDState] = useState<string | null>(() => localStorage.getItem(conversationKey));
  const setID = (v: string | null) => {
    if (v) localStorage.setItem(conversationKey, v);
    else localStorage.removeItem(conversationKey);
    setIDState(v);
  };
  const conv = useQuery({
    queryKey: ["conversation", id],
    queryFn: () => api.conversation(id!),
    enabled: !!id,
    retry: false,
  });
  // a conversation deleted, or of another state directory, is let go
  useEffect(() => {
    if (conv.isError) setID(null);
  }, [conv.isError]);
  const [agent, setAgent] = useState("");
  const [history, setHistory] = useState(false);
  const [prompt, setPrompt] = useState("");
  const chips = usePageContext(views);
  const [dropped, setDropped] = useState<Set<string>>(new Set());
  const told = chips.filter((c) => !dropped.has(c.key));
  const about = merge(told);
  const turns = conv.data?.turns ?? [];
  const running = turns.at(-1)?.state === "running";

  // the running turn is followed as it comes
  const following = useRef<string | null>(null);
  useEffect(() => {
    if (!id || !running || following.current === id) return;
    following.current = id;
    const ctl = new AbortController();
    followTurn(id, (d) => queries.setQueryData<Conversation>(["conversation", id], (c) => (c ? apply(c, d) : c)), ctl.signal)
      .catch(() => {})
      .finally(() => {
        if (following.current === id) following.current = null;
        if (!ctl.signal.aborted) void queries.invalidateQueries({ queryKey: ["conversation", id] });
      });
    return () => {
      ctl.abort();
      following.current = null;
    };
  }, [id, running, queries]);

  const end = useRef<HTMLDivElement>(null);
  const lastText = turns.at(-1)?.parts.reduce((n, p) => n + (p.text?.length ?? 0) + (p.done ? 1 : 0), 0);
  useEffect(() => {
    // in a block: scrollIntoView answers with a promise in newer browsers
    void end.current?.scrollIntoView?.({ block: "end" });
  }, [turns.length, lastText]);

  const send = useMutation({
    mutationFn: async (text: string) => {
      let cid = id;
      if (!cid) {
        const c = await api.startConversation(agent || agents.data?.agents[0]?.id || "", about.repo ?? "");
        queries.setQueryData(["conversation", c.id], c);
        cid = c.id;
        setID(cid);
      }
      const t = await api.sendPrompt(cid, text, about);
      queries.setQueryData<Conversation>(["conversation", cid], (c) => (c ? { ...c, turns: [...c.turns, t] } : c));
      return t;
    },
    onSuccess: () => setPrompt(""),
    onSettled: () => queries.invalidateQueries({ queryKey: ["conversations"] }),
  });
  const submit = (text = prompt) => {
    if (text.trim() && !running && !send.isPending) send.mutate(text.trim());
  };
  const keyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.nativeEvent.isComposing) {
      e.preventDefault();
      submit();
    }
  };
  const stop = useMutation({ mutationFn: () => api.stopConversation(id!) });
  const fresh = () => {
    setID(null);
    setHistory(false);
    send.reset();
  };
  const list = agents.data?.agents ?? [];
  const named = (a: string) => list.find((x) => x.id === a)?.name ?? a;

  return (
    <aside className="ai" aria-label="Ask AI">
      <div className="ai-head">
        <button className="btn-octicon ai-back" type="button" onClick={onClose} aria-label="Back">
          <ArrowLeftIcon />
        </button>
        <strong className="mr-auto">Ask AI</strong>
        {conv.data && turns.length > 0 ? (
          <span className="f6 color-fg-muted">{named(conv.data.agent)}</span>
        ) : (
          list.length > 0 && (
            <select className="form-select select-sm" aria-label="AI" value={agent || list[0].id} onChange={(e) => setAgent(e.target.value)}>
              {list.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          )
        )}
        <button className="btn-octicon" type="button" onClick={() => setHistory((h) => !h)} aria-label="Conversations" aria-pressed={history}>
          <HistoryIcon />
        </button>
        <button className="btn-octicon" type="button" onClick={fresh} aria-label="New conversation">
          <PlusIcon />
        </button>
        <button className="btn-octicon ai-close" type="button" onClick={onClose} aria-label="Close">
          <XIcon />
        </button>
      </div>
      {history ? (
        <History
          current={id}
          onOpen={(c) => {
            setID(c);
            setHistory(false);
          }}
          onDeleted={(c) => c === id && setID(null)}
        />
      ) : (
        <div className="ai-body">
          {agents.isSuccess && list.length === 0 && (
            <div className="flash flash-warn">
              No AI CLI was found on PATH. Install and log in to Claude Code (<code>claude</code>) or Copilot CLI (<code>copilot</code>), then start gh-site again.
            </div>
          )}
          {conv.data?.repo && <p className="f6 color-fg-muted mt-0">About {conv.data.repo}</p>}
          {turns.map((t) => (
            <TurnView key={t.seq} turn={t} conversation={id ?? ""} />
          ))}
          {turns.length === 0 && list.length > 0 && (
            <div className="ai-suggest">
              {suggestions(about).map((s) => (
                <button key={s} className="btn btn-sm" type="button" onClick={() => submit(s)} disabled={send.isPending}>
                  {s}
                </button>
              ))}
            </div>
          )}
          {send.isError && <div className="flash flash-error mt-2">{send.error.message}</div>}
          <div ref={end} />
        </div>
      )}
      <div className="ai-foot">
        {chips.length > 0 && (
          <div className="ai-chips">
            {chips.map((c) => {
              const off = dropped.has(c.key);
              return (
                <button
                  key={c.key}
                  type="button"
                  className={`ai-chip${off ? " ai-chip-off" : ""}`}
                  aria-pressed={!off}
                  aria-label={`${off ? "Tell" : "Do not tell"} the AI about ${c.label}`}
                  onClick={() =>
                    setDropped((s) => {
                      const n = new Set(s);
                      if (off) n.delete(c.key);
                      else n.add(c.key);
                      return n;
                    })
                  }
                >
                  <span className="ai-chip-label">{c.label}</span>
                  {off ? <PlusIcon size={12} /> : <XIcon size={12} />}
                </button>
              );
            })}
          </div>
        )}
        <textarea
          className="form-control ai-input"
          rows={2}
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          onKeyDown={keyDown}
          placeholder="Ask about issues and pull requests"
          aria-label="Prompt"
          disabled={list.length === 0}
        />
        <div className="ai-acts">
          <span className="f6 color-fg-muted mr-auto">Reads GitHub; changes nothing</span>
          {running ? (
            <button className="btn btn-sm" type="button" onClick={() => stop.mutate()} disabled={stop.isPending}>
              Stop
            </button>
          ) : (
            <button className="btn btn-sm btn-primary" type="button" onClick={() => submit()} disabled={!prompt.trim() || send.isPending || list.length === 0}>
              Send
            </button>
          )}
        </div>
      </div>
    </aside>
  );
}

function History({ current, onOpen, onDeleted }: { current: string | null; onOpen: (id: string) => void; onDeleted: (id: string) => void }) {
  const queries = useQueryClient();
  const list = useQuery({ queryKey: ["conversations"], queryFn: api.conversations });
  const del = useMutation({
    mutationFn: (id: string) => api.deleteConversation(id),
    onSuccess: (_, id) => onDeleted(id),
    onSettled: () => queries.invalidateQueries({ queryKey: ["conversations"] }),
  });
  const cs = list.data?.conversations ?? [];
  return (
    <div className="ai-body">
      {list.isError && <div className="flash flash-error">{list.error.message}</div>}
      {list.isSuccess && cs.length === 0 && <p className="color-fg-muted">No conversations yet.</p>}
      <ul className="ai-history">
        {cs.map((c) => (
          <li key={c.id} className={c.id === current ? "on" : ""}>
            <button type="button" className="ai-history-open" onClick={() => onOpen(c.id)}>
              <span className="ai-history-title">{c.title}</span>
              <span className="f6 color-fg-muted">
                {c.repo ? `${c.repo} · ` : ""}
                {ago(c.updatedAt)}
              </span>
            </button>
            <button className="btn-octicon" type="button" aria-label={`Delete ${c.title}`} onClick={() => del.mutate(c.id)} disabled={del.isPending}>
              <TrashIcon />
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

function TurnView({ turn, conversation }: { turn: Turn; conversation: string }) {
  const running = turn.state === "running";
  return (
    <div className="ai-turn">
      <div className="ai-prompt">
        {turn.context && turn.context.length > 0 && <div className="f6 color-fg-muted">{turn.context.join(" · ")}</div>}
        {turn.prompt}
      </div>
      {turn.notes?.map((n) => (
        <div key={n} className="ai-note f6">
          {n}
        </div>
      ))}
      {turn.parts.map((p, i) =>
        p.kind === "tool" ? (
          <ToolView key={i} part={p} conversation={conversation} />
        ) : p.html && !running ? (
          <Markdown key={i} html={p.html} />
        ) : (
          <div key={i} className="ai-text">
            {p.text}
          </div>
        ),
      )}
      {running && <div className="ai-wait f6 color-fg-muted">Answering…</div>}
      {turn.state === "stopped" && <div className="f6 color-fg-muted">Stopped.</div>}
      {turn.state === "failed" && <div className="flash flash-error f6">The AI failed: {turn.error}</div>}
    </div>
  );
}

// what a tool was asked, in a few words
function asked(p: Part): string {
  try {
    const i = JSON.parse(p.input || "{}") as Record<string, unknown>;
    if (typeof i.query === "string") return i.query;
    if (typeof i.repo === "string" && typeof i.number === "number") return `${i.repo}#${i.number}${typeof i.path === "string" ? ` ${i.path}` : ""}`;
    if (typeof i.op === "string") return i.op;
  } catch {
    // not JSON
  }
  return "";
}

type Found = { repo: string; number: number; pr: boolean; title: string; state?: string };

// found are the issues and pull requests a tool answered with.
function found(p: Part): Found[] {
  if (!p.done || p.isError || !p.result) return [];
  try {
    const r = JSON.parse(p.result) as { items?: Found[] } & Partial<Found>;
    if (p.tool === "search_items" && Array.isArray(r.items)) return r.items.filter((i) => i.repo && i.number);
    if (p.tool === "get_item" && r.repo && r.number) return [{ repo: r.repo, number: r.number, pr: !!r.pr, title: r.title ?? "", state: r.state }];
  } catch {
    // cut, or not JSON
  }
  return [];
}

function ToolView({ part, conversation }: { part: Part; conversation: string }) {
  const [all, setAll] = useState(false);
  const proposal = proposed(part);
  if (proposal) return <ProposalCard part={part} proposal={proposal} conversation={conversation} />;
  const items = found(part);
  const shown = all ? items : items.slice(0, 5);
  return (
    <div className="ai-tool">
      <div className="ai-tool-line f6 color-fg-muted">
        <ToolsIcon size={12} /> <code>{part.tool}</code> <span className="ai-tool-asked">{asked(part)}</span>{" "}
        {part.done ? part.isError ? <span className="color-fg-danger">failed</span> : <CheckIcon size={12} /> : <span>…</span>}
      </div>
      {shown.length > 0 && (
        <ul className="ai-cards">
          {shown.map((it) => (
            <li key={`${it.repo}#${it.number}`} className="ai-card">
              <ItemLink item={it}>{it.title || `${it.repo}#${it.number}`}</ItemLink>
              <span className="f6 color-fg-muted">
                {" "}
                {it.repo}#{it.number}
                {it.state ? ` · ${it.state.toLowerCase()}` : ""}
              </span>
            </li>
          ))}
          {items.length > shown.length && (
            <li>
              <button className="btn-link f6" type="button" onClick={() => setAll(true)}>
                {items.length - shown.length} more
              </button>
            </li>
          )}
        </ul>
      )}
    </div>
  );
}

// Proposed is what propose_actions kept, as gh-site answered the AI.
type Proposed = {
  op: string;
  label?: string;
  body?: string;
  project?: string;
  field?: string;
  option?: string;
  summary?: string;
  items: { repo: string; number: number; id: string; pr: boolean; title: string; head_ref_oid?: string }[];
};

// proposed is the proposal a propose_actions call made, if it made one.
function proposed(p: Part): Proposed | null {
  if (p.tool !== "propose_actions" || !p.done || p.isError || !p.result) return null;
  try {
    const r = JSON.parse(p.result) as { proposal?: Proposed };
    if (r.proposal && typeof r.proposal.op === "string" && Array.isArray(r.proposal.items) && r.proposal.items.length > 0) return r.proposal;
  } catch {
    // cut, or not JSON
  }
  return null;
}

// ProposalCard is a change the AI proposed: nothing of it is made until
// the user reviews it, may leave items out or change what it writes, and
// runs it as a bulk job; or dismisses it.
function ProposalCard({ part, proposal: p, conversation }: { part: Part; proposal: Proposed; conversation: string }) {
  const queries = useQueryClient();
  const [open, setOpen] = useState(false);
  // ran is the job started here: followed even when keeping it failed
  const [ran, setRan] = useState<string>();
  const decide = useMutation({
    mutationFn: (job?: string) => api.decideProposal(conversation, part.toolId!, job),
    onSettled: () => queries.invalidateQueries({ queryKey: ["conversation", conversation] }),
  });
  const job = part.job || ran;
  const dismissed = part.dismissed || (decide.variables === undefined && (decide.isPending || decide.isSuccess));
  const label = opLabels[p.op] ?? p.op;
  return (
    <section className={`ai-proposal${dismissed && !job ? " is-dismissed" : ""}`} aria-label={`Proposal: ${label} ${p.items.length}`}>
      <div className="ai-proposal-head">
        <strong>
          {label} · {p.items.length}
        </strong>
        {p.label && <span className="f6 color-fg-muted">label {p.label}</span>}
        <span className="f6 color-fg-muted ml-auto">Proposed</span>
      </div>
      {p.summary && <p className="ai-proposal-summary f6">{p.summary}</p>}
      {p.body && <pre className="ai-proposal-body">{p.body}</pre>}
      <ul className="ai-cards">
        {p.items.map((it) => (
          <li key={`${it.repo}#${it.number}`} className="ai-card">
            <ItemLink item={it}>{it.title || `${it.repo}#${it.number}`}</ItemLink>
            <span className="f6 color-fg-muted">
              {" "}
              {it.repo}#{it.number}
            </span>
          </li>
        ))}
      </ul>
      {decide.isError && <div className="flash flash-error f6">Could not keep it: {decide.error.message}</div>}
      <div className="ai-proposal-acts">
        {job ? (
          <button className="btn btn-sm" type="button" onClick={() => setOpen(true)}>
            See how it went
          </button>
        ) : dismissed ? (
          <span className="f6 color-fg-muted">Dismissed</span>
        ) : (
          <>
            <button className="btn btn-sm" type="button" disabled={decide.isPending} onClick={() => decide.mutate(undefined)}>
              Dismiss
            </button>
            <button className="btn btn-sm btn-primary" type="button" onClick={() => setOpen(true)}>
              Review and run…
            </button>
          </>
        )}
      </div>
      {open && (
        <BulkDialog
          op={p.op}
          job={job}
          items={p.items.map((it) => ({ repo: it.repo, number: it.number, id: it.id, pr: it.pr, head: it.head_ref_oid || undefined, steps: [] }))}
          args={{ label: p.label, body: p.body, project: p.project, field: p.field, option: p.option }}
          titles={new Map(p.items.map((it) => [`${it.repo}#${it.number}`, it.title]))}
          onJob={(id) => {
            setRan(id);
            decide.mutate(id);
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </section>
  );
}
