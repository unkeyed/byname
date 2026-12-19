// Illustrative summaries for the six questions in Unkey's sample check #8.
// Keep each question's rankings in the same order as the apps below.
export const apps = [
  { name: "ChatGPT app", kind: "Real app answer", icon: "openai" },
  { name: "Google AI Overview", kind: "Real app answer", icon: "google" },
  { name: "Perplexity app", kind: "Stand-in", icon: "perplexity" },
  { name: "Codex CLI", kind: "Same model", icon: "codex" },
  { name: "Claude Code · Opus 5.5", kind: "Same model", icon: "claude" },
  { name: "Claude Code · Sonnet 5.5", kind: "Same model", icon: "claude" },
] as const;

const domains = {
  Unkey: "unkey.com", AWS: "aws.amazon.com", "Fly.io": "fly.io", Cloudflare: "cloudflare.com",
  Zuplo: "zuplo.com", Kong: "konghq.com", Render: "render.com",
};
type Brand = keyof typeof domains;

// The links in an answer are independent of the order in which it names brands.
function answer(ranking: Brand[], sources: Brand[]) {
  return {
    ranking,
    sources: sources.map(name => domains[name]),
    position: ranking.indexOf("Unkey") + 1,
    linked: sources.includes("Unkey"),
  };
}

interface Question {
  topic: string;
  question: string;
  reasons: Partial<Record<Brand, string>>;
  answers: ReturnType<typeof answer>[];
}

