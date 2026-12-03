import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

function kittydFontsPlugin() {
  return {
    name: 'kittyd-embedded-fonts',
    async buildStart() {
      await fs.rm(path.join(__dirname, 'dist', 'assets'), { recursive: true, force: true });
    },
    transformIndexHtml: {
      order: 'post',
      handler() {
        return [
          {
            tag: 'link',
            attrs: {
              rel: 'stylesheet',
              href: '/dist/fonts/sarasa-fixed-tc/regular/result.css',
            },
            injectTo: 'head',
          },
          {
            tag: 'link',
            attrs: {
              rel: 'stylesheet',
              href: '/dist/fonts/sarasa-fixed-tc/bold/result.css',
            },
            injectTo: 'head',
          },
        ];
      },
    },
  };
}

export default defineConfig({
  base: '/dist/',
  plugins: [kittydFontsPlugin()],
  build: {
    // Match tsconfig.json (ES2022) so logical assignment (||=) in @xterm/xterm is never downleveled.
    target: 'es2022',
    outDir: 'dist',
    // Preserve pre-split font chunks under dist/fonts/ while kittydFontsPlugin refreshes dist/assets/.
    emptyOutDir: false,
  },
});
