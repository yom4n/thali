// One day: the plate that fills, and the meals.
import { h, icon, flip, count, move, glide, store, toast, GLIDE, LEAVE, still } from "./dom.js";
import { get, call, kept, older } from "./api.js";
import { MEALS, MACROS, NAMES, at, whole, num, amount, clock, logged, today, shift, dateOf, dayName, mealName } from "./words.js";
import { openItem } from "./item.js";

const HELP = { fib: "Rajma, lobia, oats and guava have a lot.", fe: "Palak, soya chunks, lobia and rajma have a lot.", ca: "Paneer, milk, curd and cheese have a lot.", mg: "Palak, soya chunks, oats and lobia have a lot.", zn: "Mutton, chicken, oats and paneer have a lot.", k: "Palak, soya chunks, lobia and coconut water have a lot.", va: "Gajar, palak, sweet potato and kaddu have a lot.", vc: "Guava, papaya, orange and shimla mirch have a lot.", vd: "Sunlight makes most of it. Fish and eggs have some.", b12: "Fish, mutton, milk and eggs have it. Plants do not.", fol: "Palak, chana and moong have a lot.", na: "Mostly salt: pickle, papad, namkeen, instant noodles." };

export class Day {
  constructor(root, app) { this.root = root; this.app = app; this.day = today(); this.shown = ""; this.build(); }

  build() {
    this.week = h("div", { class: "week", role: "group", "aria-label": "Days of this week" });
    this.eaten = h("strong", { class: "num" }); this.left = h("strong", { class: "num" }); this.leftSay = h("span", { class: "muted small" }); this.goalSay = h("span", { class: "muted small" }); this.track = h("i");
    this.bowls = MACROS.map(([k, name]) => { const wave = document.createElementNS("http://www.w3.org/2000/svg", "svg"), p = document.createElementNS("http://www.w3.org/2000/svg", "path"); wave.setAttribute("viewBox", "0 0 300 8"); wave.setAttribute("preserveAspectRatio", "none"); p.setAttribute("d", "M0 4" + "Q12.5 0 25 4T50 4".repeat(1) + "T75 4T100 4T125 4T150 4T175 4T200 4T225 4T250 4T275 4T300 4V8H0Z"); wave.append(p);
      const bowl = h("div", { class: "bowl", "aria-hidden": "true" }, h("div", { class: "fill" }, wave)), v = h("strong", { class: "num" }), of = h("span");
      return { k, bowl, v, of, tiny: h("span", { class: "tiny", vars: { "--hue": `var(--${k})` } }, h("i")), node: h("div", { class: "katori", vars: { "--hue": `var(--${k})` } }, bowl, v, h("span", { text: name }), of) }; });
    this.mini = h("button", { type: "button", class: "mini", "aria-label": "Up to the plate", tabindex: -1, onclick: () => glide(0) }, this.bowls.map((b) => b.tiny));
    this.moreSay = h("span"); this.needs = h("div", { class: "needs", id: "needs", hidden: true });
    this.more = h("button", { type: "button", class: "more", "aria-expanded": "false", "aria-controls": "needs", onclick: () => this.unfold() }, this.moreSay, icon("open"));
    this.hello = h("div", { class: "hello", "data-key": "hello", hidden: true }, h("span", { class: "small", text: "These targets are only an example." }), h("button", { type: "button", class: "plain small", text: "Set yours", onclick: () => this.app.go("settings") }));
    this.plate = h("section", { class: "plate", "data-key": "plate", "aria-label": "What this day adds up to" },
      h("div", { class: "kcal" }, h("div", {}, this.eaten, this.goalSay), h("div", { class: "left" }, this.left, this.leftSay)),
      h("div", { class: "track", "aria-hidden": "true" }, this.track), h("div", { class: "katoris" }, this.bowls.map((b) => b.node)), this.more, this.needs);
    this.meals = h("div", { class: "meals", "data-key": "meals" });
    this.node = h("div", { class: "day" }, h("div", { class: "side" }, this.week, this.plate, this.hello), this.meals);
    this.root.replaceChildren(this.node); this.swipe(this.meals, (d) => this.step(d)); this.swipe(this.week, (d) => this.open(shift(this.day, 7 * d) > today() ? today() : shift(this.day, 7 * d)), true);
    new IntersectionObserver(([x]) => { const away = !x.isIntersecting && x.boundingClientRect.top < 0; document.body.classList.toggle("scrolled", away); this.mini.tabIndex = away ? 0 : -1; }, { rootMargin: "-60px 0px 0px" }).observe(this.plate.querySelector(".katoris"));
    if (matchMedia("(min-width: 900px)").matches || store.get("needs", false)) this.unfold(true, true);
  }

