import { useNavigate } from "react-router";

// Markdown shows HTML the server made safe (GitHub's bodyHTML through its
// allow list). Links into gh-site open without reloading the page.
export function Markdown({ html }: { html: string }) {
  const navigate = useNavigate();
  if (!html.trim()) return <p className="color-fg-muted f6 mb-0">No description provided.</p>;
  return (
    <div
      className="markdown-body"
      onClick={(e) => {
        const a = (e.target as HTMLElement).closest("a");
        const href = a?.getAttribute("href");
        if (!a || !href?.startsWith("/github.com/") || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        navigate(href);
      }}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}
