// What the Gemini key was used for: a small button that always shows how much is left, and the page behind it.
// The same file is in every app that shares the key. It stands alone, so that it can: an app gives it a way to ask its server, and its colours (usage.css).

const make = (tag, props, ...kids) => {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) n.addEventListener(k.slice(2), v); else if (k === 'vars') for (const [a, b] of Object.entries(v)) n.style.setProperty(a, b); else n.setAttribute(k, v === true ? '' : v);
  }
  n.append(...kids.flat(3).filter(x => x != null && x !== false && x !== ''));
  return n;
};
const whole = n => Math.round(n).toLocaleString('en');
const short = n => (n < 10000 ? whole(n) : n < 999500 ? `${+(n / 1000).toFixed(n < 99950 ? 1 : 0)}K` : `${+(n / 1e6).toFixed(n < 99.95e6 ? 1 : 0)}M`);
const count = (n, one) => `${whole(n)} ${one}${n === 1 ? '' : 's'}`;
const clock = at => new Date(at * 1000).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
const date = at => new Date(at * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
const when = (at, now) => (new Date(at * 1000).toDateString() === new Date(now * 1000).toDateString() ? clock(at) : `${date(at)}, ${clock(at)}`);

// ---- the newest numbers, for the button and the page
let last = null, asked = 0, waiting = null, soon = 0;
const watchers = new Set();
function pull(read) {
  waiting ||= read().then(x => { last = x; asked = Date.now(); for (const w of [...watchers]) w(x); return x; }).finally(() => { waiting = null; });
  return waiting;
}

function ring(part) {
  const ns = 'http://www.w3.org/2000/svg', s = document.createElementNS(ns, 'svg');
  s.setAttribute('viewBox', '0 0 20 20'); s.setAttribute('aria-hidden', 'true'); s.setAttribute('class', 'gu-ring');
  for (const c of ['gu-track', 'gu-arc']) {
    const o = document.createElementNS(ns, 'circle');
    for (const [k, v] of Object.entries({ cx: 10, cy: 10, r: 7.5, pathLength: 100, class: c })) o.setAttribute(k, v);
    if (c === 'gu-arc') o.setAttribute('stroke-dasharray', `${Math.max(0, Math.min(100, part * 100)).toFixed(1)} 100`);
    if (c === 'gu-track' || part > 0) s.append(o);
  }
  return s;
}

/** The button. It asks again every minute, when the app comes back to the front, and a moment after `poke()`. */
export function usageButton({ read, href, open }) {
  const text = make('span', { class: 'gu-text' }), node = make(href ? 'a' : 'button', { class: 'gu-btn', href, type: href ? null : 'button', onclick: open }, text);
  let shown;
  const draw = x => {
    const now = x ? `${x.any_key} ${x.left} ${x.most} ${x.used}` : '';
    if (now === shown) return;                                                               // nothing to paint
    shown = now;
    if (!x) { node.setAttribute('aria-label', 'Gemini usage'); node.replaceChildren(ring(0), make('span', { class: 'gu-text' }, 'Gemini')); return; }
    const known = x.left !== null, low = known && (x.left === 0 || x.left < x.most * 0.15);
    node.toggleAttribute('data-low', low);
    node.setAttribute('aria-label', !x.any_key ? 'Gemini usage' : known ? `Gemini: ${whole(x.left)} of ${count(x.most, 'request')} left today` : `Gemini: ${count(x.used, 'request')} used today, limit not entered yet`);
    node.replaceChildren(ring(known && x.most ? x.left / x.most : 0), make('span', { class: 'gu-text' }, !x.any_key ? 'Gemini' : [make('span', { class: 'gu-count' }, short(known ? x.left : x.used)), make('span', { class: 'gu-word' }, known ? ' left' : ' used')]));
  };
  const ask = () => { if (!document.hidden) pull(read).catch(() => {}); };
  draw(last); watchers.add(draw); ask();
  setInterval(ask, 60000);
  document.addEventListener('visibilitychange', () => { if (Date.now() - asked > 5000) ask(); });
  node.poke = () => { clearTimeout(soon); soon = setTimeout(() => (window.requestIdleCallback ? requestIdleCallback(ask, { timeout: 5000 }) : ask()), 2500); };
  return node;
}

// ---- the page
const RANGES = [['today', 'Today'], ['week', '7 days'], ['month', '30 days']];

/** The parts of the time that is shown: hours of Google's day, or days by the calendar. */
function parts(x, range) {
  if (range === 'today') return Array.from({ length: Math.round((x.ends - x.began) / 3600) }, (_, i) => ({ from: x.began + i * 3600, to: x.began + (i + 1) * 3600, name: `${clock(x.began + i * 3600)} to ${clock(x.began + (i + 1) * 3600)}`, tick: clock(x.began + i * 3600) }));
  const day = new Date(x.now * 1000), n = range === 'week' ? 7 : 30;
  day.setHours(0, 0, 0, 0);
  return Array.from({ length: n }, (_, i) => {
    const a = new Date(day), b = new Date(day);
    a.setDate(a.getDate() - (n - 1 - i)); b.setDate(b.getDate() - (n - 2 - i));
    return { from: a / 1000, to: b / 1000, name: a.toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'short' }), tick: n === 7 ? a.toLocaleDateString('en-GB', { weekday: 'short' }) : date(a / 1000) };
  });
}