  unfold(yes = this.needs.hidden, quiet) {
    const change = () => { this.needs.hidden = !yes; this.more.setAttribute("aria-expanded", String(yes)); };
    if (quiet) { change(); return; }
    store.set("needs", yes); flip(this.node, change); if (yes) [...this.needs.children].forEach((n, i) => move(n, [{ opacity: 0, transform: "translateY(-6px)" }, { opacity: 1, transform: "none" }], 300, { delay: i * 22 }));
  }

  // open shows a day. The plate changes in place, and the meals of the other day slide in from its side.
  open(day, { slide = true, from = 0 } = {}) {
    if (day > today()) day = today();
    const dir = Math.sign(dateOf(day) - dateOf(this.day)); this.day = day; this.shown = ""; this.app.dayChanged(day); this.drawWeek();
    const draw = () => { const have = kept.get(day); if (have) this.show(have, { still: true }); else { this.meals.replaceChildren(...MEALS.map(([, name]) => h("section", { class: "meal" }, h("header", {}, h("h2", { text: name })), h("div", { class: "entry item", "aria-hidden": "true" })))); } this.refresh(); };
    if (!dir || !slide || still.matches) { draw(); return; }
    const w = Math.min(this.meals.offsetWidth, 420);
    this.meals.animate([{ transform: `translateX(${from}px)`, opacity: 1 - Math.min(0.5, Math.abs(from) / w) }, { transform: `translateX(${-dir * w * 0.45}px)`, opacity: 0 }], { duration: 130, easing: LEAVE }).finished.catch(() => {}).then(() => { if (this.day !== day) return; draw(); this.meals.animate([{ transform: `translateX(${dir * w * 0.4}px)`, opacity: 0 }, { transform: "none", opacity: 1 }], { duration: 420, easing: GLIDE }); });
  }
  step(n) { const to = shift(this.day, n); if (to > today()) return false; this.open(to); return true; }

  async refresh() {
    const day = this.day;
    try { const v = await get("/api/day?d=" + day); kept.put(v); this.app.connected(true); if (day === this.day) this.show(v); } catch (e) { if (day !== this.day) return; this.app.connected(false, e); if (!this.data || this.data.day !== day) this.show({ day, meals: MEALS.map(([id]) => ({ id, entries: [], sum: [] })), sum: [], known: [], targets: this.data?.targets || store.get("targets", { kcal: 2000, p: 75, c: 265, f: 65, fib: 30, set: true }), needs: this.data?.needs || [] }, { still: true }); }
    clearTimeout(this.again); if (this.data?.meals.some((m) => m.entries.some((x) => x.items.some((i) => i.state === "look")))) this.again = setTimeout(() => this.refresh(), 4000);
  }

  // show draws a day as the server sees it.
  show(v, { still: quick, arriving } = {}) {
    if (older(v, this.data)) return; const same = JSON.stringify({ ...v, rev: 0 }); if (same === this.shown) { this.data = v; return; } this.shown = same; const before = this.data; this.data = v; store.set("targets", v.targets);
    this.fill(v, before?.day === v.day ? before : null);
    const draw = () => { this.hello.hidden = v.targets.set; this.meals.replaceChildren(...v.meals.map((m) => this.meal(m))); };
    if (quick) draw(); else flip(this.node, draw, { quiet: arriving });
    this.markWeek(v.day, at(v.sum, "kcal") || 0, v.targets.kcal);
  }

