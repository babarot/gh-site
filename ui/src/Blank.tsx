// Blank is what a page says when it has nothing to show, or no such thing.
export function Blank({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="blankslate">
      <h3 className="blankslate-heading">{title}</h3>
      <p>{children}</p>
    </div>
  );
}
