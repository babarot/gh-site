import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./api";

// TrustSelect is how much the user trusts an AI's CLI with the repository:
// a conversation about it can run at most at that level. Only the user
// sets it, here; an AI cannot.
export function TrustSelect({ repo }: { repo: string }) {
  const queries = useQueryClient();
  const agents = useQuery({ queryKey: ["agents"], queryFn: api.agents, staleTime: Infinity });
  const levels = useQuery({ queryKey: ["trusted", repo], queryFn: () => api.repoLevels(repo) });
  const set = useMutation({
    mutationFn: (level: string) => api.setTrust(repo, level),
    onSettled: () => queries.invalidateQueries({ queryKey: ["trusted"] }),
  });
  // no CLI that runs past restricted: nothing to trust it with
  if (!agents.data?.agents.some((a) => a.levels.length > 1) || !levels.data) return null;
  const value = set.isPending ? set.variables : levels.data.trusted || "restricted";
  return (
    <label className="trust-select f6" title={levels.data.clone ? undefined : `There is no clone of ${repo}: a conversation about it stays restricted`}>
      AI
      <select
        className="form-select select-sm"
        aria-label={`What the AI may do with ${repo}`}
        value={value}
        disabled={set.isPending}
        onChange={(e) => set.mutate(e.target.value)}
      >
        <option value="restricted">Read GitHub only</option>
        <option value="read">Trusted: read the clone</option>
        <option value="terminal">Trusted: as in a terminal</option>
      </select>
      {set.isError && <span className="color-fg-danger">{set.error.message}</span>}
    </label>
  );
}
