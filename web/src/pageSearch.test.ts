import assert from "node:assert/strict";
import { test } from "node:test";
import { searchPages } from "./pageSearch.ts";

const engines = { label: "Search engines", group: "Settings", description: "Connect Google Search Console and Bing Webmaster Tools." };
const traffic = { label: "Traffic", group: "Search" };
const tools = { label: "Tools" };
const pages = [engines, traffic, tools];

test("Go to page puts titles ahead of descriptions and keeps navigation order on ties", () => {
  assert.deepEqual(searchPages(pages, "tools"), [tools, engines]);
  assert.deepEqual(searchPages(pages, "search"), [engines, traffic]);
  assert.deepEqual(searchPages(pages, "   "), pages);
  assert.deepEqual(pages, [engines, traffic, tools]);
});

test("all words must match the same destination across its group, title and description", () => {
  assert.deepEqual(searchPages(pages, " BING   settings  eng "), [engines]);
  assert.deepEqual(searchPages(pages, "traffic bing"), []);
  assert.deepEqual(searchPages([traffic, tools], "bing"), []);
});

test("the settings directory also searches section names", () => {
  assert.deepEqual(searchPages([engines], "connections google", "Connections"), [engines]);
  assert.deepEqual(searchPages([engines], "team google", "Connections"), []);
});
