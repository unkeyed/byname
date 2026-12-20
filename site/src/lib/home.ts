// Shared by the visible questions, structured data and Markdown overview.
export const questions = [
  {
    id: "what-is-byname",
    q: "What is Byname?",
    a: "Byname is an open source AI visibility tracker you host yourself. It asks the same buyer questions on a schedule and shows which products each answer names, how they rank and which pages it cites.",
    href: "/#questions",
    label: "Explore a sample report",
  },
  {
    id: "answer-sources",
    q: "Do the answers come from real AI apps?",
    a: "Byname supports 12 AI apps and tools. It can read seven directly, including ChatGPT and Google AI Mode. For Claude Code, Gemini CLI and Codex CLI it checks the underlying model with web search. Claude and Perplexity use API stand-ins. Byname labels each answer so you can tell the difference.",
    href: "/docs/engines/surfaces",
    label: "See all apps and accuracy labels",
  },
  {
    id: "mentions-and-links",
    q: "Can AI cite my website without naming my product?",
    a: "Yes. An answer can link to your research while recommending a competitor. Byname tracks mentions and links separately, so you can read the answer and see exactly where your site appeared.",
    href: "/docs/scores",
    label: "How Byname counts mentions and links",
  },
  {
    id: "measure-aeo",
    q: "How do I measure AEO and GEO with Byname?",
    a: "To measure answer engine optimization (AEO) and generative engine optimization (GEO), start with a question where AI answers leave your product out. Publish a page that answers it, link it to the question in Byname and track how often later answers cite the page or name your product.",
    href: "/docs/handled",
    label: "Track a published page",
  },
  {
    id: "running-costs",
    q: "What do I pay for when I self-host Byname?",
    a: "The software is free under the MIT license. You pay for hosting, Postgres and provider calls. In one sample check, 13 questions across 10 app and model combinations with three repeats cost $2.96 for 390 answers.",
    href: "/cost",
    label: "See the cost breakdown",
  },
];
