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
