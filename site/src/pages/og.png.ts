import type { APIRoute } from "astro";
import { createCanvas, loadImage } from "@napi-rs/canvas";
import share from "../assets/observatory-share.jpg";

// Keep links to the original PNG working, using the same art as the homepage.
export const prerender = true;
export const GET: APIRoute = async () => {
  const image = await loadImage("src/assets/observatory-share.jpg");
  // Keep the source in Astro's asset graph for existing links to its hashed URL.
  const canvas = createCanvas(share.width, share.height);
  canvas.getContext("2d").drawImage(image, 0, 0);
  return new Response(new Uint8Array(await canvas.encode("png")), { headers: { "Content-Type": "image/png" } });
};
