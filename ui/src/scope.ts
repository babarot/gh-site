import { useCallback } from "react";
import { useSearchParams } from "react-router";

// A scope narrows a list to one owner's repositories: "all", "me", or
// "org:" and an organization's login.
const key = "gh-site:scope";

function stored(): string {
  try {
    return localStorage.getItem(key) || "all";
  } catch {
    return "all";
  }
}

// useScope is the scope of the page: the URL's, else the one last chosen
// on this browser. setScope changes both.
export function useScope(): [string, (s: string) => void] {
  const [params, setParams] = useSearchParams();
  const scope = params.get("scope") || stored();
  const setScope = useCallback(
    (s: string) => {
      try {
        localStorage.setItem(key, s);
      } catch {
        // a browser that keeps nothing keeps the scope in the URL only
      }
      setParams(
        (p) => {
          p.set("scope", s);
          return p;
        },
        { replace: true },
      );
    },
    [setParams],
  );
  return [scope, setScope];
}

export function scopeLabel(scope: string, login?: string): string {
  if (scope === "me") return login ? `@${login}` : "Mine";
  if (scope.startsWith("org:")) return scope.slice(4);
  return "All";
}

// inScope says whether a repository, owner/name, is in the scope. Before
// the login is known, "me" takes every repository.
export function inScope(repo: string, scope: string, login?: string): boolean {
  const owner = repo.split("/")[0].toLowerCase();
  if (scope === "me") return !login || owner === login.toLowerCase();
  if (scope.startsWith("org:")) return owner === scope.slice(4).toLowerCase();
  return true;
}

// withScope is a link to path that keeps the page's scope in the URL.
export function withScope(path: string, params: URLSearchParams): string {
  const scope = params.get("scope");
  return scope ? `${path}?${new URLSearchParams({ scope })}` : path;
}
