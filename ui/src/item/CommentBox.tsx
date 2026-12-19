import { GitPullRequestClosedIcon, IssueClosedIcon, IssueReopenedIcon, SkipIcon, TriangleDownIcon } from "@primer/octicons-react";
import { useState } from "react";
import { useDraft } from "../drafts";
import { Editor } from "../Editor";
import type { Issue } from "../gen/server";
import { IssueFinder } from "../Picker";
import { Popover } from "../Popover";
import { useSending } from "../useSending";
import { type Change, useWrites } from "./writes";

// CommentBox is where a comment is written, and the issue or pull request
// closed or opened again, with the comment or without.
export function CommentBox({ item: it, canClose, canReopen }: { item: Issue["item"]; canClose: boolean; canReopen: boolean }) {
  const pr = it.pr;
  const { run, busy } = useWrites();
  const key = `comment:${it.repo}#${it.number}`;
  const [text, setText, drop] = useDraft(key);
  const [menu, setMenu] = useState(false);
  const [dup, setDup] = useState(false);
  const sending = useSending();
  // the text is held as it is while it is sent, so what is dropped after is
  // what was sent
  const send = (c: Change) =>
    sending.run(async () => {
      const next = await run(text.trim() ? { ...c, body: text } : c);
      // a comment refused while the issue was closed is kept to send again
      if (next && !next.unmade?.includes("comment")) drop();
    });
  const open = it.state === "OPEN";
  const closeAs = (reason: string, label: string, sub: string, Icon: typeof SkipIcon) => (
    <button
      type="button"
      className="picker-item"
      onClick={() => {
        setMenu(false);
        if (reason === "DUPLICATE") setDup(true);
        else void send({ op: "close", reason });
      }}
    >
      <span className="picker-check">
        <Icon size={16} />
      </span>
      <span className="picker-text">
        <span className="text-bold">{label}</span>
        <span className="picker-desc">{sub}</span>
      </span>
    </button>
  );
  return (
    <div className="comment-box">
      <Editor
        repo={it.repo}
        value={text}
        onChange={setText}
        label="Comment"
        readOnly={sending.on}
        onSubmit={() => text.trim() && void send({ op: "comment" })}
      />
      <div className="editor-foot">
        {open && canClose && pr && (
          <button type="button" className="btn btn-sm" disabled={busy || sending.on} onClick={() => void send({ op: "close" })}>
            <GitPullRequestClosedIcon className="color-fg-closed" /> {text.trim() ? "Close with comment" : "Close pull request"}
          </button>
        )}
        {open && canClose && !pr && (
          <span className="close-menu">
            <span className="BtnGroup">
              <button type="button" className="btn btn-sm BtnGroup-item" disabled={busy || sending.on} onClick={() => void send({ op: "close", reason: "COMPLETED" })}>
                <IssueClosedIcon className="color-fg-done" /> {text.trim() ? "Close with comment" : "Close issue"}
              </button>
              <button type="button" className="btn btn-sm BtnGroup-item" aria-label="More ways to close" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
                <TriangleDownIcon />
              </button>
            </span>
            {menu && (
              <Popover title="Close as" onClose={() => setMenu(false)}>
                {closeAs("COMPLETED", "Completed", "Done, closed, fixed, resolved", IssueClosedIcon)}
                {closeAs("NOT_PLANNED", "Not planned", "Won't fix, can't repro, stale", SkipIcon)}
                {closeAs("DUPLICATE", "Duplicate of…", "Choose the issue it duplicates", SkipIcon)}
              </Popover>
            )}
            {dup && (
              <IssueFinder
                repo={it.repo}
                title="Duplicate of"
                not={[it.id]}
                onPick={(r) => void send({ op: "close", reason: "DUPLICATE", duplicate: r.id })}
                onClose={() => setDup(false)}
              />
            )}
          </span>
        )}
        {!open && canReopen && (
          <button type="button" className="btn btn-sm" disabled={busy || sending.on} onClick={() => void send({ op: "reopen" })}>
            <IssueReopenedIcon className="color-fg-open" /> {text.trim() ? "Reopen with comment" : pr ? "Reopen pull request" : "Reopen issue"}
          </button>
        )}
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || sending.on || !text.trim()} onClick={() => void send({ op: "comment" })}>
          Comment
        </button>
      </div>
    </div>
  );
}
