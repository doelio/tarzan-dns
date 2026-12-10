// @ts-check
import { defineConfig } from "astro/config";

export default defineConfig({
  site: "https://tarzandns.eu",
  // The resolver list is imported from the app's own catalog, one level up.
  vite: { server: { fs: { allow: [".."] } } },
});
