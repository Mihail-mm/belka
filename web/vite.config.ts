import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The Go server serves the build at /app/ and the API at /api/; in development
// Vite proxies the API to a locally running backend.
export default defineConfig({
  base: "/app/",
  plugins: [react()],
  server: { proxy: { "/api": "http://localhost:8080" } },
});
