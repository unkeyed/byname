// Crawl the standalone build as a client that does not execute JavaScript.
// Use the real adapter for redirects, middleware, static images and 404s.
// Every request stays on loopback, including absolute production links.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { createServer, get as httpGet } from "node:http";
import { createCanvas, loadImage } from "@napi-rs/canvas";
import { parse } from "parse5";
import robotsParser from "robots-parser";
import { guides } from "../src/lib/reading.ts";
import { home, origin, sections } from "../src/lib/site.ts";

process.env.ASTRO_NODE_AUTOSTART = "disabled";
const { handler } = await import("../dist/server/entry.mjs");
const server = createServer(handler).listen(0, "127.0.0.1");
await once(server, "listening");
const local = `http://127.0.0.1:${server.address().port}`;

function request(path, agent = "Googlebot") {
  return fetch(local + path, { redirect: "manual", headers: { "User-Agent": agent } });
}

async function get(path, type) {
  const res = await request(path);
  assert.equal(res.status, 200, `${path} returned ${res.status}`);
  assert.equal(res.headers.get("content-type")?.split(";")[0], type, path);
  assert.doesNotMatch(res.headers.get("x-robots-tag") ?? "", /noindex|nofollow|none/i, path);
  return res;
}

function text(node) {
  return node.value ?? node.childNodes.map(text).join("");
}

function elements(node, tag) {
  if (node.tagName === tag) return [node];
  return node.childNodes?.flatMap(child => elements(child, tag)) ?? [];
}

function attr(node, name) {
  return node.attrs.find(a => a.name === name)?.value;
}

function collectIds(node, ids = new Set()) {
  const id = node.attrs && attr(node, "id");
  if (id) ids.add(id);
  for (const child of node.childNodes ?? []) collectIds(child, ids);
  return ids;
}

function one(node, tag, key, value) {
  const found = elements(node, tag).filter(n => !key || attr(n, key) === value);
  assert.equal(found.length, 1, `Expected one ${value ?? tag}`);
  return found[0];
}

const bots = [
  "Googlebot", "Googlebot-Image", "AdsBot-Google", "bingbot", "Applebot",
  "OAI-SearchBot", "GPTBot", "ChatGPT-User", "ClaudeBot", "Claude-SearchBot",
  "Claude-User", "PerplexityBot", "Perplexity-User", "Twitterbot", "Slackbot-LinkExpanding",
  "LinkedInBot", "facebookexternalhit", "Discordbot",
];
const paths = ["/", "/docs/", ...guides.map(g => g.path), ...sections.flatMap(s => s.pages.map(id => "/docs/" + id))];
const titles = new Set();
const descriptions = new Set();
const images = new Set();
const pages = new Map();
const links = new Set();
let homeCard;
let heroArt;

function addLink(href, base = origin) {
  const target = new URL(href, base);
  if (target.origin === origin) links.add(target.pathname + target.hash);
}