  fill(v, before) {
    const t = v.targets, k = at(v.sum, "kcal") || 0, left = t.kcal - k; count(this.eaten, k, whole); count(this.left, Math.abs(left), whole);
    this.leftSay.textContent = left >= 0 ? "kcal left" : "kcal over"; this.goalSay.textContent = `of ${whole(t.kcal)} kcal`; this.track.style.setProperty("--level", Math.min(1, k / t.kcal));
    for (const b of this.bowls) { const g = at(v.sum, b.k) || 0, of = t[b.k], was = before ? at(before.sum, b.k) || 0 : null; count(b.v, g, (x) => `${whole(x)} g`); b.of.textContent = g > of * 1.02 && b.k !== "p" && b.k !== "fib" ? `${whole(g - of)} g over` : `of ${whole(of)} g`; const level = of ? Math.min(1, g / of) : 0; b.bowl.style.setProperty("--level", level); b.tiny.style.setProperty("--level", level);
      if (was !== null && g - was > 0.5 && !still.matches) { b.bowl.classList.remove("pouring"); void b.bowl.offsetWidth; b.bowl.classList.add("pouring"); setTimeout(() => b.bowl.classList.remove("pouring"), 1400); } }
    const good = v.needs.filter((n) => !n.most), got = good.filter((n) => (at(v.sum, n.key) || 0) >= n.goal * 0.97).length; this.moreSay.textContent = good.length ? `Vitamins and minerals: ${got} of ${good.length} reached` : "Vitamins and minerals";
    const rows = v.needs.map((n) => { const have = at(v.sum, n.key) || 0, i = ["kcal", "p", "c", "f", "fib", "sug", "sat", "na", "k", "ca", "fe", "mg", "zn", "va", "vc", "vd", "b12", "fol"].indexOf(n.key), part = k > 0 && (v.known[i] ?? 1) < 0.8, [name, u] = NAMES[n.key]; return { ...n, name, text: `${part ? "at least " : ""}${num(have)} of ${num(n.goal)} ${u}`, level: Math.min(1, have / n.goal), over: n.most && have > n.goal }; });
    if (this.needs.children.length !== rows.length) this.needs.replaceChildren(...rows.map((r) => { const hint = h("p", { class: "hint small muted", hidden: true, text: HELP[r.key] }); const n = h("div", { class: "need", role: "button", tabindex: 0, "aria-expanded": "false" }, h("span", { text: r.name }), h("span", { class: "meter", "aria-hidden": "true" }, h("i")), h("span", { class: "small muted num has" }), hint); const tap = () => flip(this.node, () => { hint.hidden = !hint.hidden; n.setAttribute("aria-expanded", String(!hint.hidden)); }); n.addEventListener("click", tap); n.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); tap(); } }); n.dataset.key = "need-" + r.key; return n; }));
    rows.forEach((r, i) => { const n = this.needs.children[i]; n.children[1].classList.toggle("over", !!r.over); n.children[1].firstChild.style.setProperty("--level", r.level); n.children[2].textContent = r.over ? `${r.text}, too much` : r.text; });
  }

  meal(m) {
    const k = at(m.sum, "kcal") || 0;
    return h("section", { class: "meal", "data-key": "meal-" + m.id, id: "meal-" + m.id }, h("header", {}, h("h2", { text: mealName(m.id) }), m.entries.length ? h("span", { class: "num", text: `${whole(k)} kcal, ${whole(at(m.sum, "p") || 0)} g protein` }) : ""),
      m.entries.length ? m.entries.map((e) => h("div", { class: "entry", "data-key": "entry-" + e.id }, h("span", { class: "when num", text: e.at ? clock(e.at) : `Written down at ${logged(e.logged)}` }), e.items.flatMap((i) => this.item(i, e, m.id)))) : h("button", { type: "button", class: "none", "data-key": "none-" + m.id, onclick: () => this.app.composer.write(m.id) }, "Nothing yet", h("span", { class: "sr", text: `, write down ${mealName(m.id).toLowerCase()}` })));
  }
  item(i, e, meal) {
    const look = i.state === "look", ask = i.state === "ask", near = i.state === "near";
    const row = h("button", { type: "button", class: "item" + (look ? " looking" : ""), "data-key": "item-" + i.id, onclick: () => openItem(this.app, i, { ...e, meal }) }, h("b", { text: look || ask ? i.raw : i.name }), h("span", { class: "n num", text: look || ask ? "" : whole(at(i.n, "kcal") || 0) }),
      h("small", { class: ask || near ? "ask" : "num", text: look ? "Looking it up" : ask ? "Which one is it?" : near ? (i.web ? "Found on the web. Is it right?" : i.guess ? "An AI estimate. Is it right?" : "Closest match. Is it right?") : amount(i) }), h("small", { class: "num", text: look || ask ? "" : `${num(at(i.n, "p") || 0)} g protein` }));
    return near ? [row, this.check(i, e, meal)] : [row];
  }
  // check asks whether what was found is right. Nothing is learnt before that.
  check(i, e, meal) {
    const g = (k, name) => (at(i.n, k) === null ? "" : `${num(at(i.n, k))} g ${name}`), sites = (i.web?.sites || []).flatMap((s, n) => [n ? ", " : "", h("a", { href: s.url, target: "_blank", rel: "noreferrer", text: s.title })]);
    return h("div", { class: "check", "data-key": "check-" + i.id }, h("p", { class: "small muted num", text: [amount(i), g("c", "carbs"), g("f", "fat")].filter(Boolean).join(", ") }),
      h("p", { class: "small muted" }, ...(sites.length ? ["From ", ...sites] : [i.web ? "The page is not named." : i.guess ? "From the AI’s memory, not from a page." : `You wrote “${i.raw}”.`])),
      i.searches && h("iframe", { src: `/api/item/${i.id}/searches`, title: "Google searches for this", loading: "lazy", sandbox: "allow-popups allow-popups-to-escape-sandbox" }),
      h("div", { class: "answer" }, h("button", { type: "button", class: "line", text: "Yes, right", "aria-label": `Yes, right: ${i.name}`, onclick: async () => { if (await this.change("PATCH", "/api/item/" + i.id, { known: true })) toast(`${i.name} is known from now on`); } }), h("button", { type: "button", class: "plain", text: "No", "aria-label": `No, it is not ${i.name}`, onclick: () => openItem(this.app, i, { ...e, meal }, true) })));
  }

  // ---- the week
  monday(day) { return shift(day, -((dateOf(day).getDay() + 6) % 7)); }
  async drawWeek() {
    const mon = this.monday(this.day), at7 = [...Array(7)].map((_, i) => shift(mon, i)), sums = store.get("sums", {}), t = this.data?.targets?.kcal || store.get("targets", {}).kcal || 2000;
    if (this.week.dataset.of !== mon) { const back = this.week.dataset.of > mon, first = !this.week.dataset.of; this.week.dataset.of = mon;
      const days = at7.map((d) => h("button", { type: "button", disabled: d > today(), "data-day": d, onclick: () => this.open(d) }, h("span", { text: dateOf(d).toLocaleDateString("en-IN", { weekday: "narrow" }) }), h("span", { class: "cup num" }, h("i"), h("b", { text: dateOf(d).getDate() })), h("span", { class: "sr", text: dateOf(d).toLocaleDateString("en-IN", { weekday: "long", day: "numeric", month: "long" }) }))); this.week.replaceChildren(h("span", { class: "here", "aria-hidden": "true" }), ...days);
      if (!first) days.forEach((n, i) => move(n, [{ opacity: 0, transform: `translateX(${back ? -24 : 24}px)` }, { opacity: 1, transform: "none" }], 360, { delay: (back ? 6 - i : i) * 18 })); for (const d of at7) this.markWeek(d, sums[d] || 0, t); }
    [...this.week.querySelectorAll("button")].forEach((b, i) => { const on = b.dataset.day === this.day; if (on) { b.setAttribute("aria-current", "date"); this.week.firstChild.style.setProperty("--at", i); } else b.removeAttribute("aria-current"); });
    if (this.asked === mon) return; this.asked = mon;
    try { const x = await get(`/api/days?from=${mon}&to=${at7[6]}`), all = store.get("sums", {}); for (const d of at7) all[d] = 0; for (const d of x.days) all[d.day] = d.sum[0]; for (const k of Object.keys(all).sort().slice(0, -60)) delete all[k]; store.set("sums", all); for (const d of at7) this.markWeek(d, all[d], x.targets.kcal); } catch { this.asked = ""; }
  }
  markWeek(day, kcal, of) { const all = store.get("sums", {}); if (all[day] !== kcal) { all[day] = kcal; store.set("sums", all); } this.week.querySelector(`[data-day="${day}"] i`)?.style.setProperty("--level", Math.min(1, kcal / of)); }

  // swipe follows the finger sideways, and gives the direction when it was meant.
  swipe(n, go, weeks) {
    let x0, y0, dx = 0, on = null, t0;
    n.addEventListener("touchstart", (e) => { if (e.touches.length > 1) { on = false; return; } x0 = e.touches[0].clientX; y0 = e.touches[0].clientY; dx = 0; on = null; t0 = performance.now(); }, { passive: true });
    n.addEventListener("touchmove", (e) => { if (on === false) return; const x = e.touches[0].clientX - x0, y = e.touches[0].clientY - y0; if (on === null) { if (Math.abs(x) < 10 && Math.abs(y) < 10) return; on = Math.abs(x) > Math.abs(y) * 1.4; if (!on) return; } if (e.cancelable) e.preventDefault(); const end = !weeks && x < 0 && this.day === today() || weeks && x < 0 && this.monday(this.day) === this.monday(today()); dx = end ? x * 0.25 : x; if (!weeks) { n.style.transform = `translateX(${dx}px)`; n.style.opacity = String(1 - Math.min(0.5, Math.abs(dx) / 420)); } }, { passive: false });
    const stop = () => { if (!on) return; on = null; const fast = Math.abs(dx) / (performance.now() - t0) > 0.4, meant = Math.abs(dx) > 90 || fast && Math.abs(dx) > 30, to = dx < 0 ? 1 : -1; n.style.transform = n.style.opacity = "";
      if (meant && (weeks || shift(this.day, to) <= today())) { if (weeks) go(to); else this.open(shift(this.day, to), { from: dx }); return; } if (!weeks) n.animate([{ transform: `translateX(${dx}px)` }, { transform: "none" }], { duration: 320, easing: GLIDE }); };
    n.addEventListener("touchend", stop); n.addEventListener("touchcancel", stop);
  }

  async change(method, path, body, undo) { try { const v = await call(method, path, body); kept.put(v); if (v.day === this.day) this.show(v); if (undo) toast(undo.text, "Undo", () => this.change("POST", undo.path)); return v; } catch (e) { toast(e.message); return null; } }
  title() { return dayName(this.day); }
}
