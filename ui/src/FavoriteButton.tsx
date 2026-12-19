import { PinIcon, PlusIcon } from "@primer/octicons-react";
import type { useFavorites } from "./favorites";

// FavoriteButton puts a repository on Home, or takes it off.
export function FavoriteButton({ repo, favs }: { repo: string; favs: ReturnType<typeof useFavorites> }) {
  const on = favs.has(repo);
  return (
    <button className="btn btn-sm" type="button" disabled={!favs.loaded || favs.busy} onClick={() => favs.toggle(repo)} aria-pressed={on}>
      {on ? (
        <>
          <PinIcon size={14} /> On Home
        </>
      ) : (
        <>
          <PlusIcon size={14} /> Add to Home
        </>
      )}
    </button>
  );
}
