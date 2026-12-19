import { useQuery } from "@tanstack/react-query";
import { api } from "./api";

// useProposals are what an AI outside gh-site proposed through gh site mcp.
export function useProposals() {
  return useQuery({ queryKey: ["proposals"], queryFn: api.proposals, staleTime: 30_000 });
}
