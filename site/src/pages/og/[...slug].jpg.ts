import type { APIRoute, GetStaticPaths } from "astro";
import { allPages } from "../../lib/pages";
import { cardSlug } from "../../lib/seo";
import { renderCard } from "../../lib/render-card";
import type { SitePage } from "../../lib/site";

// Generate once at build time. Social crawlers get plain JPEG files, with
// no browser, font downloads or image rendering on the production server.
export const prerender = true;
export const getStaticPaths: GetStaticPaths = async () =>
  (await allPages()).map(page => ({ params: { slug: cardSlug(page) }, props: { page } }));

export const GET: APIRoute<{ page: SitePage }> = async ({ props: { page } }) => {
  const bytes = await renderCard(page);
  return new Response(new Uint8Array(bytes), { headers: { "Content-Type": "image/jpeg" } });
};
