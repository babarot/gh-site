import { useParams, useSearchParams } from "react-router";
import { Blank } from "../Blank";
import type { View } from "../gen/server";
import { useScope } from "../scope";
import { defaultLimit, SearchList } from "../SearchList";

// sectionWords put a view's section before its name in its heading.
const sectionWords: Record<string, string> = { pulls: "PRs · ", issues: "Issues · " };

// ListPage is a view from the sidebar (/views/:id), or a search (/search),
// narrowed to the scope. ?q= puts another query in place of the view's.
export function ListPage({ views, login }: { views: View[]; login?: string }) {
  const { id } = useParams();
  const [params, setParams] = useSearchParams();
  const [scope] = useScope();
  const view = id ? views.find((v) => v.id === id) : undefined;
  if (id && !view) {
    return <Blank title="No such view">There is no view named {id}. The views are in the sidebar.</Blank>;
  }
  const q = params.get("q") ?? view?.query ?? "";
  const limit = view && q === view.query ? view.limit : defaultLimit;
  const title = view && q === view.query ? `${sectionWords[view.section] ?? ""}${view.name}` : "Search";
  return (
    <SearchList
      key={id ?? "search"}
      heading={<h2 className="f3">{title}</h2>}
      q={q}
      scope={scope}
      limit={limit}
      login={login}
      action={view && q === view.query ? view.action : undefined}
      onQuery={(next) => setParams((p) => (next === view?.query ? p.delete("q") : p.set("q", next), p))}
    />
  );
}
