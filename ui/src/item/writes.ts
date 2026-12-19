import { createContext, useContext } from "react";
import type { IssueWrite, PullWrite } from "../gen/server";

// A change asked of the issue or pull request: what IssueWrite holds
// besides the issue, and what only a pull request's write has.
export type Change = Omit<IssueWrite, "repo" | "number" | "id"> & Omit<Partial<PullWrite>, "repo" | "number" | "id">;

// Written is what a write answers with: what of it was not made.
export type Written = { warning?: string; unmade?: string[] };

export type Writes = {
  // run makes a change, draws the issue as GitHub answered, and gives it
  // back; null when nothing of it was made.
  run: (c: Change) => Promise<Written | null>;
  busy: boolean;
};

export const WritesContext = createContext<Writes>({ run: async () => null, busy: false });

export function useWrites() {
  return useContext(WritesContext);
}
