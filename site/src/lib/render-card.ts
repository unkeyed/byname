// The prerendered cards share the hero's artwork and local type.
import { createCanvas, GlobalFonts, loadImage, Path2D, type SKRSContext2D } from "@napi-rs/canvas";
import { cardHeight, cardWidth } from "./seo";
import type { SitePage } from "./site";

const fonts = {
  Geist: "@fontsource-variable/geist/files/geist-latin-wght-normal.woff2",
  Plex: "@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-500-normal.woff2",
};
for (const [family, file] of Object.entries(fonts)) {
  if (!GlobalFonts.registerFromPath(`node_modules/${file}`, family)) throw new Error(`Missing font: ${file}`);
}

const stack = loadImage("src/assets/trace-stack.svg");
const ink = "#101522";
const blue = "#2158ee";
const inset = 70;
const labels = { docs: "Documentation", blog: "Blog", alternatives: "Comparisons", cost: "Cost", home: "Open source AI visibility tracker" };

function wordmark(ctx: SKRSContext2D) {
  ctx.save();
  ctx.translate(inset - 4, 61);
  ctx.scale(1.22, 1.22);
  ctx.fillStyle = blue;
  ctx.fill(new Path2D("M3 3h7v11l21-11v8L10 22v5l15-8v-1l7-4v9L10 35l-7-4Z"));
  ctx.restore();
  ctx.fillStyle = ink;
  ctx.font = "650 42px Geist";
  ctx.fontVariationSettings = '"wght" 650';
  ctx.letterSpacing = "-2.2px";
  ctx.fillText("Byname", inset + 48, 98);
}

// Pages without hand-set line breaks wrap to the available space.
function wrap(ctx: SKRSContext2D, words: string[], limit: number) {
  const lines = [words[0]];
  for (const word of words.slice(1)) {
    const longer = `${lines.at(-1)} ${word}`;
    if (ctx.measureText(longer).width <= limit) lines[lines.length - 1] = longer;
    else lines.push(word);
  }
  return lines;
}

function headline(ctx: SKRSContext2D, { title, cardLines }: SitePage) {
  // Keep multiword product names together on comparison cards.
  const words = title.match(/^(Byname and) (.+)$/)?.slice(1) ?? title.split(" ");
  const max = 606;
  for (let size = 88; size >= 42; size -= 2) {
    ctx.font = `600 ${size}px Geist`;
    ctx.fontVariationSettings = '"wght" 600';
    ctx.letterSpacing = `${-0.052 * size}px`;
    let lines = cardLines ?? wrap(ctx, words, max);
    const lineHeight = Math.ceil(size * 1.09);
    if (lineHeight * lines.length > 302 || lines.some(line => ctx.measureText(line).width > max)) continue;
    for (let limit = max - 20; !cardLines && limit > 0 && lines.length < words.length; limit -= 20) {
      const balanced = wrap(ctx, words, limit);
      if (balanced.length > lines.length) break;
      lines = balanced;
    }
    const y = 312 - (lines.length - 1) * lineHeight / 2 + size * .33;
    for (const [i, text] of lines.entries()) {
      ctx.fillStyle = i > 0 && i === lines.length - 1 ? blue : ink;
      ctx.fillText(text, inset, y + i * lineHeight);
    }
    return;
  }
  throw new Error(`Social card headline does not fit: ${title}`);
}

export async function renderCard(page: SitePage) {
  const canvas = createCanvas(cardWidth, cardHeight);
  const ctx = canvas.getContext("2d");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, cardWidth, cardHeight);

  const glow = ctx.createRadialGradient(945, 315, 20, 945, 315, 388);
  glow.addColorStop(0, "#d5e4ff");
  glow.addColorStop(1, "#ffffff");
  ctx.fillStyle = glow;
  ctx.fillRect(556, 0, 644, cardHeight);
  ctx.fillStyle = "#c2d1ec";
  for (let x = 716; x < cardWidth; x += 19) {
    for (let y = 11; y < cardHeight; y += 19) {
      ctx.beginPath();
      ctx.arc(x, y, 1, 0, Math.PI * 2);
      ctx.fill();
    }
  }
  ctx.strokeStyle = "#98b7ff";
  ctx.lineWidth = 2;
  for (const dy of [-100, -40, 40, 100]) {
    ctx.beginPath();
    ctx.moveTo(706, 315 + dy);
    ctx.bezierCurveTo(810, 315 + dy, 773, 315 + dy / 4, 870, 315 + dy / 4);
    ctx.lineTo(990, 315 + dy / 4);
    ctx.bezierCurveTo(1110, 315 + dy / 4, 1090, 315 + dy, cardWidth, 315 + dy);
    ctx.stroke();
  }
  ctx.drawImage(await stack, 741, 144, 420, 342);
  wordmark(ctx);
  ctx.font = "500 23px Plex";
  ctx.fontVariationSettings = "normal";
  ctx.letterSpacing = "1.6px";
  ctx.fillStyle = blue;
  const label = page.section ? `Docs / ${page.section}` : labels[page.group];
  ctx.fillText(label.toUpperCase(), inset, 550);
  headline(ctx, page);
  return canvas.encode("jpeg", 94);
}
