// How things are said on the page.
export const MEALS = [["breakfast", "Breakfast"], ["lunch", "Lunch"], ["snacks", "Snacks"], ["dinner", "Dinner"]];
export const mealName = (id) => MEALS.find((m) => m[0] === id)?.[1] || id;
export const KEYS = ["kcal", "p", "c", "f", "fib", "sug", "sat", "na", "k", "ca", "fe", "mg", "zn", "va", "vc", "vd", "b12", "fol"];
export const MACROS = [["p", "Protein"], ["c", "Carbs"], ["f", "Fat"], ["fib", "Fibre"]];
export const NAMES = { kcal: ["Energy", "kcal"], p: ["Protein", "g"], c: ["Carbs", "g"], f: ["Fat", "g"], fib: ["Fibre", "g"], sug: ["Sugar", "g"], sat: ["Saturated fat", "g"], na: ["Sodium", "mg"], k: ["Potassium", "mg"], ca: ["Calcium", "mg"], fe: ["Iron", "mg"], mg: ["Magnesium", "mg"], zn: ["Zinc", "mg"], va: ["Vitamin A", "µg"], vc: ["Vitamin C", "mg"], vd: ["Vitamin D", "µg"], b12: ["Vitamin B12", "µg"], fol: ["Folate", "µg"] };
export const at = (n, key) => n?.[KEYS.indexOf(key)] ?? null;

export const whole = (v) => Math.round(v).toLocaleString("en-IN");
export function num(v) { if (v === null || v === undefined) return "unknown"; const a = Math.abs(v); return a >= 100 ? whole(v) : (Math.round(v * (a >= 10 ? 1 : 10)) / (a >= 10 ? 1 : 10)).toLocaleString("en-IN"); }
const parts = { 0.25: "¼", 0.5: "½", 0.75: "¾" };
export function qty(v) { const w = Math.floor(v), f = Math.round((v - w) * 100) / 100; return parts[f] ? (w || "") + parts[f] : (Math.round(v * 100) / 100).toLocaleString("en-IN"); }
const many = { glass: "glasses", katori: "katoris", tbsp: "tbsp", tsp: "tsp", g: "g", ml: "ml", small: "small", medium: "medium", large: "large" };
export const unit = (u, n) => (n > 1 ? many[u] || u + "s" : u);
export function amount(i) {
  if (i.unit === "g" || i.unit === "ml") return `${whole(i.qty)} ${i.unit}`;
  if (!i.grams || i.unit === "portion") return `${qty(i.qty)} ${unit(i.unit, i.qty)}`.trim();
  return `${qty(i.qty)} ${unit(i.unit, i.qty)}, ${num(i.grams)} g`;
}

const pad = (n) => String(n).padStart(2, "0");
export const stamp = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
export const clockNow = () => { const d = new Date(); return `${stamp(d)}T${pad(d.getHours())}:${pad(d.getMinutes())}`; };
// A day starts at 5 in the morning: what is eaten at 1 at night belongs to the evening before.
export const today = () => { const d = new Date(); d.setHours(d.getHours() - 5); return stamp(d); };
export const dateOf = (day) => { const [y, m, d] = day.split("-").map(Number); return new Date(y, m - 1, d, 12); };
export const shift = (day, n) => { const d = dateOf(day); d.setDate(d.getDate() + n); return stamp(d); };
export function dayName(day) { const t = today(); if (day === t) return "Today"; if (day === shift(t, -1)) return "Yesterday"; return dateOf(day).toLocaleDateString("en-IN", { weekday: "short", day: "numeric", month: "short", year: day.slice(0, 4) === t.slice(0, 4) ? undefined : "numeric" }); }
export function clock(hm) { const [a, b] = hm.split(":").map(Number); return `${a % 12 || 12}:${pad(b)} ${a < 12 ? "am" : "pm"}`; }
export const logged = (ms) => { const d = new Date(ms); return clock(`${d.getHours()}:${d.getMinutes()}`); };
export function mealNow() { const d = new Date(), m = d.getHours() * 60 + d.getMinutes(); return m >= 300 && m < 690 ? "breakfast" : m >= 690 && m < 960 ? "lunch" : m >= 960 && m < 1140 ? "snacks" : m >= 1140 && m < 1380 ? "dinner" : "snacks"; }
