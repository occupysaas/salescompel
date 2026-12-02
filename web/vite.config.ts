import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
export default defineConfig({
  plugins: [vue()],
  server: {
    proxy: {
      "/services": "http://127.0.0.1:8080",
      "/candidate/session": "http://127.0.0.1:8080",
    },
  },
});
