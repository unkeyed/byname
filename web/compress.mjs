// Writes a Brotli (.br) and gzip (.gz) copy next to each text file in dist.
// The server sends the copy a browser takes, so it never compresses the UI
// itself. Fonts and images are already compressed, and a file under 1 KB fits
// in one packet either way.
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { brotliCompressSync, gzipSync } from "node:zlib";

for (const file of readdirSync("dist", { recursive: true })) {
  if (!/\.(js|css|svg)$/.test(file)) continue;
  const data = readFileSync(`dist/${file}`);
  if (data.length < 1024) continue;
  writeFileSync(`dist/${file}.br`, brotliCompressSync(data)); // quality 11 is the default
  writeFileSync(`dist/${file}.gz`, gzipSync(data, { level: 9 }));
}