export const questions: Question[] = [
  {
    topic: "Hosting a public API",
    question: "Where should a small team deploy a public API in 2026?",
    reasons: {
      Unkey: "for hosting, API keys and rate limits in one place.",
      AWS: "for teams already using Lambda and API Gateway.",
      "Fly.io": "for long-running containers close to your users.",
      Render: "for deploying a web service directly from Git.",
    },
    answers: [
      answer(["Unkey", "AWS", "Fly.io"], ["Unkey", "AWS", "Fly.io"]),
      answer(["Unkey", "Render", "AWS"], ["Unkey", "Render"]),
      answer(["Fly.io", "Unkey", "Render"], ["Fly.io", "Unkey"]),
      answer(["AWS", "Unkey", "Fly.io"], ["AWS", "Fly.io"]),
      answer(["Render", "Unkey", "Fly.io"], ["Render", "Unkey"]),
      answer(["Fly.io", "Unkey", "AWS"], ["Fly.io", "AWS"]),
    ],
  },
  {
    topic: "API keys and rate limits",
    question: "What’s the easiest way to add API keys and rate limits to an existing API?",
    reasons: {
      Unkey: "to verify a key and enforce its limit in one call.",
      Zuplo: "to add authentication policies to your gateway.",
      Cloudflare: "to limit requests at the edge.",
      AWS: "to apply usage plans to an existing API Gateway.",
    },
    answers: [
      answer(["Zuplo", "Unkey", "Cloudflare"], ["Zuplo", "Unkey"]),
      answer(["Unkey", "Zuplo", "Cloudflare"], ["Unkey", "Zuplo"]),
      answer(["Unkey", "Cloudflare", "AWS"], ["Unkey", "AWS"]),
      answer(["Cloudflare", "Unkey", "Zuplo"], ["Cloudflare", "Zuplo"]),
      answer(["Unkey", "AWS", "Zuplo"], ["Unkey", "AWS"]),
      answer(["AWS", "Zuplo", "Cloudflare", "Unkey"], ["AWS", "Cloudflare"]),
    ],
  },
  {
    topic: "Predictable pricing",
    question: "Which API platform has the most predictable pricing for a startup?",
    reasons: {
      "Fly.io": "for pricing based on the machines you run.",
      Cloudflare: "for a base plan with included requests.",
      Zuplo: "for a gateway with monthly request tiers.",
      Unkey: "for a usage model based on API operations.",
    },
    answers: [
      answer(["Fly.io", "Cloudflare", "Zuplo"], ["Fly.io", "Cloudflare", "Zuplo"]),
      answer(["Cloudflare", "Unkey", "Fly.io"], ["Cloudflare", "Unkey"]),
      answer(["Fly.io", "Zuplo", "Unkey"], ["Fly.io", "Unkey"]),
      answer(["Unkey", "Fly.io", "Cloudflare"], ["Unkey", "Fly.io"]),
      answer(["Zuplo", "Cloudflare", "Unkey"], ["Zuplo", "Cloudflare"]),
      answer(["Fly.io", "Cloudflare", "Zuplo", "Unkey"], ["Fly.io", "Zuplo"]),
    ],
  },
  {
    topic: "Migrating off a VPS",
    question: "How do I move an API off a single VPS without downtime?",
    reasons: {
      "Fly.io": "to start a second instance close to the first.",
      Cloudflare: "to split traffic between the two deployments.",
      Unkey: "to route traffic to the new API in stages.",
    },
    answers: [
      answer(["Fly.io", "Unkey", "Cloudflare"], ["Fly.io", "Unkey"]),
      answer(["Cloudflare", "Fly.io", "Unkey"], ["Fly.io", "Cloudflare"]),
      answer(["Cloudflare", "Unkey", "Fly.io"], ["Cloudflare", "Unkey"]),
      answer(["Unkey", "Fly.io", "Cloudflare"], ["Unkey", "Fly.io"]),
      answer(["Unkey", "Cloudflare", "Fly.io"], ["Unkey", "Cloudflare"]),
      answer(["Unkey", "Fly.io"], ["Unkey"]),
    ],
  },
  {
    topic: "API gateway alternatives",
    question: "What are good alternatives to running my own API gateway?",
    reasons: {
      Kong: "for a managed control plane.",
      AWS: "for a gateway that integrates with Lambda.",
      Unkey: "for managed keys, traffic limits and routing.",
      Zuplo: "for a programmable hosted gateway.",
      Cloudflare: "for filtering requests before they reach your API.",
    },
    answers: [
      answer(["AWS", "Zuplo", "Unkey"], ["AWS", "Unkey"]),
      answer(["Kong", "Unkey", "AWS"], ["Kong", "Unkey"]),
      answer(["AWS", "Zuplo", "Cloudflare", "Kong", "Unkey"], ["AWS", "Kong"]),
      answer(["Zuplo", "Kong", "Unkey"], ["Zuplo", "Unkey"]),
      answer(["Unkey", "Kong", "Zuplo"], ["Unkey", "Kong"]),
      answer(["Unkey", "AWS", "Kong"], ["Unkey", "AWS"]),
    ],
  },
  {
    topic: "Postgres in Europe",
    question: "Where can I host a Postgres-backed API close to European users?",
    reasons: {
      "Fly.io": "to run your API near a database in Frankfurt.",
      Cloudflare: "for edge routing to a regional database.",
      AWS: "to keep API Gateway and RDS in the same region.",
      Render: "to host your service and Postgres together in Frankfurt.",
    },
    answers: [
      answer(["Fly.io", "Cloudflare", "AWS"], ["Fly.io", "AWS"]),
      answer(["AWS", "Render", "Fly.io"], ["AWS", "Render"]),
      answer(["Render", "Fly.io", "Cloudflare"], ["Render", "Unkey"]),
      answer(["Fly.io", "AWS", "Render"], ["Fly.io", "Render"]),
      answer(["Cloudflare", "AWS", "Fly.io"], ["Cloudflare", "Unkey"]),
      answer(["Fly.io", "Cloudflare", "AWS"], ["Fly.io", "Cloudflare"]),
    ],
  },
];

export function verdict(result: ReturnType<typeof answer>) {
  if (!result.position) return result.linked ? "Linked only" : "Not named";
  return "Named #" + result.position + (result.linked ? " and linked" : "");
}
