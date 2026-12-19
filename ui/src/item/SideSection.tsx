import { GearIcon } from "@primer/octicons-react";

// SideSection is a section of the sidebar beside an issue or pull request,
// with a button to change it when it can be changed.
export function SideSection(props: { title: string; onEdit?: () => void; editing?: boolean; children: React.ReactNode }) {
  const { title, onEdit, editing, children } = props;
  return (
    <section className="side-box">
      <h3 className="side-box-title">
        <span className="flex-auto">{title}</span>
        {onEdit && (
          <button type="button" className="btn-octicon" aria-label={`Edit ${title.toLowerCase()}`} aria-expanded={editing} onClick={onEdit}>
            <GearIcon size={14} />
          </button>
        )}
      </h3>
      {children}
    </section>
  );
}
