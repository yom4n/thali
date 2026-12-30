// Where you write. While you type it shows what it understands; when you send it, that flies to its meal.
import { h, icon, flip, glide, store, toast, GLIDE, still } from "./dom.js";
import { call, get, kept, outbox, Lost } from "./api.js";
import { MEALS, at, whole, num, amount, clockNow, clock, dayName, today, mealName, mealNow, shift } from "./words.js";
import { pills } from "./sheet.js";

export class Composer {
  constructor(root, app) {
    this.root = root; this.app = app; this.meal = ""; this.usual = [];
    this.text = h("textarea", { rows: 1, name: "food", placeholder: "What did you eat?", "aria-label": "What did you eat?", autocomplete: "off", autocapitalize: "sentences", enterkeyhint: "send", maxlength: 1000, oninput: () => this.typed(), onfocus: () => this.awake(true), onkeydown: (e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); this.send(); } if (e.key === "Escape") this.text.blur(); } });
    this.go = h("button", { type: "submit", class: "send", "aria-label": "Write it down", disabled: true }, icon("up"));
    this.preview = h("div", { class: "preview", hidden: true, "aria-live": "polite" }); this.chips = h("div", { class: "chips", hidden: true, role: "group", "aria-label": "What you often eat at this time" });
    this.pick = pills("Meal", MEALS, mealNow(), (m) => { this.meal = m; this.typed(true); this.suggest(); this.text.focus(); }); this.pick.hidden = true; this.waits = h("p", { class: "waits", hidden: true, role: "status" });
    this.box = h("form", { class: "compose", "aria-label": "Write down what you ate", autocomplete: "off", onsubmit: (e) => { e.preventDefault(); this.send(); } }, this.waits, this.preview, this.chips, this.pick, h("div", { class: "type" }, this.text, this.go));
    for (const n of [this.waits, this.preview, this.chips, this.pick, this.box.lastChild]) n.dataset.key = "c-" + [...this.box.children].indexOf(n);
    root.replaceChildren(this.box); this.text.value = store.get("draft", ""); if (this.text.value) this.typed(true); this.tellWaits();
    document.addEventListener("pointerdown", (e) => { if (!this.root.contains(e.target) && !this.text.value.trim() && !e.target.closest("dialog, .none")) this.awake(false); });
    if (!CSS.supports("field-sizing", "content")) this.text.addEventListener("input", () => { this.text.rows = Math.min(5, this.text.value.split("\n").length + Math.floor(this.text.value.length / 38)); });
  }

  // awake unfolds the choice of the meal and what is usual now.
  awake(yes) { if (this.up === yes) return; this.up = yes; if (yes) { if (!this.meal) this.pick.set(mealNow()); this.suggest(); } else this.meal = ""; this.lay(() => { this.pick.hidden = !yes; this.chips.hidden = !yes || !this.usual.length || !!this.text.value.trim(); }); }
  // lay changes the height of the box. It grows from the bottom, so everything glides up instead of jumping.
  lay(change) { const top = this.box.getBoundingClientRect().top; change(); const now = this.box.getBoundingClientRect().top; if (!still.matches && Math.abs(top - now) > 1) this.box.animate([{ transform: `translateY(${top - now}px)` }, { transform: "none" }], { duration: 340, easing: GLIDE }); }

  async suggest() { const meal = this.meal || mealNow(); try { const x = await get("/api/settings?meal=" + meal); this.usual = x.usual; } catch { this.usual = store.get("usual-" + meal, []); } store.set("usual-" + meal, this.usual);
    this.lay(() => { this.chips.replaceChildren(...this.usual.map((u) => h("button", { type: "button", text: u.text, title: `${whole(u.kcal)} kcal`, onclick: () => { this.text.value = u.text; this.typed(true); this.text.focus(); } }))); this.chips.hidden = !this.up || !this.usual.length || !!this.text.value.trim(); }); }

  write(meal) { this.meal = meal; this.pick.set(meal); this.up = false; this.awake(true); this.meal = meal; this.pick.set(meal); this.text.focus(); }

  body() { return { text: this.text.value.trim(), now: clockNow(), meal: this.meal, day: this.app.day.day === today() ? "" : this.app.day.day }; }
  typed(now) {
    const text = this.text.value.trim(); store.set("draft", this.text.value); this.go.disabled = !text; clearTimeout(this.timer); this.asking?.abort();
    if (!text) { this.lay(() => { this.preview.hidden = true; this.preview.replaceChildren(); this.chips.hidden = !this.up || !this.usual.length; }); this.last = null; if (!this.meal) this.pick.set(mealNow()); return; }
    if (!this.chips.hidden) this.lay(() => { this.chips.hidden = true; });
    this.timer = setTimeout(async () => { this.asking = new AbortController(); try { const x = await call("POST", "/api/parse", this.body(), { signal: this.asking.signal }); if (this.text.value.trim()) this.show(x); } catch (e) { if (e instanceof Lost) this.lay(() => { this.preview.hidden = true; }); } }, now ? 0 : 110);
  }

  show(x) {
    this.last = x; const many = x.entries.length > 1, one = x.entries[0]; if (one && !many && !this.meal) this.pick.set(one.meal); else if (many) this.pick.set("");
    const name = new Map(), rows = x.entries.flatMap((e) => { const say = [many || !this.up ? mealName(e.meal) : "", e.day !== x.today ? dayName(e.day) : "", e.at && Math.abs(this.minutes(e.at)) > 2 ? `at ${clock(e.at)}` : ""].filter(Boolean).join(", ");
      return [say && h("p", { class: "part", "data-key": "part-" + e.meal + e.day, text: say }), ...e.items.map((i) => { let k = "p-" + (i.name || i.raw); name.set(k, (name.get(k) || 0) + 1); k += name.get(k); return h("div", { class: "item", "data-key": k, "data-row": "" }, h("b", { text: i.name || i.raw }), h("span", { class: "n num", text: at(i.n, "kcal") === null ? "" : whole(at(i.n, "kcal")) }), h("small", { class: "num", text: i.sure ? amount(i) : i.name ? `Closest to “${i.raw}”. ${i.look ? "It will be checked." : "Tap it afterwards to check."}` : i.look ? "Not in the table. It will be looked up." : "Not in the table. Say what it is afterwards." }), h("small", { class: "num", text: at(i.n, "p") === null ? "" : `${num(at(i.n, "p"))} g protein` })); })].filter(Boolean); });
    if (x.entries.length) rows.push(h("p", { class: "total num", "data-key": "total" }, h("span", { text: `${num(at(x.sum, "p"))} g protein, ${num(at(x.sum, "c"))} g carbs, ${num(at(x.sum, "f"))} g fat`, class: "muted small" }), h("span", { text: `${whole(at(x.sum, "kcal"))} kcal` })));
    this.lay(() => flip(this.preview, () => { this.preview.replaceChildren(...rows); this.preview.hidden = !rows.length; }));
  }
  minutes(hm) { const d = new Date(), [a, b] = hm.split(":").map(Number); return a * 60 + b - d.getHours() * 60 - d.getMinutes(); }

  async send() {
    const m = { id: crypto.randomUUID(), ...this.body() }; if (!m.text || this.sending) return; this.sending = true; this.asking?.abort(); clearTimeout(this.timer); this.go.disabled = true;
    try {
      const { day: v } = await call("POST", "/api/log", m); const r = this.box.getBoundingClientRect(), from = { top: r.top, left: r.left }; this.clear(); kept.put(v); this.app.connected(true);
      if (v.day !== this.app.day.day) { this.app.day.open(v.day); toast(`Written down for ${dayName(v.day)}`, "Undo", () => this.undo(m.id, v)); } else this.land(m.id, v, from);
    } catch (e) {
      if (e instanceof Lost) { outbox.add(m); this.clear(); this.app.connected(false, e); this.tellWaits(); } else { toast(e.message); this.go.disabled = false; }
    } finally { this.sending = false; }
  }
  clear() { this.text.value = ""; store.set("draft", ""); this.last = null; this.meal = ""; this.lay(() => { this.preview.hidden = true; this.preview.replaceChildren(); }); this.pick.set(mealNow()); this.go.disabled = true; this.text.blur(); this.awake(false); }

  // land lets a card fly from the box to the meal it belongs to, while the page scrolls there and everything below makes room.
  land(id, v, from) {
    const day = this.app.day, made = v.meals.flatMap((m) => m.entries.filter((e) => e.id.startsWith(id)).map((e) => ({ e, m }))), mine = (n) => !!n.closest(`[data-key^="entry-${id}"]`); day.show(v, { arriving: mine }); if (!made.length) return;
    const find = (e) => document.querySelector(`[data-key="entry-${e.id}"]`), lift = (n) => new DOMMatrix(getComputedStyle(n).transform).m42;
    const meal = find(made[0].e).closest(".meal"), box = meal.getBoundingClientRect(), top = box.top - lift(meal), bottom = top + box.height, room = innerHeight - this.root.getBoundingClientRect().height, bar = 68; let to = scrollY;
    if (top < bar || bottom > room) to = glide(scrollY + top - Math.max(bar, (room + bar - box.height) / 2), 600); const gone = to - scrollY;
    if (!still.matches && !document.hidden) for (const { e } of made) {
      const n = find(e), r = n.getBoundingClientRect(), y = r.top - lift(n.closest(".meal")) - gone, g = n.cloneNode(true), dy = from.top - y, dx = from.left - r.left; g.classList.add("flying"); g.inert = true; g.setAttribute("aria-hidden", "true"); for (const x of [g, ...g.querySelectorAll("[data-key]")]) x.removeAttribute("data-key");
      for (const [k, x] of Object.entries({ left: r.left, top: y, width: r.width })) g.style.setProperty(k, x + "px"); document.body.append(g); const ms = 620;
      n.animate([{ opacity: 0 }, { opacity: 0 }], { duration: ms - 20 }); g.firstChild.animate([{ opacity: 0 }, { opacity: 0, offset: 0.35 }, { opacity: 1 }], { duration: ms });
      g.animate([{ transform: `translate(${dx}px, ${dy}px)`, boxShadow: "0 18px 40px -14px oklch(20% 0.02 250 / 0.38)" }, { transform: "none", boxShadow: "0 0 0 0 oklch(20% 0.02 250 / 0)" }], { duration: ms, easing: GLIDE, fill: "forwards" }).finished.catch(() => {}).then(() => g.remove());
    }
    const k = made.reduce((s, { e }) => s + e.items.reduce((a, i) => a + (i.state === "look" || i.state === "ask" ? 0 : at(i.n, "kcal") || 0), 0), 0); toast(k || made.every(({ e }) => e.items.every((i) => !i.state)) ? `${mealName(made[0].m.id)}: ${whole(k)} kcal added` : `Written into ${mealName(made[0].m.id).toLowerCase()}`, "Undo", () => this.undo(id, v));
  }
  async undo(id, v) { const ids = v.meals.flatMap((m) => m.entries.filter((e) => e.id.startsWith(id)).map((e) => e.id)); for (const e of ids) await this.app.day.change("DELETE", "/api/entry/" + e); }

  tellWaits() { const n = outbox.all().length; this.lay(() => { this.waits.hidden = !n; this.waits.textContent = n === 1 ? "1 message waits for the connection. It keeps its time." : `${n} messages wait for the connection. They keep their time.`; }); }
  // deliver sends what was written without a connection.
  async deliver() {
    if (this.delivering || !outbox.all().length) return; this.delivering = true; let sent = 0;
    try { for (const m of outbox.all()) { try { const { day: v } = await call("POST", "/api/log", m); kept.put(v); } catch (e) { if (e instanceof Lost) break; toast(`“${m.text}” was not accepted: ${e.message}`); } outbox.drop(m.id); sent++; } } finally { this.delivering = false; }
    if (sent) { this.tellWaits(); this.app.day.shown = ""; this.app.day.refresh(); }
  }
}
