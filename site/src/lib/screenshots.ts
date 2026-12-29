// Use the same captures and descriptions in the tour, guides and blog.
const images = import.meta.glob<ImageMetadata>(
  ["../../../docs/images/*.webp", "../assets/tour/*.webp"],
  { eager: true, import: "default" },
);

const reports = {
  "this-week": {
    title: "This week",
    alt: "Unkey’s weekly report shows 69% named, 34% linked and a 42% share of mentions.",
    caption: "In this example, 138 of 200 answers named Unkey and 68 linked to its site.",
  },
  missed: {
    title: "Missed questions",
    alt: "The missed question about hosting an API in Europe. The answers recommend Fly.io and AWS.",
    caption: "All four apps left Unkey out when asked where to host a Postgres-backed API in Europe.",
  },
  handled: {
    title: "Handled questions",
    alt: "The Handled tab shows Unkey’s published guide and the answers that linked to it.",
    caption: "In this example, eight answers across three questions cited the new guide.",
  },
  questions: {
    title: "Questions",
    alt: "Three of four answers named Unkey. ChatGPT’s saved answer links to Unkey and Fly.io documentation.",
    caption: "Here, ChatGPT names Unkey first and links to two sources. Select a rank to read the answer behind it.",
  },
  traffic: {
    title: "Search",
    alt: "Search traffic for Unkey. Google recorded 14,836 clicks and 439,175 appearances over 28 days.",
    caption: "In this example, Google recorded 14,836 clicks to Unkey’s site over 28 days.",
  },
  changes: {
    title: "Site changes",
    alt: "Site changes in Byname. The API hosting guide is still waiting for Google’s first crawl.",
    caption: "The new API hosting guide is waiting for Google’s first crawl. The pricing page already has a result.",
  },
  crawlers: {
    title: "AI crawlers",
    alt: "Unkey’s crawler report separates visits for live questions, search indexing and training.",
    caption: "The chart separates requests made for a person’s question from visits for search indexing or training.",
  },
  social: {
    title: "Social",
    alt: "Unkey’s social inbox with 12 new mentions, including a Reddit question about API keys.",
    caption: "In this example, the team can review 12 new mentions, including a Reddit question about API keys.",
  },
};

export type Report = keyof typeof reports;

export function screenshots(name: Report) {
  const root = ["this-week", "missed", "handled"].includes(name) ? "../../../docs/images" : "../assets/tour";
  const image = (suffix = "") => images[`${root}/${name}${suffix}.webp`];
  return { ...reports[name], wide: image(), phone: image("-phone"), dark: image("-dark"), phoneDark: image("-phone-dark") };
}
