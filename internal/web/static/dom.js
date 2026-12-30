// The page is made of plain elements. This file makes them, and lets them move.
export const still = matchMedia("(prefers-reduced-motion: reduce)");
export const GLIDE = "cubic-bezier(0.22, 1, 0.36, 1)", LEAVE = "cubic-bezier(0.5, 0, 0.75, 0)";

export function h(tag, props = {}, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") n.className = v;
    else if (k === "text") n.textContent = v;
    else if (k === "vars") for (const [a, b] of Object.entries(v)) n.style.setProperty(a, b);
    else if (k.startsWith("on")) n.addEventListener(k.slice(2), v);
    else if (k in n && typeof v !== "string") n[k] = v;
    else n.setAttribute(k, v === true ? "" : v);
  }
  n.append(...kids.flat().filter((x) => x !== undefined && x !== null && x !== false && x !== ""));
  return n;
}

const draw = {
  up: "M12 19V5M6 11l6-6 6 6", trends: "M5 19V11M12 19V5M19 19v-6", settings: "M4 7h9M19 7h1M4 17h1M11 17h9M16 4.5v5M8 14.5v5", back: "M15 5l-7 7 7 7", next: "M9 5l7 7-7 7",
  close: "M6 6l12 12M18 6L6 18", minus: "M6 12h12", plus: "M12 6v12M6 12h12", open: "M7 10l5 5 5-5", search: "M11 4a7 7 0 100 14 7 7 0 000-14zM16.2 16.2L20 20", tick: "M5 12.5l4.5 4.5L19 7.5", home: "M4 11l8-7 8 7v9h-5v-6H9v6H4z",
};
export function icon(name, cls = "icon") {
  const ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg"), p = document.createElementNS(ns, "path");
  s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("aria-hidden", "true"); s.setAttribute("class", cls); p.setAttribute("d", draw[name]); s.append(p); return s;
}

export const move = (n, frames, ms, more = {}) => n.animate(frames, { duration: still.matches ? 0 : ms, easing: GLIDE, fill: "backwards", ...more });

// Where something is, seen from the nearest thing that moves by itself. So a row inside a section that moves does not move twice.
const place = (n, root) => { const a = n.getBoundingClientRect(), up = n.parentElement.closest("[data-key]"), b = (up && root.contains(up) ? up : root).getBoundingClientRect(); return { x: a.left - b.left, y: a.top - b.top, w: a.width, h: a.height }; };

// flip changes the page, and lets everything glide from where it was to where it belongs. What is new fades in, what is gone fades out.
export function flip(root, change, { quiet } = {}) {
  if (still.matches || document.hidden) { change(); return; }
  const was = new Map(), base = root.getBoundingClientRect();
  for (const n of root.querySelectorAll("[data-key]")) { const r = n.getBoundingClientRect(); was.set(n.dataset.key, { ...place(n, root), n, top: r.top - base.top, left: r.left - base.left, up: n.parentElement.closest("[data-key]")?.dataset.key }); }
  change();
  const now = [...root.querySelectorAll("[data-key]")];
  for (const n of now) for (const a of n.getAnimations()) a.cancel();
  let fresh = 0;
  for (const n of now) {
    const old = was.get(n.dataset.key), here = place(n, root); was.delete(n.dataset.key);
    if (!old) { if (!quiet?.(n)) move(n, [{ opacity: 0, transform: "translateY(10px)" }, { opacity: 1, transform: "none" }], 360, { delay: Math.min(fresh++, 6) * 35 }); continue; }
    const dx = old.x - here.x, dy = old.y - here.y;
    if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) move(n, [{ transform: `translate(${dx}px, ${dy}px)` }, { transform: "none" }], 460);
  }
  for (const [, o] of was) {
    if (o.up && was.has(o.up)) continue; // it leaves with what it was in
    const g = o.n.cloneNode(true); for (const f of g.querySelectorAll("iframe")) f.removeAttribute("src"); g.removeAttribute("data-key"); g.setAttribute("aria-hidden", "true"); g.inert = true; g.classList.add("leaving");
    for (const [k, v] of Object.entries({ top: o.top, left: o.left, width: o.w })) g.style.setProperty(k, v + "px");
    root.append(g); g.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "scale(0.97)" }], { duration: 180, easing: LEAVE, fill: "forwards" }).finished.catch(() => {}).then(() => g.remove());
  }
}

// count lets a number run to its new value.
export function count(n, to, show) {
  cancelAnimationFrame(n.run); const from = n.now ?? to; n.now = to;
  if (from === to || still.matches || document.hidden) { n.textContent = show(to); return; }
  const start = performance.now(), ms = 700;
  const step = (t) => { const p = Math.min(1, Math.max(0, (t - start) / ms)), v = from + (to - from) * (1 - (1 - p) ** 4); n.textContent = show(p === 1 ? to : v); if (p < 1) n.run = requestAnimationFrame(step); };
  n.run = requestAnimationFrame(step);
}

// glide scrolls the page, in the same rhythm as everything else.
export function glide(to, ms = 520) {
  const from = scrollY, most = document.documentElement.scrollHeight - innerHeight; to = Math.max(0, Math.min(to, most));
  if (still.matches || Math.abs(to - from) < 2) { scrollTo(0, to); return to; }
  const start = performance.now(); let stop = false; const off = () => { stop = true; };
  addEventListener("touchstart", off, { once: true, passive: true }); addEventListener("wheel", off, { once: true, passive: true });
  const step = (t) => { if (stop) return; const p = Math.min(1, Math.max(0, (t - start) / ms)); scrollTo(0, from + (to - from) * (1 - (1 - p) ** 4)); if (p < 1) requestAnimationFrame(step); };
  requestAnimationFrame(step); return to;
}

export const store = {
  get(k, or) { try { return JSON.parse(localStorage.getItem(k)) ?? or; } catch { return or; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* full, or a private window */ } },
};

let timer;
export function toast(text, action, act) {
  const box = document.getElementById("toast"); clearTimeout(timer);
  const hide = () => { const t = box.firstChild; if (!t) return; move(t, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(8px)" }], 160, { easing: LEAVE, fill: "forwards" }).finished.catch(() => {}).then(() => t.remove()); };
  const t = h("div", { class: "toast" }, h("span", { text }), action && h("button", { type: "button", class: "plain", text: action, onclick: () => { hide(); act(); } }));
  box.replaceChildren(t); move(t, [{ opacity: 0, transform: "translateY(12px)" }, { opacity: 1, transform: "none" }], 320); timer = setTimeout(hide, action ? 6000 : 3500);
}
