import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { fontSplit } from 'cn-font-split';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(__dirname, '..');
const sourceDir = process.env.SARASA_FONT_DIR || path.join(frontendDir, '.cache', 'sarasa-fixed-tc');
const outputBase = path.join(frontendDir, 'dist', 'fonts', 'sarasa-fixed-tc');

const variants = [
  {
    name: 'regular',
    file: 'SarasaFixedTC-Regular.ttf',
    weight: '400',
  },
  {
    name: 'bold',
    file: 'SarasaFixedTC-Bold.ttf',
    weight: '700',
  },
];

async function verifyOutputs(dir) {
  const entries = await fs.readdir(dir);
  let woff2Count = 0;
  for (const name of entries) {
    if (name.startsWith('.') || name.startsWith('_')) {
      throw new Error(`Invalid filename for go:embed (starts with '.' or '_'): ${path.join(dir, name)}`);
    }
    if (name.endsWith('.woff2')) {
      woff2Count++;
    }
    if (name.endsWith('.css')) {
      const css = await fs.readFile(path.join(dir, name), 'utf8');
      if (/url\(\s*['"]?https?:/i.test(css)) {
        throw new Error(`Unexpected external font URL found in ${path.join(dir, name)}`);
      }
    }
  }
  if (woff2Count === 0) {
    throw new Error(`No .woff2 chunks generated in ${dir}`);
  }
  return woff2Count;
}

async function main() {
  for (const variant of variants) {
    const inputPath = path.join(sourceDir, variant.file);
    try {
      await fs.access(inputPath);
    } catch {
      throw new Error(
        `Missing source font ${inputPath}. Download SarasaFixedTC-TTF from https://github.com/be5invis/Sarasa-Gothic/releases and set SARASA_FONT_DIR.`
      );
    }

    const outDir = path.join(outputBase, variant.name);
    await fs.rm(outDir, { recursive: true, force: true });
    await fs.mkdir(outDir, { recursive: true });

    const input = new Uint8Array(await fs.readFile(inputPath));
    await fontSplit({
      input,
      outDir,
      css: {
        fontFamily: 'Sarasa Fixed TC',
        fontWeight: variant.weight,
        fontStyle: 'normal',
        fontDisplay: 'swap',
        localFamily: ['Sarasa Fixed TC'],
        commentBase: false,
        commentNameTable: false,
        commentUnicodes: false,
      },
      chunkSize: 200 * 1024,
      maxAllowSubsetsCount: 64,
      fontFeature: false,
      testHtml: false,
      reporter: false,
      renameOutputFont: '[hash].woff2',
      silent: true,
    });

    const count = await verifyOutputs(outDir);
    console.log(`Prepared ${variant.name} (weight ${variant.weight}): ${count} WOFF2 chunks in ${outDir}`);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
