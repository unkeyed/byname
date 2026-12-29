const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
document.documentElement.classList.replace("no-js", "js");

// Keep anchored disclosures visible on direct visits and footer navigation.
function openLinkedDetails() {
  const target = document.getElementById(location.hash.slice(1));
  const details = target?.closest("details");
  if (details) details.open = true;
}
addEventListener("hashchange", openLinkedDetails);
// Re-selecting the current anchor doesn't fire hashchange.
document.addEventListener("click", event => {
  if (location.hash && event.target.closest("a")?.href === location.href) openLinkedDetails();
});
openLinkedDetails();

// The sticky masthead and the site and guide menus.
const mast = $(".mast");
if (mast) {
  const onScroll = () => mast.classList.toggle("scrolled", scrollY > 8);
  addEventListener("scroll", onScroll, { passive: true });
  onScroll();
}
for (const menu of $$(".mast-menu, .docs-menu")) {
  const close = () => { menu.open = false; };
  $$("a", menu).forEach((a) => a.addEventListener("click", close));
  // Mobile WebKit does not dispatch a delegated click on a plain backdrop.
  $(":scope > .menu-shade", menu.parentElement)?.addEventListener("click", close);
  const closeOutside = (e) => {
    if (menu.open && !menu.contains(e.target)) close();
  };
  document.addEventListener("click", closeOutside);
  document.addEventListener("focusin", closeOutside);
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !menu.open) return;
    close();
    $("summary", menu).focus({ preventScroll: true });
  });
  // Desktop and phone use different disclosures. Never restore a hidden
  // menu (or its scroll lock) after rotation or back navigation.
  addEventListener("resize", () => { if (menu.open && !menu.getClientRects().length) close(); });
  addEventListener("pagehide", close);
}
