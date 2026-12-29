// Steps launch.html through time at 30fps and saves each frame as a JPEG in
// frames/. Every frame is render(t), so the output is exact and repeatable
// however fast the machine is.
//   node render.mjs [out dir]
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.resolve(here, process.argv[2] ?? "frames");
const fps = 30;
fs.mkdirSync(out, { recursive: true });
const entries = fs.readdirSync(out, { withFileTypes: true });
if (fs.lstatSync(out).isSymbolicLink() ||
    entries.some((entry) => !entry.isFile() || !/^\d{5}\.jpg$/.test(entry.name)) ||
    (entries.length && out !== path.join(here, "frames"))) {
  throw new Error("Choose an empty output directory or the dedicated frames directory");
}

const { chromium } = await import("playwright");
const browser = await chromium.launch({ channel: "chrome" });
const page = await browser.newPage({ viewport: { width: 1920, height: 1080 }, colorScheme: "light" });
await page.goto("file://" + path.join(here, "launch.html") + "#render", { waitUntil: "networkidle" });
await page.evaluate(() => window.ready);
const duration = await page.evaluate(() => window.DURATION);
const frames = Math.round(duration * fps);
for (const entry of entries) fs.unlinkSync(path.join(out, entry.name));
for (let i = 0; i < frames; i++) {
  await page.evaluate((t) => window.render(t), i / fps);
  await page.screenshot({ path: path.join(out, String(i).padStart(5, "0") + ".jpg"), type: "jpeg", quality: 94 });
  if (i % 150 === 0) console.log(`frame ${i}/${frames}`);
}
await browser.close();
console.log(`${frames} frames in ${path.relative(process.cwd(), out)}`);
