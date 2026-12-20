// Shared wordmark and the hand-drawn annotations on the social card.
const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
document.documentElement.classList.replace("no-js", "js");

// Marks: an SVG stroke over each .mk, shaped to its box and seeded from its
// text, so a mark looks the same on every load and redraws to fit on resize.
const Marks = (() => {
  const NS = "http://www.w3.org/2000/svg";
  const seeded = (str) => {
    let h = 2166136261;
    for (const c of str) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
    return () => ((h = Math.imul(h ^ (h >>> 15), 2246822507) ^ Math.imul(h ^ (h >>> 13), 3266489909)) >>> 0) / 4294967296;
  };
  // A Catmull-Rom curve through the points, as cubic Bezier segments.
  const smooth = (pts) => {
    const f = (n) => n.toFixed(1);
    let d = `M${f(pts[0][0])} ${f(pts[0][1])}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[i - 1] || pts[i], p1 = pts[i], p2 = pts[i + 1], p3 = pts[i + 2] || p2;
      d += `C${f(p1[0] + (p2[0] - p0[0]) / 6)} ${f(p1[1] + (p2[1] - p0[1]) / 6)} ${f(p2[0] - (p3[0] - p1[0]) / 6)} ${f(p2[1] - (p3[1] - p1[1]) / 6)} ${f(p2[0])} ${f(p2[1])}`;
    }
    return d;
  };
  const shapes = {
    // A pen circle: starts upper left, overshoots its start, drifts inward.
    circle(w, h, r) {
      const cx = w / 2, cy = h / 2, rx = w / 2, ry = h / 2;
      const start = -2.35 + r() * 0.5, sweep = Math.PI * 2 * (1.04 + r() * 0.05);
      const p1 = r() * 6, p2 = r() * 6, drift = 0.03 + r() * 0.04, tilt = (r() - 0.5) * 0.08;
      const pts = [];
      for (let i = 0; i <= 36; i++) {
        const t = i / 36, a = start + sweep * t;
        const k = 1 + 0.025 * Math.sin(2 * a + p1) + 0.018 * Math.sin(3 * a + p2) - drift * t;
        const x = Math.cos(a) * rx * k, y = Math.sin(a) * ry * k;
        pts.push([cx + x - y * tilt, cy + y + x * tilt]);
      }
      return smooth(pts);
    },
    underline(w, h, r) {
      const sag = (r() - 0.3) * 3, pts = [];
      for (let i = 0; i <= 8; i++) {
        const t = i / 8;
        pts.push([-2 + (w + 5) * t, h + 1 + Math.sin(t * Math.PI) * sag + (r() - 0.5) * 0.8 - t * 1.4]);
      }
      return smooth(pts);
    },
    double(w, h, r) {
      return `${shapes.underline(w, h - 1, r)} ${shapes.underline(w * 0.9, h + 4, r).replace(/^M(-?[\d.]+)/, (_, x) => `M${(Number(x) + w * 0.06).toFixed(1)}`)}`;
    },
    dash(w, h, r) {
      return smooth([[w * 0.2, h * 0.58 + r() * 2], [w * 0.5, h * 0.5], [w * 0.8, h * 0.4 + r() * 2]]);
    },
    tick(w, h, r) {
      const y = h * 0.88;
      return smooth([[w * 0.2, y - 1 + r()], [w * 0.5, y + 1], [w * 0.82, y - 2 + r()]]);
    },
    caret(w, h, r) {
      return `M${(r() * 1.5).toFixed(1)} ${h.toFixed(1)}L${(w / 2 + r() - 0.5).toFixed(1)} ${(r() * 1.5).toFixed(1)}L${w.toFixed(1)} ${(h - r() * 1.5).toFixed(1)}`;
    },
  };
  const pads = { circle: [10, 6], underline: [0, 0], double: [0, 0], dash: [0, 0], tick: [0, 0], caret: [0, 0] };

  function draw(el) {
    const kind = el.dataset.mark || "circle";
    el.querySelector(":scope > svg.mk-svg")?.remove();
    const w = el.offsetWidth, h = el.offsetHeight;
    if (!w || !h) return;
    // data-pad is "x y" in px, or in em ("0.3em 0.1em") to scale with the text.
    const em = parseFloat(getComputedStyle(el).fontSize);
    const [px, py] = el.dataset.pad
      ? el.dataset.pad.split(" ").map((v) => (v.endsWith("em") ? parseFloat(v) * em : Number(v)))
      : el.classList.contains("tm") ? [3, 3] : pads[kind];
    if (el.dataset.sw) el.style.setProperty("--sw", el.dataset.sw);
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("class", "mk-svg");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("width", w + px * 2 + 12);
    svg.setAttribute("height", h + py * 2 + 12);
    svg.style.left = `${-px - 6}px`;
    svg.style.top = `${-py - 6}px`;
    const path = document.createElementNS(NS, "path");
    path.setAttribute("d", shapes[kind](w + px * 2, h + py * 2, seeded(el.textContent + kind + w)));
    path.setAttribute("transform", "translate(6 6)");
    path.setAttribute("pathLength", "1");
    svg.append(path);
    el.append(svg);
  }
  return { draw, drawAll: (root = document) => $$(".mk", root).forEach(draw) };
})();

function redraw() {
  Marks.drawAll();
}

$$("[data-reveal], .mast .mk, .foot .mk").forEach((el) => el.classList.add("on"));
redraw();
document.fonts?.ready.then(redraw);
{
  let width = innerWidth, t;
  addEventListener("resize", () => {
    if (innerWidth === width) return;
    width = innerWidth;
    clearTimeout(t);
    t = setTimeout(redraw, 160);
  });
}

// Keep anchored disclosures visible on direct visits and footer navigation.
function openLinkedDetails() {
  const target = document.getElementById(location.hash.slice(1));
  const details = target?.closest("details");
  if (details) details.open = true;
}
addEventListener("hashchange", openLinkedDetails);
openLinkedDetails();

// The sticky masthead and the site and guide menus.
if ($(".mast")) {
  const mast = $(".mast");
  const onScroll = () => mast.classList.toggle("scrolled", scrollY > 8);
  addEventListener("scroll", onScroll, { passive: true });
  onScroll();
}
for (const menu of $$(".mast-menu, .docs-menu")) {
  $$("a", menu).forEach((a) => a.addEventListener("click", () => { menu.open = false; }));
  document.addEventListener("click", (e) => {
    if (menu.open && !menu.contains(e.target)) menu.open = false;
  });
  document.addEventListener("focusin", (e) => {
    if (menu.open && !menu.contains(e.target)) menu.open = false;
  });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && menu.open) { menu.open = false; $("summary", menu).focus(); } });
}
