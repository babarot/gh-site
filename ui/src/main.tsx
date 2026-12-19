import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { App } from "./App";
import "./primer";
import "./tokens.css";
import "./styles.css";

// A look to try, from tokens.css, as the browser keeps it: there is nothing
// in the pages to choose one, as it is for trying the tokens, not for use.
const look = localStorage.getItem("gh-site.look");
if (look) document.documentElement.dataset.look = look;

// The server holds what was read from GitHub and says when it changes, so
// what the page fetched stays as it is until an event says otherwise.
const queries = new QueryClient({
  defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false, staleTime: Infinity } },
});

createRoot(document.getElementById("app")!).render(
  <StrictMode>
    <QueryClientProvider client={queries}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
);
