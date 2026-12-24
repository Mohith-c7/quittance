import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "./App";
import "./index.css";

const root = document.getElementById("root");
if (root === null) throw new Error("index.html has no #root element");

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Show a failure at once; the page offers to try again.
      retry: false,
      // The server may be on this machine or network, so do not wait for an internet connection.
      networkMode: "always",
    },
  },
});

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <App />
    </QueryClientProvider>
  </StrictMode>,
);
