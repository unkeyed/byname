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
openLinkedDetails();

// The sticky masthead and the site and guide menus.
const mast = $(".mast");
if (mast) {
  const onScroll = () => mast.classList.toggle("scrolled", scrollY > 8);
  addEventListener("scroll", onScroll, { passive: true });
  onScroll();
}
for (const menu of $$(".mast-menu, .docs-menu")) {
  $$("a", menu).forEach((a) => a.addEventListener("click", () => { menu.open = false; }));
  const closeOutside = (e) => {
    if (menu.open && !menu.contains(e.target)) menu.open = false;
  };
  document.addEventListener("click", closeOutside);
  document.addEventListener("focusin", closeOutside);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && menu.open) { menu.open = false; $("summary", menu).focus(); } });
}
