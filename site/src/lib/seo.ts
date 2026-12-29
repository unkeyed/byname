import { docsIndex, origin, repo, type SitePage } from "./site";

export type FAQ = { q: string; a: string };
export const postAuthor = "James Perkins";
export const cardWidth = 1200;
export const cardHeight = 630;

export function cardSlug(page: SitePage) {
  return page.path === "/" ? "home" : page.path.slice(1).replace(/\/$/, "");
}

const root = origin + "/";
const publisher = { "@type": "Organization", name: "Unkey", url: "https://www.unkey.com" };
const website = {
  "@type": "WebSite",
  "@id": root + "#website",
  name: "Byname",
  url: root,
  publisher,
  inLanguage: "en",
};

function breadcrumbs(page: SitePage) {
  const items = [{ name: "Byname", url: root }];
  if (page.path.startsWith("/blog/")) items.push({ name: "Blog", url: origin + "/blog" });
  if (page.path.startsWith("/alternatives/")) items.push({ name: "Alternatives", url: origin + "/alternatives" });
  if (page.group === "docs" && page.markdown) items.push({ name: "Docs", url: origin + docsIndex.path });
  items.push({ name: page.title, url: origin + page.path });
  return {
    "@type": "BreadcrumbList",
    itemListElement: items.map(({ name, url }, i) => ({
      "@type": "ListItem", position: i + 1, name, item: url,
    })),
  };
}

// Build one connected graph from the same facts as the HTML and the card.
// The home page describes the software. Articles have their own identity,
// independent of the page that hosts them.
export function metadata(page: SitePage, faqs: FAQ[]) {
  const url = origin + page.path;
  // Give the new artwork a fresh cache key while preserving existing image links.
  const image = `${origin}/og/${cardSlug(page)}.jpg?v=trace`;
  const home = page.group === "home";
  const doc = page.group === "docs" && !!page.markdown;
  const article = !!page.date || doc;
  const collection = ["/blog", "/alternatives", docsIndex.path].includes(page.path);
  const title = page.metaTitle ?? `${page.title} · Byname`;
  const socialTitle = home ? `Byname · ${page.title}` : page.date ? page.title : title;
  const imageAlt = `“${page.cardLines?.join(" ") ?? page.title}” beside Byname’s blue stack of connected layers.`;
  const webPage = {
    "@type": collection ? "CollectionPage" : "WebPage",
    "@id": url + "#webpage",
    url,
    name: title,
    description: page.description,
    inLanguage: "en",
    isPartOf: { "@id": website["@id"] },
    primaryImageOfPage: { "@type": "ImageObject", url: image, width: cardWidth, height: cardHeight },
    datePublished: page.date,
    dateModified: page.updated,
    breadcrumb: home ? undefined : breadcrumbs(page),
    mainEntity: home ? { "@id": root + "#software" } : article ? { "@id": url + "#article" } : undefined,
  };
  const nodes: object[] = [website, webPage];
  if (home) {
    nodes.push({
      "@type": "WebApplication",
      "@id": root + "#software",
      name: "Byname",
      url,
      description: page.description,
      image,
      applicationCategory: "BusinessApplication",
      operatingSystem: "Cross-platform",
      softwareRequirements: "A container host and PostgreSQL",
      license: repo + "/blob/main/LICENSE",
      sameAs: repo,
      provider: publisher,
      offers: {
        "@type": "Offer", price: 0, priceCurrency: "USD", url: origin + "/cost",
        description: "The software is free. You pay for hosting and provider calls.",
      },
    });
  }
  if (article) {
    nodes.push({
      "@type": doc ? "TechArticle" : "BlogPosting",
      "@id": url + "#article",
      mainEntityOfPage: { "@id": webPage["@id"] },
      headline: page.title,
      description: page.description,
      url,
      image,
      datePublished: page.date,
      dateModified: page.updated,
      author: doc ? publisher : { "@type": "Person", name: postAuthor },
      publisher,
    });
  }
  if (faqs.length) {
    nodes.push({
      "@type": "FAQPage",
      "@id": url + "#faq",
      isPartOf: { "@id": webPage["@id"] },
      mainEntity: faqs.map(({ q, a }) => ({
        "@type": "Question", name: q, acceptedAnswer: { "@type": "Answer", text: a },
      })),
    });
  }
  const json = JSON.stringify({ "@context": "https://schema.org", "@graph": nodes }).replace(/</g, "\\u003c");
  return { url, title, socialTitle, image, imageAlt, article, json };
}
