// One food: how much of it, what is in it, and putting it right.
import { h, icon, count, move, toast } from "./dom.js";
import { get, call } from "./api.js";
import { MEALS, KEYS, NAMES, whole, num, qty, at, logged } from "./words.js";
import { sheet, pills } from "./sheet.js";

const FIRST = ["p", "c", "f", "fib"], REST = ["sug", "sat", "na", "k", "ca", "fe", "mg", "zn", "va", "vc", "vd", "b12", "fol"];
const plain = { katori: "katori", serving: "serving", tbsp: "tablespoon", tsp: "teaspoon" };
const one = (u) => plain[u] || u;

export function openItem(app, i, e, wrong) {
  const day = app.day;
  if (i.state === "look") { toast("It is being looked up. This takes a few seconds."); return; }
  sheet(i.name || i.raw, (body, close) => (i.state === "ask" || wrong ? choose(body, close) : edit(body, close)));

  // which food is it?
  function choose(body, close, back) {
    const list = h("div", { class: "found" }), input = h("input", { type: "search", name: "search", placeholder: "Search 5,900 foods", "aria-label": "Search foods", autocomplete: "off", enterkeyhint: "search" });
    const take = async (id) => { close(); await day.change("PATCH", "/api/item/" + i.id, { food: id }); };
    const draw = (l) => { list.replaceChildren(...l.map((f, n) => { const b = h("button", { type: "button", onclick: () => take(f.id) }, h("span", { text: f.name }, h("small", { text: f.per })), h("span", { class: "n num", text: `${whole(f.kcal)} kcal` })); move(b, [{ opacity: 0, transform: "translateY(6px)" }, { opacity: 1, transform: "none" }], 260, { delay: Math.min(n, 8) * 20 }); return b; })); if (!l.length) list.replaceChildren(h("p", { class: "empty", text: "Nothing like that in the table. Enter its numbers below." })); };
    let timer, turn = 0; const look = async (q) => { const my = ++turn; try { const l = await get("/api/foods?q=" + encodeURIComponent(q)); if (my === turn) draw(l.map((f) => { const u = f.units[0] || ["serving", 100]; return { id: f.id, name: f.name, per: `1 ${one(u[0])}, ${num(u[1])} g`, kcal: at(f.per, "kcal") * u[1] / 100 }; })); } catch (err) { if (my === turn) list.replaceChildren(h("p", { class: "empty", text: err.message })); } };
    input.addEventListener("input", () => { clearTimeout(timer); const q = input.value.trim(); if (q) timer = setTimeout(() => look(q), 120); else start(); });
    const start = () => { turn++; if (i.options?.length) draw(i.options); else look(i.raw || i.name); };
    body.replaceChildren(h("div", { class: "title" }, h("h2", { text: i.state === "ask" ? `What is “${i.raw}”?` : `Instead of ${i.name}` })), h("div", { class: "search" }, icon("search"), input), list,
      h("div", { class: "ends" }, h("button", { type: "button", class: "line", text: "Enter its numbers", onclick: () => own(body, close, () => choose(body, close, back)) }), back ? h("button", { type: "button", class: "plain", text: "Back", onclick: back }) : h("button", { type: "button", class: "plain", text: "Remove it", onclick: () => remove(close) })));
    start();
  }

  // numbers from a pack or a menu
  function own(body, close, back) {
    const f = (name, label, mode = "decimal", more = {}) => h("label", {}, h("span", { text: label }), h("input", { class: "in", name, inputmode: mode, autocomplete: "off", ...more })), say = h("p", { class: "small bad", role: "alert" });
    const form = h("form", { class: "sheet-form", novalidate: true, onsubmit: async (ev) => {
      ev.preventDefault(); const x = Object.fromEntries(new FormData(form)), n = (k) => (x[k].trim() === "" ? undefined : Number(x[k].replace(",", ".")));
      try { const food = await call("POST", "/api/foods", { name: x.name, unit: x.unit, grams: n("grams"), kcal: n("kcal"), p: n("p"), c: n("c"), f: n("f"), fib: n("fib"), sug: n("sug"), na: n("na") }); close(); await day.change("PATCH", "/api/item/" + i.id, { food: food.id, qty: i.qty > 0 && i.unit !== "g" ? i.qty : 1, unit: x.unit }); toast(`${food.name} is known from now on`); } catch (err) { say.textContent = err.message; form.querySelector(":placeholder-shown, input")?.focus(); } } },
      f("name", "Name", "text", { value: (i.raw || i.name).replace(/^./, (c) => c.toUpperCase()), maxlength: 60 }), h("div", { class: "grid2" }, h("label", {}, h("span", { text: "The numbers are for one" }), h("select", { class: "in", name: "unit" }, ["serving", "piece", "katori", "bowl", "plate", "glass", "cup", "scoop", "packet", "slice"].map((u) => h("option", { value: u, text: one(u) })))), f("grams", "which weighs, in g")),
      h("div", { class: "grid2" }, f("kcal", "Calories, kcal"), f("p", "Protein, g"), f("c", "Carbs, g"), f("f", "Fat, g"), f("fib", "Fibre, g, if known"), f("na", "Sodium, mg, if known")), h("input", { type: "hidden", name: "sug", value: "" }), say,
      h("div", { class: "ends" }, h("button", { type: "submit", class: "solid", text: "Save this food" }), h("button", { type: "button", class: "plain", text: "Back", onclick: back })));
    for (const c of form.children) c.style.marginBottom = "12px"; body.replaceChildren(h("h2", { text: "Its numbers" }), h("p", { class: "muted", text: "They are on the pack or the menu. Next time it is known by its name." }), form); body.scrollTop = 0;
  }

  async function remove(close) { close(); await day.change("DELETE", "/api/item/" + i.id, undefined, { text: `${i.name || i.raw} removed`, path: `/api/item/${i.id}/back` }); }

  // how much, and what is in it
  async function edit(body, close) {
    let food = null; const v = { qty: i.qty, unit: i.unit, grams: i.grams }, per = i.n.map((x) => (x === null || !i.grams ? null : x / i.grams)); let timer, first = true;
    const kcal = h("span", { class: "n num" }), amount = h("input", { type: "text", inputmode: "decimal", name: "amount", "aria-label": "Amount", class: "num", value: qty(v.qty), onfocus: () => { amount.value = String(v.qty); amount.select(); }, onblur: () => { amount.value = qty(v.qty); }, oninput: () => { const n = Number(amount.value.replace(",", ".")); if (n > 0 && n <= 5000) { v.qty = n; again(); } } });
    const facts = h("dl", { class: "facts" }), cells = {}; for (const k of [...FIRST, ...REST]) { cells[k] = h("dd", { class: "num" }); facts.append(h("div", { class: FIRST.includes(k) ? "" : "less" }, h("dt", {}, FIRST.includes(k) && h("i", { vars: { "--hue": `var(--${k})` } }), NAMES[k][0]), cells[k])); }
    const units = h("div", { class: "wrap", role: "group", "aria-label": "Unit" }), weigh = h("input", { class: "in few num", type: "text", inputmode: "decimal", name: "weight", onchange: () => { const g = Number(weigh.value.replace(",", ".")); if (!(g > 0 && g <= 2000)) { show(); return; } send({ qty: v.qty, unit: v.unit, weigh: g }); const u = food?.units.find((x) => x[0] === v.unit); if (u) u[1] = g; again(true); toast(`Remembered: 1 ${one(v.unit)} is ${num(g)} g`); } }), weighSay = h("span"), weighRow = h("label", { class: "row" }, weighSay, weigh);
    const each = () => (v.unit === "g" || v.unit === "ml" ? 1 : i.said && v.unit === i.unit ? i.grams / i.qty : food?.units.find((x) => x[0] === v.unit)?.[1] ?? i.grams / i.qty);
    const step = () => (v.unit === "g" || v.unit === "ml" ? (v.qty >= 100 ? 25 : 10) : v.qty >= 10 ? 1 : 0.5);
    const bump = (s) => { const d = step(), n = Math.round((s > 0 ? Math.floor(v.qty / d + 1e-6) + 1 : Math.ceil(v.qty / d - 1e-6) - 1) * d * 100) / 100; if (n <= 0 || n > 5000) return; v.qty = n; amount.value = qty(n); move(amount, [{ transform: `translateY(${s * 7}px)`, opacity: 0.3 }, { transform: "none", opacity: 1 }], 240); again(); };
    const show = () => { count(kcal, (per[0] || 0) * v.grams, (x) => `${whole(x)} kcal`); for (const k of [...FIRST, ...REST]) { const x = per[KEYS.indexOf(k)]; if (x === null) { cells[k].textContent = "not known"; continue; } if (first) cells[k].textContent = `${num(x * v.grams)} ${NAMES[k][1]}`; else count(cells[k], x * v.grams, (y) => `${num(y)} ${NAMES[k][1]}`); cells[k].now = x * v.grams; }
      first = false; const loose = v.unit === "g" || v.unit === "ml"; weighRow.hidden = loose || !food; weighSay.textContent = `1 ${one(v.unit)} weighs, in g`; if (document.activeElement !== weigh) weigh.value = num(each()).replace(/,/g, ""); for (const b of units.children) b.setAttribute("aria-pressed", String(b.dataset.u === v.unit)); };
    const send = (x) => { clearTimeout(timer); timer = null; day.change("PATCH", "/api/item/" + i.id, x); };
    const again = (quiet) => { v.grams = v.qty * each(); show(); if (!quiet) { clearTimeout(timer); timer = setTimeout(() => send({ qty: v.qty, unit: v.unit }), 350); } };
    const drawUnits = () => { const list = [...(food?.units.map((u) => u[0]) || [])]; if (!list.includes(v.unit)) list.unshift(v.unit); if (!list.includes("g")) list.push("g"); units.replaceChildren(...list.map((u) => h("button", { type: "button", "data-u": u, text: one(u), "aria-pressed": String(u === v.unit), onclick: () => { if (u === v.unit) return; const g = v.grams; v.unit = u; v.qty = u === "g" || u === "ml" ? Math.round(g) : Math.max(0.5, Math.round((g / each()) * 2) / 2); amount.value = qty(v.qty); again(); } }))); };
    const from = h("details", {}, h("summary", { text: "Where these numbers come from" }), h("p", { class: "small" }));
    const time = h("input", { class: "in few", type: "time", name: "time", "aria-label": "Eaten at", value: e.at || "", onchange: () => day.change("PATCH", "/api/entry/" + e.id, { at: time.value }) });
    body.replaceChildren(h("div", { class: "title" }, h("h2", { text: i.name }), kcal),
      i.state === "near" && h("div", { class: "hello" }, h("span", { class: "small", text: `You wrote “${i.raw}”.` }), h("button", { type: "button", class: "plain small", text: "This is right", onclick: () => { close(); day.change("PATCH", "/api/item/" + i.id, { known: true }); } })) || "",
      h("div", { class: "step" }, h("button", { type: "button", "aria-label": "Less", onclick: () => bump(-1) }, icon("minus")), amount, h("button", { type: "button", "aria-label": "More", onclick: () => bump(1) }, icon("plus"))), units, weighRow, facts, from,
      h("div", {}, h("p", { class: "small muted", text: `You wrote “${e.text}” at ${logged(e.logged)}.` }), h("div", { class: "row" }, h("span", { text: "Eaten at" }), time), pills("Meal", MEALS, e.meal, (m) => { e.meal = m; day.change("PATCH", "/api/entry/" + e.id, { meal: m }); })),
      h("div", { class: "ends" }, h("button", { type: "button", class: "line", text: "It was something else", onclick: () => { clearTimeout(timer); choose(body, close, () => edit(body, close)); body.scrollTop = 0; } }), h("button", { type: "button", class: "plain", text: "Remove", onclick: () => { clearTimeout(timer); remove(close); } })));
    drawUnits(); show();
    if (!i.food) { from.lastChild.replaceChildren(...(i.web ? ["Found with a Google search", ...i.web.sites.flatMap((s, n) => [n ? ", " : ": ", h("a", { href: s.url, target: "_blank", rel: "noreferrer", text: s.title })]), "."] : ["An estimate from the AI’s memory."]), " It is only kept as a food when you say that it is right."); return; }
    try { food = await get("/api/food/" + encodeURIComponent(i.food)); from.lastChild.textContent = `${food.source}.${food.made ? ` ${food.made}.` : ""}${i.guess ? " It is an estimate. If you have the pack or the menu, choose “It was something else” and enter its numbers." : ""}`; drawUnits(); show(); } catch { from.lastChild.textContent = "Your server does not answer at the moment."; }
  }
}
