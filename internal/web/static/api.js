import { store } from "./dom.js";

export class Lost extends Error {} // no connection to the server

export async function call(method, path, body, { signal } = {}) {
  let r;
  try { r = await fetch(path, { method, cache: "no-store", headers: method === "GET" ? {} : { "X-Thali": "1", "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body), signal: signal || AbortSignal.timeout(15000) }); } catch (e) { if (signal?.aborted) throw e; throw new Lost("No connection to your server."); }
  const x = await r.json().catch(() => null);
  if (r.status >= 502 && !x) throw new Lost("Your server does not answer.");
  if (!r.ok) throw new Error(x?.error || "That did not work.");
  return x;
}
export const get = (path, more) => call("GET", path, undefined, more);

// Days are kept, so that one that was open before shows at once while the server is asked again.
// An answer that was overtaken on its way does not replace the newer one.
export const older = (v, than) => !!v?.rev && !!than?.rev && v.day === than.day && v.rev[0] === than.rev[0] && v.rev[1] < than.rev[1];
export const kept = { get: (d) => store.get("days", {})[d], put(v) { const all = store.get("days", {}); if (older(v, all[v.day])) return; all[v.day] = v; const k = Object.keys(all).sort(); while (k.length > 21) delete all[k.shift()]; store.set("days", all); } };

// Messages written without a connection wait here, with the time at which they were written.
export const outbox = {
  all: () => store.get("outbox", []),
  add(m) { store.set("outbox", [...outbox.all().filter((x) => x.id !== m.id), m]); },
  drop(id) { store.set("outbox", outbox.all().filter((x) => x.id !== id)); },
};

export function listen(on) {
  let es; const go = () => { es?.close(); es = new EventSource("/api/live"); es.onmessage = (e) => on(e.data); };
  go(); document.addEventListener("visibilitychange", () => { if (document.hidden) es.close(); else { go(); on("woke"); } }); addEventListener("online", () => { go(); on("woke"); });
}
