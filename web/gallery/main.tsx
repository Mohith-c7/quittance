import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";

import { followTheme } from "../src/theme";
import { KeyboardProvider } from "../src/ui/keyboard";
import { MessagesProvider } from "../src/ui/Messages";
import { Gallery } from "./Gallery";
import "./gallery.css";

const root = document.getElementById("root");
if (root === null) throw new Error("index.html has no #root element");

followTheme();

createRoot(root).render(
  <StrictMode>
    <BrowserRouter>
      <KeyboardProvider>
        <MessagesProvider>
          <Gallery />
        </MessagesProvider>
      </KeyboardProvider>
    </BrowserRouter>
  </StrictMode>,
);