async function checkPage(path, robots, index) {
  const url = origin + path;
  const html = await (await get(path, "text/html")).text();
  const doc = parse(html);
  const head = one(doc, "head");
  const main = one(doc, "main");
  for (const label of ["Site", "Menu"]) {
    const links = elements(one(doc, "nav", "aria-label", label), "a");
    for (const link of links) {
      const href = attr(link, "href");
      assert.equal(attr(link, "aria-current"), href === path ? "page" : undefined, label + " " + href);
    }
  }
  // The same illustration leads every page, including individual guides.
  // Check all theme and viewport variants, even those hidden without JS.
  if (path === "/") heroArt = attr(one(main, "img", "class", "trace-stack"), "src");
  one(main, "img", "src", heroArt);
  for (const img of elements(main, "img")) addLink(attr(img, "src"), url);
  for (const picture of elements(main, "picture")) {
    assert.ok(attr(one(picture, "img"), "alt"), `Missing screenshot description on ${path}`);
    for (const source of elements(picture, "source")) addLink(attr(source, "srcset"), url);
  }
  const title = text(one(head, "title"));
  const meta = name => attr(one(head, "meta", name.startsWith("og:") || name.startsWith("article:") ? "property" : "name", name), "content");
  const description = meta("description");
  assert.ok(title.includes("Byname") && description && text(one(main, "h1")).trim());
  assert.ok(!titles.has(title) && !descriptions.has(description), "Duplicate title or description");
  titles.add(title);
  descriptions.add(description);
  assert.match(meta("robots"), /max-image-preview:large/);
  assert.doesNotMatch(meta("robots"), /noindex|nofollow|nosnippet|none/i);
  assert.equal(attr(one(head, "link", "rel", "canonical"), "href"), url);
  assert.equal(attr(one(head, "link", "rel", "sitemap"), "href"), origin + "/sitemap.xml");
  assert.equal(attr(one(head, "link", "title", "llms.txt"), "href"), origin + "/llms.txt");
  for (const link of elements(head, "link")) {
    if (["icon", "apple-touch-icon"].includes(attr(link, "rel"))) addLink(attr(link, "href"), url);
  }
  assert.equal(meta("og:url"), url);
  assert.equal(meta("og:description"), description);
  assert.equal(meta("twitter:card"), "summary_large_image");
  for (const field of ["title", "description", "image", "image:alt"]) {
    assert.ok(meta("og:" + field));
    assert.equal(meta("twitter:" + field), meta("og:" + field));
  }

  const image = new URL(meta("og:image"));
  assert.equal(image.origin, origin);
  assert.equal(meta("og:image:type"), "image/jpeg");
  for (const bot of bots) {
    assert.equal(robots.isAllowed(url, bot), true, bot + " blocked on page");
    assert.equal(robots.isAllowed(image.href, bot), true, bot + " blocked on image");
  }
  // Both fresh shares and previously published links should serve this design.
  assert.ok(image.searchParams.get("v"), `Missing artwork version for ${path}`);
  const bytes = Buffer.from(await (await get(image.pathname + image.search, "image/jpeg")).arrayBuffer());
  const original = await get(image.pathname, "image/jpeg");
  assert.ok(bytes.equals(Buffer.from(await original.arrayBuffer())), `Stale card at ${image.pathname}`);
  const card = await loadImage(bytes);
  if (path === "/") homeCard = card;
  assert.deepEqual([card.width, card.height], [1200, 630]);
  assert.deepEqual([meta("og:image:width"), meta("og:image:height")], ["1200", "630"]);
  images.add(createHash("sha256").update(bytes).digest("hex"));

  const graph = JSON.parse(text(one(head, "script", "type", "application/ld+json")))["@graph"];
  const node = type => graph.find(n => n["@type"] === type);
  const page = node("WebPage") ?? node("CollectionPage");
  assert.equal(page.url, url);
  assert.equal(page.primaryImageOfPage.url, image.href);
  if (path === "/") {
    assert.equal(node("WebApplication").name, "Byname");
    assert.equal(node("WebApplication").image, image.href);
  } else {
    assert.equal(page.breadcrumb.itemListElement.at(-1).item, url);
  }
  const faq = node("FAQPage");
  if (path === "/" || path === "/cost" || /^\/(blog|alternatives)\//.test(path)) {
    assert.ok(Array.isArray(faq?.mainEntity) && faq.mainEntity.length, "Missing FAQ questions");
  }
  const content = text(main).replace(/\s+/g, " ");
  for (const question of faq?.mainEntity ?? []) {
    assert.ok(content.includes(question.name), question.name);
    assert.ok(content.includes(question.acceptedAnswer.text), "Answer missing from the page");
  }
  if (path.startsWith("/blog/")) {
    const post = node("BlogPosting");
    assert.equal(post.image, image.href);
    assert.equal(meta("article:published_time"), post.datePublished);
    assert.equal(meta("article:modified_time"), post.dateModified);
    assert.equal(meta("author"), post.author.name);
  }

  const isDoc = path.startsWith("/docs/") && path !== "/docs/";
  if (isDoc) assert.equal(node("TechArticle").image, image.href);
  if (isDoc || path === "/") {
    const md = isDoc ? path + ".md" : "/index.md";
    assert.equal(attr(one(head, "link", "type", "text/markdown"), "href"), origin + md);
    const res = await get(md, "text/markdown");
    assert.equal(res.headers.get("link"), `<${url}>; rel="canonical"`);
    const heading = isDoc ? text(one(main, "h1")).trim() : `Byname · ${home.title}`;
    assert.equal((await res.text()).split(/\r?\n/, 1)[0], "# " + heading, md);
    assert.ok(index.includes(`(${origin}${md})`), "Missing Markdown link in llms.txt");
  } else {
    assert.ok(index.includes(`(${url})`), "Missing link in llms.txt");
  }
  if (path !== "/") {
    const alias = path === "/docs/" ? "/docs" : path + "/";
    const res = await request(alias + "?ref=test");
    assert.equal(res.status, 301);
    assert.equal(res.headers.get("location"), path + "?ref=test");
  }
  pages.set(path, { html, ids: collectIds(doc) });
  for (const link of elements(doc, "a")) addLink(attr(link, "href"), url);
}

