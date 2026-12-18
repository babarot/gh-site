import { render, screen } from "@testing-library/react";
import { App } from "./App";

function answer(status: number, body: unknown) {
  vi.spyOn(globalThis, "fetch").mockResolvedValue(
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }),
  );
}

describe("App", () => {
  it("shows the version once it has a session", async () => {
    answer(200, { version: "1.2.3" });
    render(<App />);
    expect(await screen.findByText("Version 1.2.3")).toBeTruthy();
  });

  it("tells the user to open the URL gh site prints without a session", async () => {
    answer(401, { error: "no session", unauthorized: true });
    render(<App />);
    expect((await screen.findByRole("alert")).textContent).toContain("Open the URL that gh site prints");
  });

  it("says what went wrong otherwise", async () => {
    answer(503, { error: "gh-site is not answering" });
    render(<App />);
    expect((await screen.findByRole("alert")).textContent).toContain("gh-site is not answering");
  });
});
