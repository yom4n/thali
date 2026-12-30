// Keeps the app on the phone, so that it opens at once and without a connection. The diary itself is never stored here.
const NAME = "thali-@BUILD@", FILES = ["/", "/app.css", "/theme.js", "/app.js", "/api.js", "/dom.js", "/words.js", "/day.js", "/composer.js", "/sheet.js", "/item.js", "/trends.js", "/settings.js", "/usage.js", "/usage.css", "/anek.woff2", "/manifest.webmanifest", "/icons/icon.svg", "/icons/icon-192.png"];
self.addEventListener("install", (e) => e.waitUntil(caches.open(NAME).then((c) => c.addAll(FILES.map((f) => new Request(f, { cache: "reload" })))).then(() => self.skipWaiting())));
self.addEventListener("activate", (e) => e.waitUntil(caches.keys().then((k) => Promise.all(k.filter((x) => x !== NAME).map((x) => caches.delete(x)))).then(() => self.clients.claim())));
self.addEventListener("fetch", (e) => {
  const u = new URL(e.request.url);
  if (e.request.method !== "GET" || u.origin !== location.origin || u.pathname.startsWith("/api/") || u.pathname === "/healthz") return;
  const key = e.request.mode === "navigate" ? "/" : u.pathname;
  e.respondWith(caches.open(NAME).then((c) => c.match(key)).then((have) => have || fetch(e.request)));
});
