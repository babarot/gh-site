import { KebabHorizontalIcon, LinkIcon, PencilIcon, QuoteIcon, SmileyIcon, TrashIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../api";
import { Avatar } from "../Avatar";
import { addToDraft, dropDraft, readDraft, useDraft } from "../drafts";
import { Editor } from "../Editor";
import type { Reaction } from "../gen/server";
import { Markdown } from "../Markdown";
import { Popover } from "../Popover";
import { ago } from "../time";
import { useSending } from "../useSending";
import { useWrites } from "./writes";
import { Person } from "../GitHub";

// Comment is the issue's body, or a comment: edited in place, deleted with
// a second click, and reacted to.
export function Comment(props: {
  repo: string;
  id: string;
  body?: boolean;
  actor: string;
  // avatarUrl is the actor's picture when the actor is a bot
  avatarUrl?: string;
  at: string;
  html: string;
  association?: string;
  // author is the issue's or pull request's: a comment by them says so
  author?: string;
  // quoteTo is the draft a quote of the comment goes to
  quoteTo?: string;
  edited?: boolean;
  canEdit?: boolean;
  canDelete?: boolean;
  reactions?: Reaction[];
  canReact?: boolean;
}) {
  const { repo, id, body, actor, avatarUrl, at, html, association, author, quoteTo, edited, canEdit, canDelete, reactions = [], canReact } = props;
  const { run } = useWrites();
  const draftKey = `edit:${id}`;
  const [editing, setEditing] = useState(() => readDraft(draftKey) !== null);
  const [deleting, setDeleting] = useState(false);
  const [menu, setMenu] = useState(false);
  const [copied, setCopied] = useState(false);
  const role = roleOf(actor, author, association);
  const pick = (f: () => void) => () => {
    setMenu(false);
    f();
  };
  const copy = () =>
    void navigator.clipboard?.writeText(location.origin + location.pathname + (body ? "" : `#${id}`)).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  const quote = async () => {
    if (!quoteTo) return;
    let text: string;
    try {
      text = (await api.source(id)).body;
    } catch {
      // what GitHub drew, when the Markdown cannot be read
      text = new DOMParser().parseFromString(html, "text/html").body.textContent ?? "";
    }
    addToDraft(quoteTo, text.trim().replace(/^/gm, "> ") + "\n\n");
    const box = document.querySelector<HTMLTextAreaElement>(".comment-box textarea");
    box?.scrollIntoView({ block: "center" });
    box?.focus();
  };
  return (
    <div className="tl-comment" id={body ? undefined : id}>
      <div className="tl-comment-head">
        <Avatar login={actor} src={avatarUrl} />
        <Person login={actor} bot={!!avatarUrl} />
        {(actor.endsWith("[bot]") || !!avatarUrl) && <span className="lbl">Bot</span>}
        <span className="color-fg-muted">commented {ago(at)}</span>
        {edited && <span className="color-fg-muted">· edited</span>}
        <span className="flex-auto" />
        {copied && <span className="color-fg-muted f6">Copied</span>}
        {role && <span className="lbl">{role}</span>}
        <span className="side-anchor">
          <button type="button" className="btn-octicon" aria-label="Comment actions" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
            <KebabHorizontalIcon size={16} />
          </button>
          {menu && (
            <Popover title="Comment" onClose={() => setMenu(false)}>
              <button type="button" className="picker-item" onClick={pick(copy)}>
                <LinkIcon size={14} /> Copy link
              </button>
              {quoteTo && (
                <button type="button" className="picker-item" onClick={pick(() => void quote())}>
                  <QuoteIcon size={14} /> Quote reply
                </button>
              )}
              {canEdit && !editing && (
                <button type="button" className="picker-item" onClick={pick(() => setEditing(true))}>
                  <PencilIcon size={14} /> {body ? "Edit the description" : "Edit comment"}
                </button>
              )}
              {canDelete && !body && (
                <button type="button" className="picker-item color-fg-danger" onClick={pick(() => setDeleting(true))}>
                  <TrashIcon size={14} /> Delete comment
                </button>
              )}
            </Popover>
          )}
        </span>
      </div>
      {deleting && (
        <div className="flash flash-warn tl-confirm">
          <span className="flex-auto">Delete this comment?</span>
          <button
            type="button"
            className="btn btn-sm btn-danger"
            onClick={() => void run({ op: "deleteComment", target: id }).then((ok) => ok || setDeleting(false))}
          >
            Delete
          </button>
          <button type="button" className="btn btn-sm" onClick={() => setDeleting(false)}>
            Cancel
          </button>
        </div>
      )}
      <div className="tl-comment-body">
        {editing ? (
          <EditBody repo={repo} id={id} draftKey={draftKey} body={body} onDone={() => setEditing(false)} />
        ) : (
          <Markdown html={html} />
        )}
        {(reactions.length > 0 || canReact) && !editing && <Reactions subject={id} reactions={reactions} canReact={!!canReact} />}
      </div>
    </div>
  );
}

// roleOf is what a comment's author is to the thread: its author, or what
// GitHub says they are to the repository.
function roleOf(actor: string, author?: string, association?: string): string {
  if (author && actor === author) return "Author";
  switch (association) {
    case "OWNER":
      return "Owner";
    case "MEMBER":
      return "Member";
    case "COLLABORATOR":
      return "Collaborator";
    case "CONTRIBUTOR":
    case "FIRST_TIME_CONTRIBUTOR":
      return "Contributor";
  }
  return "";
}

// EditBody edits the Markdown of the issue's body or a comment, read from
// GitHub when no draft is kept.
function EditBody(props: { repo: string; id: string; draftKey: string; body?: boolean; onDone: () => void }) {
  const { repo, id, draftKey, body, onDone } = props;
  const { run, busy } = useWrites();
  const kept = readDraft(draftKey);
  const source = useQuery({ queryKey: ["source", id], queryFn: () => api.source(id), enabled: kept === null, staleTime: 0, gcTime: 0 });
  if (kept === null && source.isPending) return <p className="color-fg-muted f6">Loading…</p>;
  if (kept === null && source.isError) return <p className="color-fg-danger f6">Could not read it: {source.error.message}</p>;
  return <EditForm repo={repo} draftKey={draftKey} initial={source.data?.body ?? ""} busy={busy} onCancel={() => (dropDraft(draftKey), onDone())}
    onSave={async (text) => (await run(body ? { op: "body", body: text } : { op: "editComment", target: id, body: text })) && (dropDraft(draftKey), onDone())} />;
}

function EditForm(props: { repo: string; draftKey: string; initial: string; busy: boolean; onCancel: () => void; onSave: (text: string) => Promise<unknown> }) {
  const { repo, draftKey, initial, busy, onCancel, onSave } = props;
  const [text, setText] = useDraft(draftKey, initial);
  const sending = useSending();
  const save = () => void sending.run(() => onSave(text));
  return (
    <div>
      <Editor repo={repo} value={text} onChange={setText} onSubmit={save} label="Edit" autoFocus rows={10} readOnly={sending.on} />
      <div className="editor-foot">
        <button type="button" className="btn btn-sm" disabled={sending.on} onClick={onCancel}>
          Cancel
        </button>
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on} onClick={save}>
          Update
        </button>
      </div>
    </div>
  );
}

