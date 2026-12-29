// Exercise the built site. A disclosure can open and still intersect its
// toolbar, lose its last link below the viewport, or cover its own controls.
import assert from "node:assert/strict";
import { once } from "node:events";
import { createServer } from "node:http";
import { chromium, webkit } from "playwright";

process.env.ASTRO_NODE_AUTOSTART = "disabled";
const { handler } = await import("../dist/server/entry.mjs");
const server = createServer(handler).listen(0, "127.0.0.1");
await once(server, "listening");
const baseURL = `http://127.0.0.1:${server.address().port}`;

async function openMenu(page, selector, header, mobile) {
  const menu = page.locator(selector);
  const trigger = menu.locator("summary");
  if (mobile) await trigger.tap();
  else await trigger.click();
  const panel = menu.locator(".mast-sheet, nav");
  await panel.waitFor({ state: "visible" });
  const bar = await page.locator(header).boundingBox();
  const rect = await panel.boundingBox();
  const { width, height } = page.viewportSize();
  const label = `${selector} at ${width}×${height}`;
  assert(rect.y >= bar.y + bar.height, `${label} intersects the header`);
  assert(rect.y + rect.height <= height + 1, `${label} extends below screen`);
  if (mobile) {
    assert.equal(rect.x, 0, label);
    assert.equal(rect.width, width, label);
  }
  const links = await panel.locator("a").all();
  assert(links.length > 0, label);
  for (const link of links) {
    // A short phone can fit only part of the list. Each link must be
    // reachable by scrolling within the panel, including Get started.
    await link.scrollIntoViewIfNeeded();
    const hit = await link.evaluate(el => {
      const r = el.getBoundingClientRect();
      const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
      return r.height >= 44 && r.left >= 0 && r.right <= innerWidth
        && r.top >= 0 && r.bottom <= innerHeight && el.contains(top);
    });
    assert(hit, `${label} has a small or obscured link: ${await link.innerText()}`);
  }
  return panel;
}

async function checkViewer(page) {
  const trigger = page.locator(".tour-view:visible .screenshot a");
  await trigger.focus();
  await page.keyboard.press("Enter");
  const dialog = page.locator(".screenshot-dialog[open]");
  const image = dialog.locator("img");
  await image.evaluate(img => img.decode());
  for (const state of ["Zoom in", "Fit to screen"]) {
    const box = await image.boundingBox();
    for (const control of await dialog.locator("button").all()) {
      const r = await control.boundingBox();
      assert(r.y + r.height <= box.y, `${state}: screenshot control covers the image`);
    }
    await dialog.getByRole("button", { name: state }).click();
  }
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert(await trigger.evaluate(el => el === document.activeElement), "Viewer lost keyboard focus");
}

async function check(browser) {
  const page = await browser.newPage({
    baseURL, viewport: { width: 390, height: 752 },
    isMobile: true, hasTouch: true, reducedMotion: "reduce",
  });
  page.setDefaultTimeout(10_000);
  await page.goto("/");
  await page.evaluate(() => document.fonts.ready);
  const panel = await openMenu(page, ".mobile-menu", ".mast", true);
  await page.touchscreen.tap(120, 720);
  await panel.waitFor({ state: "hidden" });
  assert.equal(page.url(), baseURL + "/", "A tap through the backdrop navigated");
  for (const [width, height] of [[320, 540], [320, 415], [844, 390]]) {
    await page.setViewportSize({ width, height });
    await openMenu(page, ".mobile-menu", ".mast", true);
    await page.keyboard.press("Escape");
    assert(await page.locator(".mobile-menu summary").evaluate(el => el === document.activeElement));
  }
  await page.setViewportSize({ width: 390, height: 752 });
  await page.evaluate(() => window.scrollTo(0, 800));
  await openMenu(page, ".mobile-menu", ".mast", true);
  await panel.getByText("Product tour").tap();
  await panel.waitFor({ state: "hidden" });
  await page.waitForURL("**/#tour");
  await checkViewer(page);
  await page.goto("/docs/self-hosting");
  await openMenu(page, ".docs-menu", ".docs-tools", true);
  await page.locator(".mobile-menu summary").tap();
  assert(!(await page.locator(".docs-menu nav").isVisible()), "Two menus are open");
  await page.keyboard.press("Escape");
  await page.evaluate(() => window.scrollTo(0, 850));
  const position = await page.evaluate(() => scrollY);
  // Playwright's locator.tap() scrolls even a sticky trigger into view.
  const trigger = await page.locator(".mobile-menu summary").boundingBox();
  await page.touchscreen.tap(trigger.x + trigger.width / 2, trigger.y + trigger.height / 2);
  await panel.locator("a").first().focus();
  assert.equal(await page.evaluate(() => scrollY), position, "Focusing a menu link scrolled the guide");
  await page.setViewportSize({ width: 1024, height: 768 });
  await page.locator(".mobile-menu[open]").waitFor({ state: "detached" });
  await page.close();

  const desktop = await browser.newPage({ baseURL, viewport: { width: 1440, height: 900 }, colorScheme: "dark" });
  await desktop.goto("/");
  await openMenu(desktop, ".product-menu", ".mast", false);
  await desktop.keyboard.press("Escape");
  await desktop.locator(".product-menu .mast-sheet").waitFor({ state: "hidden" });
  await checkViewer(desktop);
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
  server.close();
}
