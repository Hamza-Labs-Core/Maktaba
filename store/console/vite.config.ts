import { resolve } from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { brandPlugin } from "../brand/build";

// The developer console, /link and the account pages (index.html), and the review and
// store-admin pages (admin.html: their own bundle, which store-web sends only after the role
// check), served by store-web as static assets. brandPlugin() publishes /brand/ (maktaba.tv's
// tokens, fonts and shell, brand/build.ts) beside them: both pages and the Worker's listing
// pages load it.
export default defineConfig({
  root: __dirname,
  plugins: [react(), brandPlugin()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    rollupOptions: { input: { index: resolve(__dirname, "index.html"), admin: resolve(__dirname, "admin.html") } },
  },
});
