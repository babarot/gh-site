import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "./api";
import { Markdown } from "./Markdown";

// Editor is where Markdown is written, with a preview drawn by GitHub as it
// would show it in repo. Cmd or Ctrl+Enter submits.
export function Editor(props: {
  repo: string;
  value: string;
  onChange: (v: string) => void;
  onSubmit?: () => void;
  label: string;
  placeholder?: string;
  autoFocus?: boolean;
  rows?: number;
  // readOnly holds the text as it is while it is sent
  readOnly?: boolean;
}) {
  const { repo, value, onChange, onSubmit, label, placeholder, autoFocus, rows = 6, readOnly } = props;
  const [tab, setTab] = useState<"write" | "preview">("write");
  const preview = useQuery({
    queryKey: ["markdown", repo, value],
    queryFn: () => api.markdown(repo, value),
    enabled: tab === "preview" && value.trim() !== "",
    staleTime: Infinity,
  });
  return (
    <div className="editor">
      <div className="editor-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === "write"} className="editor-tab" onClick={() => setTab("write")}>
          Write
        </button>
        <button type="button" role="tab" aria-selected={tab === "preview"} className="editor-tab" onClick={() => setTab("preview")}>
          Preview
        </button>
      </div>
      {tab === "write" ? (
        <textarea
          className="form-control editor-text"
          aria-label={label}
          placeholder={placeholder ?? "Leave a comment"}
          value={value}
          rows={rows}
          autoFocus={autoFocus}
          readOnly={readOnly}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && onSubmit && !readOnly) {
              e.preventDefault();
              onSubmit();
            }
          }}
        />
      ) : (
        <div className="editor-preview">
          {!value.trim() ? (
            <p className="color-fg-muted f6 mb-0">Nothing to preview</p>
          ) : preview.isPending ? (
            <p className="color-fg-muted f6 mb-0">Loading preview…</p>
          ) : preview.isError ? (
            <p className="color-fg-danger f6 mb-0">Could not preview: {preview.error.message}</p>
          ) : (
            <Markdown html={preview.data.html} />
          )}
        </div>
      )}
    </div>
  );
}
