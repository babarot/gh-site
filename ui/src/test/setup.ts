import { afterEach } from "vitest";
import { cleanup, configure } from "@testing-library/react";

// findBy and waitFor wait up to five seconds, not one: the test files run
// side by side, with the Go tests beside them, and a page drawn on a busy
// machine can take more than a second to show what it is waiting for.
configure({ asyncUtilTimeout: 5000 });

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
