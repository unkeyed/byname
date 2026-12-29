// Exercise the built app without a database, account or running Go server.
import assert from "node:assert/strict";
import { chromium, webkit } from "playwright";
import { preview } from "vite";

const responses = {
  me: { via: "session", id: "test", user_id: 1, name: "Sam", role: "admin", scopes: ["results:read", "config:write", "runs:write"] },
  entities: [
    { id: 1, slug: "unkey", name: "Unkey", default: true, onboarded: true },
    { id: 2, slug: "byname", name: "Byname", default: false, onboarded: true },
  ],
  alerts: { alerts: [], unread: 0 },
  users: [{ id: 1, name: "Sam", email: "sam@example.com", role: "admin", created_at: "2026-01-01T00:00:00Z" }],
  settings: { brand: { name: "Unkey" } },
  runs: [],
  surfaces: [],
};
const server = await preview({ preview: { host: "127.0.0.1", port: 0 } });
const baseURL = `http://127.0.0.1:${server.httpServer.address().port}`;

async function check(browser) {
  const page = await browser.newPage({
    baseURL, viewport: { width: 390, height: 752 },
    isMobile: true, hasTouch: true, reducedMotion: "reduce",
  });
  page.setDefaultTimeout(10_000);
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.route("**/auth/options", route => route.fulfill({ json: { providers: [], password_login: false } }));
  await page.route("**/v1/**", route => {
    const path = new URL(route.request().url()).pathname.split("/v1/")[1];
    if (Object.hasOwn(responses, path)) return route.fulfill({ json: responses[path] });
    errors.push(`Unexpected request to ${path}`);
    return route.abort();
  });

  const button = name => page.getByRole("button", { name, exact: true });
  const trigger = button("Unkey, switch entity");
  const panel = page.locator(":popover-open");
  await page.goto("/e/unkey/settings");
  const questions = page.locator('main a[href$="/settings/questions"]');
  await questions.waitFor();
  await page.evaluate(() => document.fonts.ready);
  const target = await questions.boundingBox();
  await trigger.tap();
  const header = await page.getByRole("banner").boundingBox();
  const box = await panel.boundingBox();
  assert.equal(box.y, header.y + header.height);
  assert.equal(box.x, 0);
  assert.equal(box.width, 390);
  // Tap the shaded part directly over a link. WebKit may deliver the same
  // tap to it when the shade disappears on pointerup.
  await page.touchscreen.tap(target.x + target.width / 2, target.y + target.height / 2);
  await panel.waitFor({ state: "hidden" });
  assert.equal(new URL(page.url()).pathname, "/e/unkey/settings");

  await trigger.focus();
  await page.keyboard.press("Enter");
  await button("Add entity").focus();
  await page.keyboard.press("Tab");
  await panel.waitFor({ state: "hidden" });
  assert(await page.getByRole("link", { name: "Notifications", exact: true }).evaluate(el => el === document.activeElement));

  await button("Open menu").tap();
  const menu = page.getByRole("dialog", { name: "Menu" });
  await button("Go to page").tap();
  const search = page.getByRole("combobox", { name: "Find a page" });
  await search.fill("Settings");
  await page.keyboard.press("Escape");
  await search.waitFor({ state: "hidden" });
  await menu.getByRole("link", { name: "AI answers" }).waitFor();
  await page.setViewportSize({ width: 820, height: 720 });
  await menu.waitFor({ state: "hidden" });
  await trigger.click();
  const desktop = await panel.boundingBox();
  assert(Math.abs(desktop.x - (await trigger.boundingBox()).x) < 2, "Picker lost its anchor");
  assert(desktop.y > (await page.getByRole("banner").boundingBox()).height);
  await page.keyboard.press("Escape");
  await panel.waitFor({ state: "hidden" });

  await page.setViewportSize({ width: 320, height: 540 });
  await button("Open menu").waitFor();
  assert(!(await menu.isVisible()), "Rotating back to portrait reopened the menu");
  await page.goto("/e/unkey/ai/questions");
  await page.getByText("No checks yet").waitFor();
  const reports = page.getByRole("navigation", { name: "AI answers" });
  await reports.getByRole("button", { name: "More reports" }).tap();
  const list = page.getByRole("dialog", { name: "More reports" });
  await list.getByRole("link", { name: "Missed questions" }).waitFor();
  for (const link of await list.getByRole("link").all()) {
    const rect = await link.boundingBox();
    assert(rect.height >= 44 && rect.x >= 0 && rect.x + rect.width <= 320, "A report link is too small or clipped");
  }
  await page.keyboard.press("Escape");
  await list.waitFor({ state: "hidden" });

  await page.goto("/e/unkey/settings/team");
  const role = page.getByRole("combobox", { name: "Role of Sam" });
  await role.waitFor();
  await button("Remove Sam").tap();
  await button("Remove you and sign out?").waitFor();
  const field = await role.boundingBox();
  assert(field.width >= 100 && field.x + field.width <= 320, "The self-removal action squeezed the role out of view");
  await page.keyboard.press("Escape");
  assert.deepEqual(errors, []);
}

try {
  for (const engine of [chromium, webkit]) {
    const browser = await engine.launch();
    try {
      await check(browser);
      console.log(`check-ui: ${engine.name()} passed`);
    } finally {
      await browser.close();
    }
  }
} finally {
  await server.close();
}
