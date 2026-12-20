/// <reference types="vitest/config" />
import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, type Plugin } from "vite"

// The mock Fair Play server owns /api. Go handles the OAuth callback in React.
const backend = process.env.FAIR_PLAY_BACKEND ?? "http://127.0.0.1:8790"

/**
 * Bundle Sonner and Vaul styles instead of injecting <style> elements, so
 * the existing Content Security Policy stays intact. The document already
 * uses overflow:hidden, so Radix does not need a scrollbar-gap stylesheet.
 */
function bundledLibraryStyles(): Plugin {
  return {
    name: "fair-play:bundled-library-styles",
    enforce: "pre",
    transform(code, id) {
      if (/node_modules[\\/]vaul[\\/]style\.css$/.test(id)) {
        // Upstream 1.1.2 has a stray colon on this selector.
        return { code: code.replace("[data-vaul-handle-hitarea]: {", "[data-vaul-handle-hitarea] {"), map: null }
      }
      if (/node_modules[\\/]react-remove-scroll-bar[\\/]dist[\\/]es2015[\\/]component\.js$/.test(id)) {
        // Fair Play already locks the document in its bundled CSS. Keep Radix’s
        // scroll containment, but omit the redundant injected scrollbar stylesheet.
        const patched = code.replace(/return React\.createElement\(Style, \{ styles: getStyles\([^\n]+/, "return null;")
        if (patched === code) this.error("react-remove-scroll-bar changed; check the CSP workaround")
        return { code: patched, map: null }
      }
      if (!/node_modules[\\/](?:sonner|vaul)[\\/]dist[\\/]index\.m?js$/.test(id)) return null
      const patched = code.replace("function __insertCSS(code) {", "function __insertCSS(code) { return;")
      if (patched === code) this.error("Library changed: __insertCSS not found; check the CSP workaround in vite.config.ts")
      return { code: patched, map: null }
    },
  }
}

export default defineConfig({
  plugins: [bundledLibraryStyles(), react(), tailwindcss()],
  resolve: {
    alias: {
      "@": resolve(import.meta.dirname, "./src"),
      "vaul-styles.css": resolve(import.meta.dirname, "node_modules/vaul/style.css"),
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": { target: backend, changeOrigin: false },
      "/_/": { target: backend, changeOrigin: false },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsDir: "assets",
    sourcemap: false,
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    css: false,
    restoreMocks: true,
  },
})