try {
  const robots = robotsParser(origin + "/robots.txt", await (await get("/robots.txt", "text/plain")).text());
  assert.deepEqual(robots.getSitemaps(), [origin + "/sitemap.xml"]);
  const xml = await (await get("/sitemap.xml", "application/xml")).text();
  const listed = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map(m => m[1]);
  assert.deepEqual(listed.sort(), paths.map(p => origin + p).sort());
  const index = await (await get("/llms.txt", "text/plain")).text();
  for (const [, url] of index.matchAll(/\]\((https?:\/\/[^)]+)\)/g)) addLink(url);
  for (const path of paths) {
    try {
      await checkPage(path, robots, index);
    } catch (err) {
      throw new Error(`SEO check failed for ${path}`, { cause: err });
    }
  }
  assert.equal(images.size, paths.length, "Two pages share an image");
  for (const target of links) {
    const [path, hash] = target.split("#");
    if (pages.has(path)) {
      if (hash) assert.ok(pages.get(path).ids.has(decodeURIComponent(hash)), `Broken anchor: ${target}`);
    } else {
      const res = await request(path);
      assert.equal(res.status, 200, `Broken link: ${target}`);
      assert.ok(!res.headers.get("content-type")?.startsWith("text/html"), `Missing from sitemap: ${target}`);
      await res.body.cancel();
    }
  }
  for (const agent of bots) {
    const res = await request("/", agent);
    assert.equal(res.status, 200, agent);
    assert.equal(await res.text(), pages.get("/").html, agent + " received different HTML");
  }
  // Use a real Host header over loopback without resolving the public domain.
  const host = "www." + new URL(origin).hostname;
  for (const [path, canonical] of [["/", "/"], ["/blog/?ref=test", "/blog?ref=test"], ["/docs", "/docs/"]]) {
    const [res] = await once(httpGet(local + path, { headers: { host } }), "response");
    res.resume();
    assert.equal(res.statusCode, 301);
    assert.equal(res.headers.location, origin + canonical);
  }
  // The old design was also 1200 × 630. Compare pixels across formats.
  const legacy = await loadImage(Buffer.from(await (await get("/og.png", "image/png")).arrayBuffer()));
  assert.deepEqual([legacy.width, legacy.height], [1200, 630]);
  const canvas = createCanvas(1200, 630);
  const ctx = canvas.getContext("2d");
  ctx.drawImage(homeCard, 0, 0);
  const expected = Buffer.from(canvas.data());
  ctx.drawImage(legacy, 0, 0);
  assert.ok(expected.equals(canvas.data()), "/og.png no longer matches the homepage card");
  const health = await request("/healthz");
  assert.equal(health.status, 200);
  assert.equal(health.headers.get("x-robots-tag"), "noindex");
  await health.body.cancel();
  for (const path of ["/not-a-page", "/docs/not-a-page", "/docs/not-a-page.md"]) {
    const res = await request(path);
    assert.equal(res.status, 404);
    const html = await res.text();
    assert.match(html, /name="robots" content="noindex"/);
    assert.doesNotMatch(html, /rel="canonical"|property="og:image"|application\/ld\+json/);
  }
  console.log(`check-seo: ${paths.length} pages, ${images.size} unique cards, ${links.size} internal links and ${bots.length} crawler identities passed`);
} finally {
  server.close();
}
