import { h, icon, move, toast, LEAVE, still } from "./dom.js";
import { call, get, kept, listen, outbox } from "./api.js";
import { today, dayName } from "./words.js";
import { Day } from "./day.js";
import { Composer } from "./composer.js";
import { trends } from "./trends.js";
import { settings } from "./settings.js";
import { usageButton, usagePage } from "./usage.js";
import { close, isOpen } from "./sheet.js";

const top = document.getElementById("top"), main = document.getElementById("main"), dock = document.getElementById("dock");
const app = { view: "", online: true };
const read = () => { const [, a, b] = location.hash.split("/"); return a === "trends" || a === "settings" || a === "usage" ? [a] : ["day", /^\d{4}-\d\d-\d\d$/.test(a || "") ? a : b || today()]; };

// go opens a page. The address says where you are, so that back works and a page can be opened again.
app.go = (view, day) => { const to = view === "day" ? (day && day !== today() ? "#/" + day : "#/") : "#/" + view; if (location.hash === to || !location.hash && to === "#/") { show(...read()); return; } history.pushState({}, "", to); show(...read()); };
app.dayChanged = (day) => { if (app.view !== "day") return; const to = day === today() ? "#/" : "#/" + day; if ((location.hash || "#/") !== to) history.replaceState(history.state, "", to); title.day.textContent = dayName(day); title.pick.value = day; title.pick.max = today(); };
app.connected = (yes, e) => { if (yes === app.online) { if (yes) app.composer?.deliver(); return; } app.online = yes; document.body.classList.toggle("lost", !yes); if (!yes) toast(e?.message || "No connection to your server."); else app.composer?.deliver(); clearTimeout(app.retry); if (!yes) app.retry = setTimeout(function again() { if (app.online) return; if (!document.hidden) app.day.refresh(); app.retry = setTimeout(again, 6000); }, 4000); };

const title = { day: h("span"), pick: h("input", { type: "date", tabindex: -1, "aria-hidden": "true", onchange: () => title.pick.value && app.day.open(title.pick.value) }) };
const gem = usageButton({ read: () => get("/api/usage"), open: () => app.go("usage") }); // how much of the Gemini key is left
const usage = (root) => { root.replaceChildren(); const page = usagePage(root, { read: () => get("/api/usage"), write: (body) => call("PUT", "/api/usage", body) }); app.leave = page.close; };
const heads = {
  day: () => [h("h1", { class: "date" }, h("button", { type: "button", class: "pick", onclick: () => { try { title.pick.showPicker(); } catch { title.pick.focus(); } } }, title.day, h("span", { class: "sr", text: ", choose another day" }), icon("open")), title.pick), app.day.mini, gem, h("button", { type: "button", class: "round", "aria-label": "Over time", onclick: () => app.go("trends") }, icon("trends")), h("button", { type: "button", class: "round", "aria-label": "Settings", onclick: () => app.go("settings") }, icon("settings"))],
  trends: () => [back(), h("h1", { text: "Over time" }), gem], settings: () => [back(), h("h1", { text: "Settings" }), gem], usage: () => [back(), h("h1", { text: "Gemini usage" })],
};
const back = () => h("button", { type: "button", class: "round", "aria-label": "Back to the day", onclick: () => app.go("day", app.day.day) }, icon("back"));

function show(view, day) {
  if (view === app.view) { if (view === "day") { if (day !== app.day.day) app.day.open(day); else app.day.refresh(); } return; }
  const deeper = app.view === "day", first = !app.view; app.view = view;
  const swap = () => {
    app.leave?.(); app.leave = null;
    scrollTo(0, 0); document.body.classList.toggle("writing", view === "day"); main.classList.toggle("alone", view !== "day"); dock.hidden = view !== "day"; top.replaceChildren(...heads[view]());
    if (view === "day") { main.replaceChildren(app.day.node); if (day !== app.day.day) app.day.open(day, { slide: false }); else { app.dayChanged(day); app.day.drawWeek(); const have = kept.get(day); if (have) app.day.show(have, { still: true }); app.day.refresh(); } } else ({ trends, settings, usage })[view](main, app);
    if (!first && !still.matches) for (const n of view === "day" ? [top, main, dock] : [top]) move(n, [{ opacity: 0, transform: `translateX(${deeper ? 22 : -22}px)` }, { opacity: 1, transform: "none" }], 380);
  };
  if (first || still.matches) { swap(); return; }
  Promise.all([top, main, dock].map((n) => n.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateX(${deeper ? -14 : 14}px)` }], { duration: 110, easing: LEAVE }).finished.catch(() => {}))).then(swap);
}

app.day = new Day(main, app); app.composer = new Composer(dock, app);
addEventListener("popstate", () => { if (isOpen()) { close(true); return; } show(...read()); });
if (history.state?.sheet) history.replaceState({}, ""); show(...read());

// Another device wrote something down, or this one woke up, perhaps on another day.
let was = today();
listen((what) => { gem.poke(); const now = today(); if (what === "woke") { app.composer.deliver(); if (now !== was && app.day.day === was) { was = now; if (app.view === "day") app.day.open(now); return; } was = now; } if (what === "settings" || what === "woke" || what === app.day.day) { if (app.view === "day") app.day.refresh(); } else if (/^\d{4}/.test(what)) { app.day.asked = ""; if (app.view === "day") app.day.drawWeek(); } });
if (outbox.all().length) app.composer.deliver();

// A new version is taken over while nobody looks.
if ("serviceWorker" in navigator) { const had = !!navigator.serviceWorker.controller; navigator.serviceWorker.register("/sw.js").then((r) => document.addEventListener("visibilitychange", () => { if (!document.hidden) r.update().catch(() => {}); })).catch(() => {}); let fresh = false; navigator.serviceWorker.addEventListener("controllerchange", () => { fresh = had; }); document.addEventListener("visibilitychange", () => { if (document.hidden && fresh && !isOpen() && !document.querySelector("textarea").value) location.reload(); }); }