// emoji are the reactions GitHub has, in its order.
const emoji: [string, string][] = [
  ["THUMBS_UP", "👍"],
  ["THUMBS_DOWN", "👎"],
  ["LAUGH", "😄"],
  ["HOORAY", "🎉"],
  ["CONFUSED", "😕"],
  ["HEART", "❤️"],
  ["ROCKET", "🚀"],
  ["EYES", "👀"],
];

function Reactions({ subject, reactions, canReact }: { subject: string; reactions: Reaction[]; canReact: boolean }) {
  const { run } = useWrites();
  const [open, setOpen] = useState(false);
  const mine = (c: string) => reactions.some((r) => r.content === c && r.mine);
  const toggle = (content: string) => void run({ op: "react", target: subject, content, undo: mine(content) });
  return (
    <div className="reactions">
      {reactions.map((r) => (
        <button
          key={r.content}
          type="button"
          className={`reaction${r.mine ? " reaction-mine" : ""}`}
          aria-pressed={r.mine}
          aria-label={`${r.content.toLowerCase().replace("_", " ")}: ${r.count}`}
          disabled={!canReact}
          onClick={() => toggle(r.content)}
        >
          {emoji.find(([c]) => c === r.content)?.[1] ?? r.content} {r.count}
        </button>
      ))}
      {canReact && (
        <span className="reaction-add">
          <button type="button" className="reaction" aria-label="Add a reaction" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            <SmileyIcon size={14} />
          </button>
          {open && (
            <Popover title="Reactions" onClose={() => setOpen(false)}>
              <div className="reaction-palette">
                {emoji.map(([c, e]) => (
                  <button
                    key={c}
                    type="button"
                    className={`reaction${mine(c) ? " reaction-mine" : ""}`}
                    aria-label={c.toLowerCase().replace("_", " ")}
                    aria-pressed={mine(c)}
                    onClick={() => {
                      setOpen(false);
                      toggle(c);
                    }}
                  >
                    {e}
                  </button>
                ))}
              </div>
            </Popover>
          )}
        </span>
      )}
    </div>
  );
}
