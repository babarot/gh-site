// repoPath is the page of a repository in gh-site: its pull requests, or the
// tab given.
export function repoPath(repo: string, tab?: "issues" | "pulls"): string {
  return `/github.com/${repo}${tab ? `/${tab}` : ""}`;
}
