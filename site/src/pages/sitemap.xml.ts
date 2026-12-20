import type { APIRoute } from "astro";
import { allPages } from "../lib/pages";
import { origin } from "../lib/site";

export const GET: APIRoute = async () => {
  // Only include dates the page actually records. A rebuild isn't an edit.
  const urls = (await allPages()).map(page => {
    const date = page.updated ?? page.date;
    const lastmod = date ? `<lastmod>${date}</lastmod>` : "";
    return `  <url><loc>${origin}${page.path}</loc>${lastmod}</url>`;
  });
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.join("\n")}
</urlset>
`;
  return new Response(body, { headers: { "Content-Type": "application/xml; charset=utf-8" } });
};
