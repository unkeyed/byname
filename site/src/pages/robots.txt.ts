import type { APIRoute } from "astro";
import { textHeaders } from "../lib/docs";
import { origin } from "../lib/site";

// Keep the wildcard group self-contained, even for clients that only read
// one user-agent per group. Google's special crawlers can ignore the wildcard.
const robots = `User-agent: *
Allow: /

User-agent: AdsBot-Google
User-agent: AdsBot-Google-Mobile
User-agent: Mediapartners-Google
User-agent: APIs-Google
Allow: /

Sitemap: ${origin}/sitemap.xml
`;

export const GET: APIRoute = () => new Response(robots, { headers: textHeaders });
