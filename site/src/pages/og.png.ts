import type { APIRoute } from "astro";
import { createCanvas, loadImage } from "@napi-rs/canvas";
import { renderCard } from "../lib/render-card";
import { home } from "../lib/site";

// Keep legacy PNG links pixel-identical to the decoded homepage JPEG.
export const prerender = true;
export const GET: APIRoute = async () => {
  const image = await loadImage(await renderCard(home));
  const canvas = createCanvas(image.width, image.height);
  canvas.getContext("2d").drawImage(image, 0, 0);
  return new Response(new Uint8Array(await canvas.encode("png")), { headers: { "Content-Type": "image/png" } });
};
