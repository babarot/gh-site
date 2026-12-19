import { PencilIcon } from "@primer/octicons-react";
import { useState } from "react";
import type { Issue } from "../gen/server";
import { useWrites } from "./writes";

// Title is the issue's title, edited in place.
export function Title({ item: it, canUpdate }: { item: Issue["item"]; canUpdate: boolean }) {
  const { run } = useWrites();
  const [editing, setEditing] = useState(false);
  const [title, setTitle] = useState(it.title);
  const save = async () => {
    const t = title.trim();
    if (!t || t === it.title) return setEditing(false);
    if (await run({ op: "title", title: t })) setEditing(false);
  };
  if (editing)
    return (
      <form
        className="issue-title-edit"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <input className="form-control flex-auto" aria-label="Title" value={title} autoFocus onChange={(e) => setTitle(e.target.value)} />
        <button className="btn btn-sm btn-primary" type="submit" disabled={!title.trim()}>
          Save
        </button>
        <button className="btn btn-sm" type="button" onClick={() => setEditing(false)}>
          Cancel
        </button>
      </form>
    );
  return (
    <h1 className="issue-title">
      {it.title} <span className="color-fg-muted text-normal">#{it.number}</span>
      {canUpdate && (
        <button
          type="button"
          className="btn-octicon ml-1 v-align-middle"
          aria-label="Edit title"
          onClick={() => {
            setTitle(it.title);
            setEditing(true);
          }}
        >
          <PencilIcon />
        </button>
      )}
    </h1>
  );
}