function sums(x, spans) {
  const apps = x.apps.map(() => ({ calls: 0, tokens: 0, sent: 0, got: 0, failed: 0 })), each = spans.map(() => x.apps.map(() => 0));
  for (const [slot, app, calls, sent, got, failed] of x.rows) {
    const at = slot * x.slot, i = spans.findIndex(s => at >= s.from && at < s.to), a = apps[app];
    if (i < 0) continue;
    a.calls += calls; a.sent += sent; a.got += got; a.tokens += sent + got; a.failed += failed; each[i][app] += sent + got;
  }
  return { apps, each };
}
const round = n => { const p = 10 ** Math.floor(Math.log10(Math.max(n, 1))); return [1, 2, 2.5, 5, 10].map(k => k * p).find(k => k >= n); };

export function usagePage(root, { read, write }) {
  let range = 'today', typing = false, shut = false;
  const body = make('div', { class: 'gu' });
  root.append(body);

  function top(x) {
    const known = x.left !== null, need = x.unknown > 0;
    return make('section', { class: 'gu-card' },
      make('p', { class: 'gu-big' }, make('strong', null, whole(known ? x.left : x.used)), make('span', null, known ? `of ${count(x.most, 'request')} left today` : `${x.used === 1 ? 'request' : 'requests'} used today`)),
      make('p', { class: 'gu-soft' }, `Google starts the next day ${new Date(x.ends * 1000).getDate() === new Date(x.now * 1000).getDate() ? 'today' : 'tomorrow'} at ${clock(x.ends)}. Then all of it is there again.`),
      !known && make('p', { class: 'gu-soft' }, 'What is left shows as soon as the limits are known. Google does not tell them to apps, so enter them once below.'),
      make('ul', { class: 'gu-models' }, x.models.map(m => make('li', null,
        make('div', null, make('b', null, m.name), make('span', { class: 'gu-num' }, m.full ? 'Limit reached' : m.most === null ? `${whole(m.used)} used` : `${whole(m.left)} of ${whole(m.most)} left`)),
        m.most !== null && make('span', { class: 'gu-meter', 'data-low': m.full || m.left < m.most * 0.15, vars: { '--part': m.most ? m.left / m.most : 0 } })))),
      known && need && make('p', { class: 'gu-soft' }, x.unknown === 1 ? 'One model has no limit yet, so it is not in the sum.' : `${x.unknown} models have no limit yet, so they are not in the sum.`));
  }

  function chart(x, spans, data) {
    const most = Math.max(...data.each.map(e => e.reduce((a, b) => a + b, 0))), high = round(most), say = make('p', { class: 'gu-say', role: 'status' }), all = data.apps.reduce((a, b) => a + b.tokens, 0);
    const rest = () => { say.replaceChildren(make('b', null, `${short(all)} tokens`), range === 'today' ? ` since ${clock(x.began)}` : ` in ${range === 'week' ? 7 : 30} days`); cols.forEach(c => c.removeAttribute('data-on')); at = -1; };
    let at = -1;
    const cols = data.each.map(e => { const sum = e.reduce((a, b) => a + b, 0); return make('span', { class: 'gu-col' }, make('span', { class: 'gu-stack', vars: { '--tall': high ? sum / high : 0 } }, e.map((v, n) => v > 0 && make('i', { 'data-tint': x.apps[n].tint, vars: { '--share': v } })))); });
    const point = i => {
      if (i === at || !spans[i]) return;
      at = i; cols.forEach((c, n) => c.toggleAttribute('data-on', n === i));
      const e = data.each[i], used = e.map((v, n) => [v, x.apps[n].name]).filter(([v]) => v);
      say.replaceChildren(make('b', null, spans[i].name), used.length ? `: ${used.map(([v, n]) => `${n} ${short(v)}`).join(', ')}` : ': nothing');
    };
    const where = e => { const r = plot.getBoundingClientRect(); return Math.max(0, Math.min(spans.length - 1, Math.floor((e.clientX - r.left) / r.width * spans.length))); };
    const plot = make('div', { class: 'gu-plot', tabindex: 0, role: 'group', 'aria-label': 'Tokens over time. Use the arrow keys to read each part.', onpointermove: e => point(where(e)), onpointerdown: e => point(where(e)), onpointerleave: e => { if (e.pointerType === 'mouse') rest(); }, onblur: rest,
      onkeydown: e => { const to = { ArrowLeft: at < 0 ? spans.length - 1 : at - 1, ArrowRight: at + 1, Home: 0, End: spans.length - 1 }[e.key]; if (to !== undefined) { e.preventDefault(); point(Math.max(0, Math.min(spans.length - 1, to))); } } }, cols);
    rest();
    const ticks = [0, Math.floor(spans.length / 4), Math.floor(spans.length / 2), Math.floor(spans.length * 3 / 4)];
    return [say, make('div', { class: 'gu-chart' }, make('span', { class: 'gu-high' }, most ? short(high) : ''), plot, make('div', { class: 'gu-ticks', 'aria-hidden': 'true', vars: { '--n': spans.length } }, (spans.length === 7 ? spans.map((_, i) => i) : ticks).map(i => make('span', { vars: { '--at': i + 1 } }, spans[i].tick))))];
  }

  function who(x) {
    const spans = parts(x, range), data = sums(x, spans), all = data.apps.reduce((a, b) => a + b.tokens, 0);
    return make('section', null, make('div', { class: 'gu-head' }, make('h2', null, 'Which app, and when'), make('div', { class: 'gu-tabs', role: 'group', 'aria-label': 'Time' }, RANGES.map(([id, name]) => make('button', { type: 'button', 'aria-pressed': String(id === range), onclick: () => { range = id; draw(last); body.querySelector('[aria-pressed="true"]')?.focus(); } }, name)))),
      make('div', { class: 'gu-card' }, chart(x, spans, data),
        make('table', { class: 'gu-table' }, make('thead', null, make('tr', null, make('th', { scope: 'col' }, 'App'), make('th', { scope: 'col' }, 'Requests'), make('th', { scope: 'col' }, 'Tokens'), make('th', { scope: 'col' }, 'Share'))),
          make('tbody', null, x.apps.map((a, n) => [a, data.apps[n], n]).sort((p, q) => q[1].tokens - p[1].tokens).map(([a, d]) => make('tr', null, make('th', { scope: 'row' }, make('i', { 'data-tint': a.tint, 'aria-hidden': 'true' }), a.name), make('td', null, whole(d.calls)), make('td', null, short(d.tokens)), make('td', null, all ? `${Math.round(d.tokens / all * 100)}%` : '')))))));
  }

  function latest(x) {
    return make('section', null, make('h2', null, 'Latest requests'), x.recent.length ? make('ul', { class: 'gu-card gu-list' }, x.recent.slice(0, 12).map(r => make('li', null, make('i', { 'data-tint': x.apps[r.app].tint, 'aria-hidden': 'true' }), make('span', null, make('b', null, x.apps[r.app].name), make('small', null, `${when(r.at, x.now)}, ${x.models.find(m => m.id === r.model)?.name || r.model}`)), make('span', { class: 'gu-num' }, r.ok ? `${short(r.sent + r.got)} tokens` : 'No answer')))) : make('p', { class: 'gu-soft gu-pad' }, 'No request yet.'));
  }

  function limits(x) {
    const fields = x.models.map(m => [m, make('input', { class: 'gu-in', name: m.id, inputmode: 'numeric', autocomplete: 'off', placeholder: 'Not known', value: m.most ?? '' })]), failed = make('p', { class: 'gu-failed', role: 'alert' });
    return make('section', null, make('h2', null, 'Limits for a day'), make('form', { class: 'gu-card', autocomplete: 'off', oninput: () => { typing = true; }, onsubmit: async e => {
      e.preventDefault(); failed.textContent = '';
      const out = {};
      for (const [m, f] of fields) { const v = f.value.replace(/[\s,.]/g, ''); if (v && !/^\d{1,9}$/.test(v)) { failed.textContent = `${m.name}: enter a number, such as 250.`; f.focus(); return; } if (v !== String(m.most ?? '')) out[m.id] = v ? Number(v) : null; }
      const go = e.submitter; if (go) go.disabled = true;
      try { last = await write({ limits: out }); typing = false; for (const w of [...watchers]) w(last); draw(last); } catch (err) { failed.textContent = err.message; if (go) go.disabled = false; }
    } },
      make('p', { class: 'gu-soft' }, 'Google shows them on its own page, in the column RPD (requests per day). ', make('a', { href: 'https://aistudio.google.com/rate-limit', target: '_blank', rel: 'noopener noreferrer' }, 'Open Google AI Studio'), '. When Google refuses a request, it names the limit, and the number here is corrected by itself.'),
      make('div', { class: 'gu-fields' }, fields.map(([m, f]) => make('label', null, make('span', null, m.name, m.said === 'google' && make('small', null, ' from Google')), f))), failed, make('button', { class: 'gu-save', type: 'submit' }, 'Save the limits')));
  }

  function notes(x) {
    const away = x.apps.filter(a => !a.up), other = x.apps.filter(a => a.key === 'other');
    return make('section', { class: 'gu-soft gu-pad' }, away.map(a => make('p', null, `${a.name} does not answer right now. Its numbers are from ${when(a.heard, x.now)}.`)), other.map(a => make('p', null, `${a.name} uses another key, so its requests do not count for what is left here.`)),
      make('p', null, `Counted since ${date(x.since)}. The apps count their own requests. If the same key, or another key of the same Google project, is used anywhere else, less is left than it says here.`));
  }

  function draw(x) {
    if (shut) return;
    if (typing) { body.querySelector('.gu-live')?.replaceChildren(top(x), who(x), latest(x)); return; }                  // what is being typed stays
    body.replaceChildren(make('div', { class: 'gu-live' }, top(x), who(x), latest(x)), limits(x), notes(x));
  }
  const fresh = x => { if (!body.contains(document.activeElement) || !document.activeElement.matches('.gu-plot, [aria-pressed]')) draw(x); };
  if (last) draw(last); else body.append(make('p', { class: 'gu-soft gu-pad' }, 'One moment'));
  watchers.add(fresh);
  pull(read).catch(e => { if (!last && !shut) body.replaceChildren(make('p', { class: 'gu-soft gu-pad' }, e.message)); });
  return { close() { shut = true; watchers.delete(fresh); } };
}
