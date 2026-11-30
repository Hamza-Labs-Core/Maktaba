// Entry point for the Maktaba Cloud web app (web/cloud/).
import React from "react";
import ReactDOM from "react-dom/client";
// maktaba.tv's faces and site tokens, from the website's own files (web/packages/website/design):
// Maktaba Text and Maktaba Display, subset and self-hosted. The site's tokens come before the
// app's, so the design system's components keep following <html data-theme>.
import "../../packages/website/design/fonts.css";
import "../../packages/website/design/site-tokens.css";
import "../../src/styles/tokens.css";
import "./cloud.css";
import { applyResolvedTheme, readMode, watchSystemTheme } from "../../src/lib/theme";
import { App } from "./App";

// the same light / dark choice as the home app (stored mode, else the OS)
applyResolvedTheme(readMode());
watchSystemTheme();

const rootEl = document.getElementById("root");
if (!rootEl) throw new Error("main: #root element missing from index.html");

ReactDOM.createRoot(rootEl).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
