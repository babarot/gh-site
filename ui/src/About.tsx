import { XIcon } from "@primer/octicons-react";
import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { api } from "./api";
import { LogoMark } from "./Logo";

// AboutPane says which gh-site runs and which files it uses. There are no
// settings to change here: the config file is the user's, often kept in
// dotfiles, and gh-site only reads it.
export function AboutPane({ onClose }: { onClose: () => void }) {
  const about = useQuery({ queryKey: ["about"], queryFn: api.about });
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  const a = about.data;
  return (
    <div className="dialog-back" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dialog" role="dialog" aria-label="About gh-site">
        <div className="dialog-head">
          <h2 className="f4">About gh-site</h2>
          <button className="btn-octicon" type="button" aria-label="Close" onClick={onClose}>
            <XIcon />
          </button>
        </div>
        <div className="dialog-body">
          <div className="about-mark">
            <LogoMark size={64} />
            <span className="f3 text-semibold">gh-site</span>
          </div>
          {about.error && (
            <div className="flash flash-error" role="alert">
              {about.error.message}
            </div>
          )}
          {a && (
            <>
              <dl className="about-list">
                <dt>Version</dt>
                <dd>
                  <code>{a.version}</code>
                </dd>
                <dt>Started</dt>
                <dd>{new Date(a.started).toLocaleString()}</dd>
                <dt>Log</dt>
                <dd>
                  <code>{a.log}</code>
                </dd>
                <dt>State</dt>
                <dd>
                  <code>{a.state}</code>
                </dd>
                <dt>Cache</dt>
                <dd>
                  <code>{a.cache}</code>
                </dd>
              </dl>
              <h3 className="f5 mt-3 mb-1">Config</h3>
              <p className="color-fg-muted f6 mb-2">
                <code>{a.config.path}</code>
                {a.config.found
                  ? " as read when gh-site started. gh-site never writes it; a change takes effect when gh-site starts again."
                  : " does not exist, so the defaults are used. gh-site reads it when it starts, and never writes it."}
              </p>
              {a.config.found && <pre className="about-config">{a.config.text || "(empty)"}</pre>}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
