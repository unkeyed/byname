// Only imported by the prerendered JPEG endpoint. Match the site's local
// fonts, palette, and observatory crop without depending on system fonts.
import { createCanvas, GlobalFonts, loadImage, type SKRSContext2D } from "@napi-rs/canvas";
import { cardHeight, cardWidth } from "./seo";
import type { SitePage } from "./site";

const fonts = {
  Newsreader: "@fontsource-variable/newsreader/files/newsreader-latin-opsz-normal.woff2",
  Italic: "@fontsource-variable/newsreader/files/newsreader-latin-opsz-italic.woff2",
  Plex: "@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-500-normal.woff2",
};
for (const [family, file] of Object.entries(fonts)) {
  if (!GlobalFonts.registerFromPath(`node_modules/${file}`, family)) throw new Error(`Missing font: ${file}`);
}

const sky = loadImage("src/assets/observatory-night.avif");
const ivory = "#fff9e9";
const gold = "#ffdfac";
const inset = 72;
const labels = { docs: "Documentation", blog: "Blog", alternatives: "Alternatives", cost: "Pricing", home: "Byname" };

function wordmark(ctx: SKRSContext2D, y: number) {
  ctx.fillStyle = ivory;
  ctx.font = "500 48px Newsreader";
  ctx.fontVariationSettings = '"opsz" 48';
  ctx.letterSpacing = "-2px";
  ctx.fillText("byname", inset, y);
  const start = inset + ctx.measureText("by").width;
  const end = inset + ctx.measureText("byname").width;
  ctx.strokeStyle = gold;
  ctx.lineWidth = 2.3;
  ctx.beginPath();
  ctx.ellipse((start + end) / 2, y - 11, (end - start) / 2 + 6, 30, 0.06, 0, Math.PI * 2);
  ctx.stroke();
  ctx.fillStyle = gold;
  ctx.fontVariationSettings = "normal";
}

// Narrow the text block until another line would be needed. This keeps
// the final, italic line from containing just one short word.
function wrap(ctx: SKRSContext2D, words: string[], limit: number) {
  const lines = [words[0]];
  for (const word of words.slice(1)) {
    const longer = `${lines.at(-1)} ${word}`;
    if (ctx.measureText(longer).width <= limit) lines[lines.length - 1] = longer;
    else lines.push(word);
  }
  return lines;
}

function headline(ctx: SKRSContext2D, title: string) {
  // Keep multiword product names together on comparison cards.
  const words = title.match(/^(Byname and) (.+)$/)?.slice(1) ?? title.split(" ");
  const max = 660;
  for (let size = 84; size >= 48; size -= 2) {
    ctx.font = `${size}px Newsreader`;
    ctx.fontVariationSettings = '"opsz" 72';
    ctx.letterSpacing = `${-0.042 * size}px`;
    let lines = wrap(ctx, words, max);
    if (size * lines.length > 240 || lines.some(line => ctx.measureText(line).width > max)) continue;
    for (let limit = max - 20; limit > 0 && lines.length < words.length; limit -= 20) {
      const balanced = wrap(ctx, words, limit);
      if (balanced.length > lines.length) break;
      lines = balanced;
    }
    const y = 312 - (lines.length - 1) * size / 2 + size * 0.3;
    for (const [i, text] of lines.entries()) {
      const accent = i > 0 && i === lines.length - 1;
      ctx.font = `${size}px ${accent ? "Italic" : "Newsreader"}`;
      ctx.fillStyle = accent ? gold : ivory;
      ctx.fillText(text, inset, y + i * size);
    }
    return;
  }
  throw new Error(`Social card headline does not fit: ${title}`);
}

export async function renderCard(page: SitePage) {
  const canvas = createCanvas(cardWidth, cardHeight);
  const ctx = canvas.getContext("2d");
  const image = await sky;
  const width = image.width * cardHeight / image.height;
  ctx.drawImage(image, (cardWidth - width) * 0.72, 0, width, cardHeight);
  const shade = ctx.createLinearGradient(0, 0, 890, 0);
  shade.addColorStop(0, "rgba(2,16,55,.55)");
  shade.addColorStop(0.68, "rgba(2,16,55,.72)");
  shade.addColorStop(1, "rgba(2,16,55,0)");
  ctx.fillStyle = shade;
  ctx.fillRect(0, 0, cardWidth, cardHeight);

  wordmark(ctx, 142);
  ctx.font = "500 19px Plex";
  ctx.letterSpacing = "2px";
  ctx.fillText(`/  ${labels[page.group].toUpperCase()}`, 266, 138);
  headline(ctx, page.cardTitle ?? page.title);
  return canvas.encode("jpeg", 90);
}
