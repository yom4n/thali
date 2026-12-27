// A sheet comes up from the bottom, follows the finger, and goes down again. Back on the phone closes it.
import { h, move, GLIDE, LEAVE, still } from "./dom.js";

let open = null;
export const isOpen = () => !!open;

export function sheet(label, fill) {
  close(true);
  const body = h("div", { class: "sheet" }), grip = h("div", { class: "grip", "aria-hidden": "true" }), d = h("dialog", { "aria-label": label }, grip, body), me = { d, body, gone: false };
  document.body.append(d); fill(body, () => close()); d.showModal(); open = me; history.pushState({ ...history.state, sheet: true }, "");
  const wide = matchMedia("(min-width: 900px)").matches;
  move(d, wide ? [{ opacity: 0, transform: "translateY(16px) scale(0.985)" }, { opacity: 1, transform: "none" }] : [{ transform: "translateY(100%)" }, { transform: "none" }], wide ? 260 : 440);
  d.animate([{ opacity: 0 }, { opacity: 1 }], { duration: still.matches ? 0 : 260, pseudoElement: "::backdrop" });
  d.addEventListener("cancel", (e) => { e.preventDefault(); close(); });
  d.addEventListener("click", (e) => { if (e.target === d) close(); });
  drag(me, grip, body); return me;
}

// close takes it away. When the back button did it, the history is already right.
export function close(byBack) {
  const me = open; if (!me) return; open = null; me.gone = true;
  if (!byBack && history.state?.sheet) history.back();
  const d = me.d, wide = matchMedia("(min-width: 900px)").matches, from = getComputedStyle(d).transform;
  const ms = still.matches ? 0 : wide ? 160 : 240;
  d.animate([{ opacity: 1 }, { opacity: 0 }], { duration: ms, pseudoElement: "::backdrop", fill: "forwards" });
  d.animate(wide ? [{ opacity: 1 }, { opacity: 0, transform: "translateY(10px)" }] : [{ transform: from === "none" ? "translateY(0)" : from }, { transform: "translateY(100%)" }], { duration: ms, easing: LEAVE, fill: "forwards" }).finished.catch(() => {}).then(() => { d.close(); d.remove(); });
}

function drag(me, grip, body) {
  let y0 = 0, at = 0, last = 0, speed = 0, when = 0, on = false;
  const start = (y) => { y0 = y; at = 0; last = y; when = performance.now(); speed = 0; on = true; for (const a of me.d.getAnimations()) a.finish(); };
  const follow = (y) => { const t = performance.now(); speed = 0.7 * speed + 0.3 * ((y - last) / Math.max(1, t - when)); last = y; when = t; at = Math.max(0, y - y0); me.d.style.transform = `translateY(${at}px)`; me.d.style.setProperty("--dim", String(Math.max(0, 1 - at / me.d.offsetHeight))); };
  const end = () => { if (!on) return; on = false; if (at > me.d.offsetHeight * 0.32 || speed > 0.55 && at > 12) { close(); return; } const from = at; me.d.style.transform = ""; me.d.style.removeProperty("--dim"); if (from) me.d.animate([{ transform: `translateY(${from}px)` }, { transform: "none" }], { duration: 300, easing: GLIDE }); };
  grip.addEventListener("pointerdown", (e) => { grip.setPointerCapture(e.pointerId); start(e.clientY); }); grip.addEventListener("pointermove", (e) => on && follow(e.clientY)); for (const k of ["pointerup", "pointercancel"]) grip.addEventListener(k, end);
  // pulling the content down at its top closes it as well
  body.addEventListener("touchstart", (e) => { y0 = e.touches[0].clientY; on = false; }, { passive: true });
  body.addEventListener("touchmove", (e) => { const y = e.touches[0].clientY; if (!on) { if (body.scrollTop > 0 || y - y0 < 8 || e.target.closest("input, .chart") || me.gone) { if (y < y0) y0 = y; return; } start(y); } if (e.cancelable) e.preventDefault(); follow(y); }, { passive: false });
  body.addEventListener("touchend", end); body.addEventListener("touchcancel", end);
}

// pills are a choice of few. The mark slides to what is chosen.
export function pills(label, list, chosen, pick) {
  const thumb = h("span", { class: "thumb", "aria-hidden": "true" }), n = h("div", { class: "pills", role: "group", "aria-label": label, vars: { "--of": list.length } }, thumb);
  const set = (id) => { list.forEach(([k], i) => { n.children[i + 1].setAttribute("aria-pressed", String(k === id)); if (k === id) thumb.style.setProperty("--at", i); }); thumb.hidden = !list.some(([k]) => k === id); };
  for (const [k, text] of list) n.append(h("button", { type: "button", text, onclick: () => { set(k); pick(k); } }));
  set(chosen); n.set = set; return n;
}
