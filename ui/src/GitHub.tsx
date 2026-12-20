// Links to GitHub, for what gh-site has no page of its own for: people,
// teams, commits and branches. Each opens in a new tab, as the item's own
// GitHub link does.

const host = "https://github.com";

// userURL is login's page: a bot's is its app's. A bot is named with
// "[bot]" in some of what GitHub answers and without it in the rest, where
// bot says it is one.
export function userURL(login: string, bot = false): string {
  if (login.endsWith("[bot]")) return `${host}/apps/${login.slice(0, -"[bot]".length)}`;
  return bot ? `${host}/apps/${login}` : `${host}/${login}`;
}

export function teamURL(org: string, slug: string): string {
  return `${host}/orgs/${org}/teams/${slug}`;
}

export function commitURL(repo: string, oid: string): string {
  return `${host}/${repo}/commit/${oid}`;
}

// branchURL is a branch's files: a name may hold slashes, which stay.
export function branchURL(repo: string, name: string): string {
  return `${host}/${repo}/tree/${name.split("/").map(encodeURIComponent).join("/")}`;
}

// Out is a link that opens on GitHub.
export function Out({ href, className, title, children }: { href: string; className?: string; title?: string; children: React.ReactNode }) {
  return (
    <a href={href} className={className} title={title} target="_blank" rel="noreferrer">
      {children}
    </a>
  );
}

// a login as GitHub makes them; a commit's author GitHub knows no user for
// is named by git's name instead, which may have spaces
const loginLike = /^[A-Za-z0-9][A-Za-z0-9-]*(\[bot\])?$/;

// Person is someone's name, linked to their page; "ghost" for one GitHub
// no longer knows, and a name that is not a login as it is.
export function Person({ login, bot, className = "gh-person" }: { login: string; bot?: boolean; className?: string }) {
  if (!login) return <b>ghost</b>;
  if (!loginLike.test(login)) return <b>{login}</b>;
  return (
    <Out href={userURL(login, bot)} className={className}>
      {login}
    </Out>
  );
}

// Sha is a commit's short ID, linked to the commit.
export function Sha({ href, oid, className = "gh-sha" }: { href: string; oid: string; className?: string }) {
  return (
    <Out href={href} className={className}>
      <code>{oid.slice(0, 7)}</code>
    </Out>
  );
}

// BranchLink is a branch's name, linked to its files.
export function BranchLink({ repo, name, label }: { repo: string; name: string; label?: string }) {
  return (
    <Out href={branchURL(repo, name)} className="branch-link">
      <code className="branch">{label ?? name}</code>
    </Out>
  );
}
