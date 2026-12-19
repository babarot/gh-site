// The query keys more than one file uses: the page that reads an item or a
// list, and what draws it elsewhere or reads it again after a change.

export function issueKey(repo: string, number: number) {
  return ["issue", `${repo}#${number}`] as const;
}

export function pullKey(repo: string, number: number) {
  return ["pull", `${repo}#${number}`] as const;
}

export function listKey(q: string, scope: string, limit: number) {
  return ["list", q, scope, limit] as const;
}
