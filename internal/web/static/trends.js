// The last week or month, against the targets.
import { h, move, store } from "./dom.js";
import { get } from "./api.js";
import { KEYS, NAMES, at, whole, num, today, shift, dateOf, dayName } from "./words.js";
import { pills } from "./sheet.js";

export function trends(root, app) {
  let span = store.get("span", 7); const box = h("div");
  root.replaceChildren(pills("How long", [[7, "7 days"], [30, "30 days"]], span, (s) => { span = s; store.set("span", s); load(true); }), box); load();

  async function load(slide) {
    const to = today(), from = shift(to, 1 - span), keep = `trend-${span}`; let x = store.get(keep); if (x && x.to === to) draw(x, slide);
    try { const y = { ...(await get(`/api/days?from=${from}&to=${to}`)), from, to }; if (JSON.stringify(y) !== JSON.stringify(x) || !box.children.length) { store.set(keep, y); draw(y, slide && !x); } app.connected(true); } catch (e) { app.connected(false, e); if (!x) box.replaceChildren(h("p", { class: "empty", text: "No connection to your server. It is tried again." })); }
  }

  function draw({ days, targets: t, needs, from }, slide) {
    const list = [...Array(span)].map((_, i) => { const d = shift(from, i); return days.find((x) => x.day === d) || { day: d, sum: null }; }), full = days.filter((d) => d.meals >= 2 && d.day !== today()), of = full.length ? full : days, mean = (k) => of.reduce((s, d) => s + (at(d.sum, k) || 0), 0) / of.length;
    if (!days.length) { box.replaceChildren(h("p", { class: "empty", text: "Nothing is written down in this time yet. After a few days you see here how you eat." })); return; }
    const said = full.length ? `The average of ${full.length === 1 ? "1 day" : `${full.length} days`} with at least two meals. Today is not in it.` : "The average of the days written down so far.";
    const low = needs.filter((n) => !n.most).map((n) => ({ ...n, have: mean(n.key), part: mean(n.key) / n.goal, known: of.reduce((s, d) => s + d.known[KEYS.indexOf(n.key)], 0) / of.length })).sort((a, b) => a.part - b.part), salt = mean("na");
    const cards = [h("section", { class: "card" }, h("h2", { text: "On an average day" }), h("p", { class: "small", text: said }), h("div", { class: "stats" }, [["kcal", "kcal"], ["p", "g protein"], ["fib", "g fibre"]].map(([k, name]) => h("div", {}, h("strong", { class: "num", text: whole(mean(k)) }), h("span", { text: `${name}, of ${whole(k === "kcal" ? t.kcal : t[k])}` }))))),
      chart("Calories", "kcal", t.kcal, "var(--bar)", list), chart("Protein", "p", t.p, "var(--p)", list),
      h("section", { class: "card" }, h("h2", { text: "Vitamins and minerals" }), h("p", { class: "small", text: "What you get least of comes first, as a share of what India's nutrition institute recommends." }), h("div", { class: "needs", vars: { "margin-top": "8px" } }, low.map((n) => h("div", { class: "need" }, h("span", { text: NAMES[n.key][0] }), h("span", { class: "meter", "aria-hidden": "true" }, h("i", { vars: { "--level": Math.min(1, n.part) } })), h("span", { class: "small muted num", text: `${n.known < 0.8 ? "at least " : ""}${num(n.have)} of ${num(n.goal)} ${NAMES[n.key][1]}` })))), h("p", { class: "small muted", text: salt > 2000 ? `Sodium is ${whole(salt)} mg a day. Below 2,000 mg is recommended.` : `Sodium is ${whole(salt)} mg a day, below the limit of 2,000 mg.` })),
      table(list)];
    box.replaceChildren(...cards); box.style.marginTop = "12px"; cards.forEach((c, i) => move(c, [{ opacity: slide ? 0.2 : 0, transform: slide ? "translateX(18px)" : "translateY(14px)" }, { opacity: 1, transform: "none" }], 420, { delay: i * 45 }));
    box.querySelectorAll(".col i").forEach((n) => { const i = Number(n.dataset.i); move(n, [{ transform: "scaleY(0)" }, { transform: "none" }], 560, { delay: 120 + i * (260 / span) }); });
  }

  function chart(name, key, goal, hue, list) {
    const u = NAMES[key][1], top = Math.max(goal * 1.15, ...list.map((d) => at(d.sum, key) || 0)) * 1.04, tip = h("p", { class: "tip num", role: "status" }), say = (d) => { tip.textContent = `${dayName(d.day)}: ${d.sum ? `${whole(at(d.sum, key))} ${u}` : "nothing written down"}`; }, rest = () => { tip.textContent = "Tap a column to open that day."; }; rest();
    const every = span > 7 ? 5 : 1; const line = document.createElementNS("http://www.w3.org/2000/svg", "svg"), l = document.createElementNS("http://www.w3.org/2000/svg", "line"); for (const [a, b] of [["x1", "0"], ["x2", "100%"], ["y1", "1"], ["y2", "1"], ["stroke-width", "1.5"], ["stroke-dasharray", "6 4"]]) l.setAttribute(a, b); line.append(l);
    return h("section", { class: "card" }, h("h2", { text: name }), h("div", { class: "chart", vars: { "--hue": hue } }, h("div", { class: "cols" }, list.map((d, i) => h("button", { type: "button", class: "col", "aria-current": d.day === today() ? "date" : null, onpointerenter: () => say(d), onfocus: () => say(d), onpointerleave: rest, onclick: () => app.go("day", d.day) }, h("i", { "data-i": i, vars: { "--level": (at(d.sum, key) || 0) / top } }), (span - 1 - i) % every === 0 && h("small", { class: "num", text: span > 7 ? dateOf(d.day).getDate() : dateOf(d.day).toLocaleDateString("en-IN", { weekday: "short" }) }), h("span", { class: "sr", text: ` ${dayName(d.day)}, ${d.sum ? `${whole(at(d.sum, key))} ${u}` : "nothing written down"}` })))), h("div", { class: "goal", vars: { "--level": goal / top } }, line, h("span", { class: "num", text: `target ${whole(goal)} ${u}` }))), tip);
  }

  function table(list) { const k = ["kcal", "p", "c", "f", "fib"]; return h("details", { class: "card" }, h("summary", { text: "The same as a table" }), h("table", {}, h("thead", {}, h("tr", {}, h("th", { scope: "col", text: "Day" }), k.map((x) => h("th", { scope: "col", text: NAMES[x][0] === "Energy" ? "kcal" : NAMES[x][0] })))), h("tbody", {}, [...list].reverse().filter((d) => d.sum).map((d) => h("tr", {}, h("td", { text: dayName(d.day) }), k.map((x) => h("td", { class: "num", text: whole(at(d.sum, x)) }))))))); }
}
