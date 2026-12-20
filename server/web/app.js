'use strict';
// Every address here is relative (api/...), so the page works under any prefix it is mounted at.
(() => {
const $ = s => document.querySelector(s);
const QS = new URLSearchParams(location.search);
// The host app (Zoes) listens here; elsewhere this is a no-op.
const tell = m => window.ipc?.postMessage(JSON.stringify(m));
const esc = s => String(s ?? '').replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
const clock = t => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
const enc = encodeURIComponent;

const ICON = {
  chev: '<path d="M6 9L12 15L18 9"/>',
  phone: '<path d="M10.5 6H13.5M19 18V6C19 3.79086 17.2091 2 15 2H9C6.79086 2 5 3.79086 5 6V18C5 20.2091 6.79086 22 9 22H15C17.2091 22 19 20.2091 19 18Z"/>',
  x: '<path d="M7 7L17 17M17 7L7 17"/>',
  check: '<path d="M5 12L9.66667 17L19 7"/>',
  warn: '<path d="M14.4051 4.39215C13.3181 2.53595 10.6819 2.53595 9.5949 4.39215L2.40063 16.6777C1.28536 18.5822 2.63072 21 4.80572 21H19.1943C21.3693 21 22.7146 18.5822 21.5994 16.6777L14.4051 4.39215Z"/><path d="M12 9V13M12 17H12.01"/>',
  panel: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M15 3V21"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11V16M12 8H12.01"/>',
  key: '<rect x="2" y="4" width="20" height="16" rx="3"/><path d="M8 16H16M6 8H6.01M10 8H10.01M14 8H14.01M18 8H18.01M6 12H6.01M10 12H10.01M14 12H14.01M18 12H18.01"/>',
  tap: '<path d="M3.9234 3.0362L20.5197 8.5617C21.1348 8.7665 21.1656 9.6249 20.5669 9.8733L16.3895 11.6064C15.7315 11.8794 15.5619 12.7334 16.0656 13.2372L20.7071 17.8787C21.0976 18.2692 21.0976 18.9024 20.7071 19.2929L19.2929 20.7071C18.9024 21.0976 18.2692 21.0976 17.8787 20.7071L13.2324 16.0608C12.7423 15.5707 11.9142 15.7158 11.6199 16.3433L9.6254 20.596C9.3537 21.1753 8.5124 21.1204 8.3182 20.5107L3.0341 3.9139C2.8602 3.3678 3.3796 2.8551 3.9234 3.0362Z"/>',
  swipe: '<path d="M5 12H18.0587M12.1229 5L18.8261 11.5875C19.058 11.8153 19.058 12.1847 18.8261 12.4125L12.1229 19"/>',
  app: '<path fill="currentColor" stroke="none" d="M5 6C5 4.8436 5.6646 3.7902 6.7083 3.2923C7.752 2.7944 8.989 2.9407 9.8877 3.6684L18.2585 10.4456C18.7275 10.8253 19 11.3965 19 12C19 12.6035 18.7275 13.1747 18.2585 13.5544L9.8877 20.3316C8.989 21.0593 7.752 21.2056 6.7083 20.7077C5.6646 20.2098 5 19.1564 5 18Z"/>',
  sliders: '<path d="M3 5L12 5M21 5L16 5M16 3L16 7M3 12L10 12M21 12L14 12M10 10L10 14M3 19L10 19M21 19L14 19M14 17L14 21"/>',
  home: '<path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6h-6v6H4a1 1 0 0 1-1-1z"/>',
  shot: '<path d="M4 8h3l2-3h6l2 3h3v11H4z"/><circle cx="12" cy="13" r="3.5"/>',
  rotate: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
  back: '<path d="M15 6L9 12L15 18"/>',
  recents: '<rect x="5" y="5" width="14" height="14" rx="3"/>',
  power: '<path d="M12 3v8"/><path d="M6.3 6.8a8 8 0 1 0 11.4 0"/>',
  voldown: '<path d="M4 10v4h3l5 4V6L7 10z"/><path d="M16 9.5a3.5 3.5 0 0 1 0 5"/>',
  volup: '<path d="M4 10v4h3l5 4V6L7 10z"/><path d="M16 9.5a3.5 3.5 0 0 1 0 5M18.5 7a7 7 0 0 1 0 10"/>',
  spark: '<path d="M12 3v6M12 15v6M3 12h6M15 12h6M6 6l3 3M15 15l3 3M18 6l-3 3M9 15l-3 3"/>',
};
const ic = (n, s = 16, sw = 1.8) => `<svg class="ic" width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${sw}" stroke-linecap="round" stroke-linejoin="round">${ICON[n]}</svg>`;
const SEAL = `<span class="seal"><svg width="18" height="18" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7.4" fill="currentColor"/></svg><svg width="18" height="18" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 8.3 7.1 10.4 11.1 5.9"/></svg></span>`;

const getJSON = async (url, opts) => {
  const r = await fetch(url, { cache: 'no-store', ...opts });
  const body = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(body?.error ?? r.statusText), { status: r.status });
  return body;
};
const post = (url, body) => getJSON(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

const S = {
  devices: [], problems: [], id: '', info: null, features: {}, ready: false,
  screen: { width: 390, height: 844 },
  app: null, cpu: [], mem: [], events: [], settings: null,
  noApps: false, noSettings: false, noUsage: false,
  setup: { reqs: null, asked: false, checking: false },
};
const dev = path => `api/devices/${enc(S.id)}/${path}`;

const scr = $('[data-scr]'), veil = $('[data-veil]'), statsBox = $('[data-statsbox]'), kchip = $('[data-kchip]');
let canvas = $('[data-screen]');
const BITRATE_KEY = 'zoes-device-bitrate';

/* ================= the stream: frames in, input out ================= */
// Without WebCodecs (any page served over plain http off this machine) the stream plays through a <video> instead.
const useMse = !('VideoDecoder' in window) || QS.has('mse');
let player = null, video = null, ctx = null;
if (useMse && MsePlayer.supported()) {
  video = document.createElement('video');
  video.tabIndex = -1;
  canvas.replaceWith(video);
  player = new MsePlayer(video);
  player.onerror = () => { keyed = false; send({ type: 'keyframe' }); };
  const count = () => { shown++; hideVeil(); video.requestVideoFrameCallback(count); };
  if (video.requestVideoFrameCallback) video.requestVideoFrameCallback(count);
  else video.addEventListener('timeupdate', hideVeil);
  video.addEventListener('resize', () => fitScreen());
} else {
  ctx = canvas.getContext('2d', { alpha: false, desynchronized: true });
}

let ws = null, decoder = null, keyed = false, lastSeq = 0, lastError = '', lastConfig = null, hint = 'prefer-hardware';
let shown = 0, shownAt = performance.now(), fps = 0, serverStats = null;

function showVeil(text, spin = true) {
  veil.classList.remove('gone');
  $('[data-veil-text]').textContent = text;
  veil.querySelector('.spin').style.display = spin ? '' : 'none';
}
const hideVeil = () => veil.classList.add('gone');

function send(m) { if (ws?.readyState === 1) ws.send(JSON.stringify(m)); }

function connect(id) {
  S.id = id; S.seen = '';
  localStorage.setItem('zoes-device', id);
  ws?.close(); ws = null;
  S.es?.close(); S.es = null;
  resetDecoder();
  Object.assign(S, { info: S.devices.find(d => d.id === id) ?? null, features: {}, ready: false, app: null, cpu: [], mem: [], settings: null, noApps: false, noSettings: false, noUsage: false });
  lastError = '';
  renderAll();
  openSocket(id);
}

function openSocket(id) {
  showVeil(`Connecting to ${S.info?.name ?? 'device'}…`);
  const url = new URL(`api/devices/${enc(id)}/stream`, location.href);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  // A viewer back on a link it knows starts where it last settled rather than finding it again.
  const bitrate = Number(localStorage.getItem(BITRATE_KEY));
  if (bitrate > 0) url.searchParams.set('bitrate', Math.round(bitrate));
  // Coming back to a device someone turned off mustn't turn it on.
  if (S.seen === id) url.searchParams.set('again', '');
  const sock = new WebSocket(url);
  sock.binaryType = 'arraybuffer';
  ws = sock;
  sock.onopen = () => { if (document.hidden) send({ type: 'pause' }); };
  sock.onmessage = e => (typeof e.data === 'string' ? onText(JSON.parse(e.data)) : onFrame(e.data));
  sock.onclose = () => {
    if (ws !== sock) return;
    S.ready = false; renderHeader();
    if (!lastError) showVeil('Reconnecting…');
    setTimeout(() => ws === sock && S.id === id && openSocket(id), lastError ? 3000 : 1000);
  };
}

function onText(m) {
  if (m.type === 'device') {
    lastError = '';
    S.info = m.info; S.screen = m.screen; S.features = m.features ?? {}; S.ready = true; S.seen = S.id;
    S.devices = S.devices.map(d => (d.id === m.info.id ? { ...d, ...m.info } : d));
    renderAll();
    if (S.features.apps && !S.noApps) openApps();
    if (S.features.settings && !S.noSettings) loadSettings();
    if (!S.events.length || S.events[0].kind !== 'device') log('device', `Connected to ${S.info.name}`);
  } else if (m.type === 'config') {
    configure(m);
  } else if (m.type === 'stats') {
    serverStats = m;
    if (m.bitrate > 0) localStorage.setItem(BITRATE_KEY, String(m.bitrate));
    renderStats();
  } else if (m.type === 'error') {
    lastError = m.message;
    showVeil(m.message, false);
  }
}

function configure(m) {
  const description = Uint8Array.from(atob(m.description), c => c.charCodeAt(0));
  if (player) {
    player.configure(m.codec, description, Math.round(S.screen.width * m.scale), Math.round(S.screen.height * m.scale));
    keyed = false;
    return;
  }
  lastConfig = m;
  if (!decoder || decoder.state === 'closed') {
    decoder = new VideoDecoder({
      output: draw,
      error: () => {
        decoder = null; keyed = false;
        // A machine with no hardware H.264 decoder rejects the hint; decode in software then.
        if (hint === 'prefer-hardware') { hint = 'no-preference'; configure(lastConfig); }
        send({ type: 'keyframe' });
      },
    });
  }
  decoder.configure({ codec: m.codec, description, optimizeForLatency: true, hardwareAcceleration: hint });
  keyed = false;
}

function resetDecoder() {
  if (decoder && decoder.state !== 'closed') decoder.close();
  decoder = null; keyed = false;
}

function onFrame(buf) {
  const b = new Uint8Array(buf);
  const key = (b[0] & 1) === 1;
  lastSeq = new DataView(buf).getUint32(1);
  if (player) {
    if (!key && !keyed) return;
    if (player.backlog > 30) { player.drop(); keyed = false; send({ type: 'keyframe' }); return; }
    keyed = true;
    player.push(b.subarray(5), key);
    return;
  }
  if (!decoder || decoder.state !== 'configured') return;
  if (!key && !keyed) return;
  // A decoder this far behind won't catch up on its own; start again from a fresh key frame.
  if (decoder.decodeQueueSize > 30) { decoder.reset(); keyed = false; send({ type: 'keyframe' }); return; }
  keyed = true;
  decoder.decode(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp: lastSeq * 16667, data: b.subarray(5) }));
}

// Each frame is drawn as soon as it decodes rather than at the next animation frame: waiting adds up to a refresh.
function draw(frame) {
  const fw = frame.displayWidth, fh = frame.displayHeight;
  if (canvas.width !== fw || canvas.height !== fh) { canvas.width = fw; canvas.height = fh; fitScreen(); }
  ctx.drawImage(frame, 0, 0, fw, fh);
  frame.close();
  shown++;
  hideVeil();
}

setInterval(() => send({ type: 'ack', seq: lastSeq, backlog: player ? player.backlog : decoder?.decodeQueueSize ?? 0 }), 100);
setInterval(() => {
  const now = performance.now();
  fps = shown * 1000 / (now - shownAt);
  shown = 0; shownAt = now;
  renderStats();
}, 1000);

document.addEventListener('visibilitychange', () => {
  if (document.hidden) { send({ type: 'pause' }); return; }
  keyed = false;
  send({ type: 'resume' });
});

function renderStats() {
  if (statsBox.hidden || !serverStats) return;
  const s = serverStats;
  statsBox.textContent = `decode  ${player ? 'mse' : 'webcodecs'}\nshown   ${fps.toFixed(0)} fps\nsent    ${s.fps.toFixed(0)} fps\nbitrate ${(s.bitrate / 1e6).toFixed(2)} Mbps\nscale   ${s.scale.toFixed(2)}\ndelay   ${s.delayMs} ms` + (s.dropped ? `\ndropped ${s.dropped}` : '');
}

const picture = () => (player ? { w: video.videoWidth, h: video.videoHeight } : { w: canvas.width, h: canvas.height });

/* ================= events ================= */
let evCount = 0;
function log(kind, text) {
  S.events.unshift({ kind, text, at: Date.now(), id: ++evCount });
  S.events.length = Math.min(S.events.length, 60);
  renderSec('events');
}

/* ================= apps and activity ================= */
function openApps() {
  S.es?.close();
  const es = new EventSource(dev('app'));
  S.es = es;
  es.onmessage = e => {
    const a = JSON.parse(e.data);
    if (a.id === S.app?.id && a.pid === S.app?.pid) return;
    S.app = a; S.cpu = []; S.mem = [];
    renderHeader(); renderSec('activity');
    log('app', a.home ? 'Home screen' : `Opened ${a.name || a.id}`);
  };
  es.onerror = () => {
    if (es.readyState !== EventSource.CLOSED || S.es !== es) return;
    S.noApps = true; S.app = null;
    renderHeader(); renderTools();
  };
}

const activityShown = () => !$('[data-toolspanel]').hidden && $('[data-sec=activity]:not(.shut)');
async function sample() {
  const a = S.app;
  if (!a || a.home || !S.ready || S.noUsage || document.hidden || !activityShown()) return;
  try {
    const u = await getJSON(dev(`usage?app=${enc(a.id)}&pid=${a.pid || 0}`));
    if (S.app !== a) return;
    S.cpu.push(u.cpu); S.mem.push(u.memMB);
    if (S.cpu.length > 60) { S.cpu.shift(); S.mem.shift(); }
    renderSec('activity');
  } catch (e) {
    if (e.status === 501) { S.noUsage = true; renderSec('activity'); }
  }
}
setInterval(sample, 1000);

function sparkline(series, max, color) {
  const W = 160, H = 30, n = 60;
  const top = Math.max(max, ...series) || 1;
  const pts = series.map((v, i) => [W - (series.length - 1 - i) * (W / (n - 1)), H - 2 - (v / top) * (H - 6)]);
  const line = pts.map((p, i) => `${i ? 'L' : 'M'}${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join('');
  return `<svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="none"><path d="M0 ${H - 0.5}H${W}" stroke="currentColor" opacity=".12" stroke-width="1" vector-effect="non-scaling-stroke"/><path d="${line}L${W} ${H}L${pts[0][0].toFixed(1)} ${H}Z" fill="${color}" opacity=".14"/><path d="${line}" fill="none" stroke="${color}" stroke-width="1.5" stroke-linejoin="round" vector-effect="non-scaling-stroke"/></svg>`;
}

/* ================= settings ================= */
async function loadSettings() {
  const id = S.id;
  try {
    const r = await getJSON(dev('settings'));
    if (S.id !== id) return;
    S.settings = { list: (r.settings ?? []).map(s => ({ ...s, options: s.options ?? [] })), values: r.values ?? {}, want: {}, sending: new Set() };
    renderSec('settings');
  } catch {
    if (S.id !== id) return;
    S.noSettings = true;
    renderTools();
  }
}

const optionLabel = (s, v) => s.kind === 'toggle' ? (v === 'on' ? 'On' : 'Off') : s.options?.find(o => o.value === v)?.label ?? v ?? '';
const stepIndex = (s, v) => Math.max(0, s.options.findIndex(o => o.value === v));
const pct = (s, i) => (s.options.length > 1 ? i / (s.options.length - 1) * 100 : 0);

function settingRow(s, v) {
  let ctl;
  if (s.kind === 'toggle') {
    ctl = `<button class="sw ctl${v === 'on' ? ' on' : ''}" data-set="${esc(s.key)}" role="switch" aria-checked="${v === 'on'}" aria-label="${esc(s.label)}"></button>`;
  } else if (s.kind === 'steps' && s.options.length) {
    const i = stepIndex(s, v);
    ctl = `<span class="sv">${esc(optionLabel(s, v))}</span><input class="ctl" type="range" min="0" max="${s.options.length - 1}" step="1" value="${i}" data-set="${esc(s.key)}" aria-label="${esc(s.label)}" style="--p:${pct(s, i)}%">`;
  } else if (s.options.length <= 3) {
    ctl = `<div class="seg ctl">${s.options.map(o => `<button class="${v === o.value ? 'on' : ''}" data-set="${esc(s.key)}" data-val="${esc(o.value)}">${esc(o.label)}</button>`).join('')}</div>`;
  } else {
    ctl = `<label class="sel ctl"><span>${esc(optionLabel(s, v))}</span>${ic('chev', 13, 2)}<select data-set="${esc(s.key)}" aria-label="${esc(s.label)}">${s.options.map(o => `<option value="${esc(o.value)}"${v === o.value ? ' selected' : ''}>${esc(o.label)}</option>`).join('')}</select></label>`;
  }
  return `<div class="set"><span class="sl">${esc(s.label)}</span>${ctl}</div>`;
}

// Patch one control in place: re-rendering the section would restart its switch transition.
function paintSet(key) {
  const s = S.settings?.list.find(x => x.key === key), v = S.settings?.values[key];
  const row = [...document.querySelectorAll('[data-b=settings] [data-set]')].find(e => e.dataset.set === key)?.closest('.set');
  if (!s || !row) return renderSec('settings');
  if (s.kind === 'toggle') {
    const b = row.querySelector('.sw');
    b.classList.toggle('on', v === 'on'); b.setAttribute('aria-checked', v === 'on');
  } else if (s.kind === 'steps' && s.options.length) {
    const i = stepIndex(s, v), r = row.querySelector('input');
    r.value = i; r.style.setProperty('--p', `${pct(s, i)}%`); row.querySelector('.sv').textContent = optionLabel(s, v);
  } else if (s.options.length <= 3) {
    row.querySelectorAll('button[data-set]').forEach(b => b.classList.toggle('on', b.dataset.val === v));
  } else {
    row.querySelector('select').value = v; row.querySelector('.sel span').textContent = optionLabel(s, v);
  }
}

// Optimistic: the control flips at once; rapid changes to one setting coalesce into the latest value.
async function setSetting(key, value, label) {
  const st = S.settings, id = S.id;
  st.values[key] = value; st.want[key] = { value, label };
  paintSet(key);
  if (st.sending.has(key)) return;
  st.sending.add(key);
  let sent = null;
  while (S.id === id && st.want[key] && st.want[key].value !== sent?.value) {
    const want = st.want[key];
    try {
      await post(dev('settings'), { key, value: want.value });
      sent = want; log('settings', want.label);
    } catch {
      delete st.want[key];
      if (S.id === id) {
        if (sent) st.values[key] = sent.value; else loadSettings();
        paintSet(key);
        toast(`Couldn't change ${esc(st.list.find(x => x.key === key)?.label ?? key)}`);
      }
      break;
    }
  }
  delete st.want[key]; st.sending.delete(key);
}

function wireSettings(root) {
  const apply = (key, value) => {
    const s = S.settings?.list.find(x => x.key === key);
    if (s && value !== S.settings.values[key]) setSetting(key, value, `${s.label}: ${optionLabel(s, value)}`);
  };
  root.addEventListener('click', e => {
    const t = e.target.closest('button[data-set]');
    if (!t) return;
    const key = t.dataset.set;
    apply(key, t.classList.contains('sw') ? (S.settings.values[key] === 'on' ? 'off' : 'on') : t.dataset.val);
  });
  root.addEventListener('change', e => {
    const t = e.target.closest('[data-set]');
    if (!t || t.tagName === 'BUTTON') return;
    const s = S.settings?.list.find(x => x.key === t.dataset.set);
    apply(t.dataset.set, t.type === 'range' ? s.options[Number(t.value)].value : t.value);
  });
  root.addEventListener('input', e => {
    const t = e.target.closest('input[type=range]');
    if (!t) return;
    const s = S.settings.list.find(x => x.key === t.dataset.set), i = Number(t.value);
    t.style.setProperty('--p', `${pct(s, i)}%`);
    t.previousElementSibling.textContent = s.options[i].label;
  });
}

/* ================= inspector ================= */
const EV_ICON = { tap: 'tap', swipe: 'swipe', home: 'home', press: 'tap', rotate: 'rotate', shot: 'shot', app: 'app', settings: 'sliders', device: 'phone' };
const SEC_OPEN = JSON.parse(localStorage.getItem('zoes-device-secs') || '{}');
const TITLES = { activity: 'Activity', events: 'Event log', settings: 'Settings' };
const sections = () => ['activity', 'events', 'settings'].filter(k => k === 'events' || (k === 'activity' ? S.features.apps && !S.noApps : S.features.settings && !S.noSettings));

const RENDER = {
  activity() {
    if (S.noUsage) return `<div class="empty">Activity isn't available on this device</div>`;
    if (!S.app || S.app.home) return `<div class="empty">${S.ready ? 'Open an app to measure it' : 'Waiting for activity data'}</div>`;
    if (!S.cpu.length) return `<div class="empty">Measuring ${esc(S.app.name || S.app.id)}…</div>`;
    const cpu = S.cpu.at(-1), mem = S.mem.at(-1);
    return `<div class="meter"><div class="l"><span>CPU</span><b>${cpu.toFixed(cpu < 10 ? 1 : 0)}%</b></div>${sparkline(S.cpu, 100, 'var(--cpu)')}</div>
      <div class="meter"><div class="l"><span>Memory</span><b>${mem} MB</b></div>${sparkline(S.mem, 0, 'var(--mem)')}</div>`;
  },
  events(b) {
    const seen = new Set([...b.querySelectorAll('[data-ev]')].map(e => e.dataset.ev));
    return S.events.length
      ? `<div class="events">${S.events.slice(0, 40).map(e => `<div class="ev${seen.size && !seen.has(String(e.id)) ? ' new' : ''}" data-ev="${e.id}"><span class="ei">${ic(EV_ICON[e.kind] ?? 'tap', 13)}</span><span class="ell">${esc(e.text)}</span><time>${clock(e.at)}</time></div>`).join('')}</div>`
      : `<div class="empty">Taps, buttons and app launches show here</div>`;
  },
  settings() {
    if (!S.settings) return `<div class="empty">${S.ready ? 'Reading settings…' : 'Waiting for the device'}</div>`;
    return S.settings.list.map(s => settingRow(s, S.settings.values[s.key])).join('') || `<div class="empty">No settings to change</div>`;
  },
};

function renderSec(key) {
  const b = document.querySelector(`[data-b="${key}"]`);
  if (!b) return;
  b.innerHTML = RENDER[key](b);
  const n = document.querySelector('[data-n="events"]');
  if (n) n.textContent = S.events.length || '';
}

function renderTools() {
  const body = $('[data-toolsbody]');
  body.innerHTML = sections().map(k => `<section class="sec${SEC_OPEN[k] === false ? ' shut' : ''}" data-sec="${k}"><button class="sec-h">${TITLES[k]}<span class="chev">${ic('chev', 13, 2)}</span>${k === 'events' ? '<span class="n" data-n="events"></span>' : ''}</button><div class="sec-b" data-b="${k}"></div></section>`).join('');
  sections().forEach(renderSec);
}

function wireTools(panel) {
  panel.addEventListener('click', e => {
    const h = e.target.closest('.sec-h');
    if (!h) return;
    const sec = h.parentElement;
    sec.classList.toggle('shut');
    SEC_OPEN[sec.dataset.sec] = !sec.classList.contains('shut');
    localStorage.setItem('zoes-device-secs', JSON.stringify(SEC_OPEN));
  });
  wireSettings(panel);
}

/* ================= toast and flash ================= */
function toast(html) {
  const scope = $('[data-scope]');
  scope.querySelector(':scope > .toast')?.remove();
  const el = document.createElement('div');
  el.className = 'toast';
  el.innerHTML = html;
  scope.appendChild(el);
  setTimeout(() => el.remove(), 2200);
}
function flash() {
  const f = document.createElement('div');
  f.className = 'flash';
  scr.appendChild(f);
  setTimeout(() => f.remove(), 360);
}

/* ================= actions ================= */
const PRESS = { home: 'Home', back: 'Back', app_switch: 'Recent apps', lock: 'Lock', volume_up: 'Volume up', volume_down: 'Volume down' };
function press(button) {
  if (!S.ready) return;
  send({ type: 'press', button });
  log(button === 'home' ? 'home' : 'press', PRESS[button] ?? button);
}

function rotate() {
  if (!S.ready) return;
  const p = picture(), landscape = p.w > p.h || (!p.w && S.screen.width > S.screen.height);
  const orientation = landscape ? 'portrait' : 'landscape_left';
  send({ type: 'rotate', orientation });
  log('rotate', `Rotated to ${landscape ? 'portrait' : 'landscape'}`);
}

// A small JPEG of the frame on screen, for the phone's attachment tile.
function thumb(side = 112) {
  const src = player ? video : canvas, sw = player ? video.videoWidth : canvas.width, sh = player ? video.videoHeight : canvas.height;
  if (!sw || !sh) return undefined;
  const k = side / Math.max(sw, sh), c = document.createElement('canvas');
  c.width = Math.round(sw * k); c.height = Math.round(sh * k);
  c.getContext('2d').drawImage(src, 0, 0, c.width, c.height);
  return c.toDataURL('image/jpeg', 0.8);
}

async function screenshot() {
  if (!S.ready) return;
  flash();
  try {
    const shot = await post(dev('screenshot'), {});
    tell({ kind: 'sim.shot', path: shot.path, thumb: thumb() });
    log('shot', 'Screenshot attached to chat');
    toast(`${ic('check', 14)}Attached to chat`);
  } catch (e) {
    if (e.status !== 501) { toast(`Screenshot failed: ${esc(e.message)}`); return; }
    // No folder to save into on this host: hand the picture to the browser instead.
    const a = document.createElement('a');
    a.href = dev('screenshot'); a.download = `${S.info?.name ?? 'device'}.png`;
    a.click();
    log('shot', 'Screenshot saved');
    toast(`${ic('check', 14)}Screenshot saved`);
  }
}

/* ================= header, dock, device menu ================= */
function renderHeader() {
  $('[data-devname]').textContent = S.info?.name ?? 'No device';
  $('[data-devos]').textContent = S.info?.os ?? '';
  const chip = $('[data-appchip]'), a = S.app;
  chip.hidden = !a || a.home || !S.features.apps;
  if (!chip.hidden) {
    const tile = `<span class="lt">${esc((a.name || a.id || '?')[0].toUpperCase())}</span>`;
    chip.innerHTML = `<img src="${esc(dev(`apps/${enc(a.id)}/icon`))}" alt=""><span class="ell">${esc(a.name || a.id)}</span><span class="v">${esc(a.version ?? '')}</span>`;
    chip.querySelector('img').addEventListener('error', e => e.target.outerHTML = tile);
  }
  document.querySelectorAll('[data-dock] .ib').forEach(b => { b.disabled = !S.ready; });
}

function renderDock() {
  const android = S.info?.platform === 'android';
  const b = (icon, tip, attr) => `<button class="ib" ${attr}>${ic(icon, 16)}<span class="tip">${tip}</span></button>`;
  const hw = (name, icon, tip) => b(icon, tip, `data-press="${name}"`);
  const sep = '<span class="sep"></span>';
  $('[data-dock]').innerHTML = S.info
    ? (android ? hw('back', 'back', 'Back') : '') + hw('home', 'home', 'Home <kbd>⇧⌘H</kbd>') + (android ? hw('app_switch', 'recents', 'Recent apps') : '')
      + sep + hw('lock', 'power', 'Lock') + hw('volume_down', 'voldown', 'Volume down') + hw('volume_up', 'volup', 'Volume up')
      + sep + b('shot', 'Screenshot <kbd>⌘S</kbd>', 'data-shot') + (S.features.rotate ? b('rotate', 'Rotate', 'data-rotate') : '')
    : '';
}

function renderAll() {
  renderDock(); renderHeader(); renderTools(); fitScreen();
  if (!S.info) showVeil('Loading devices…');
}

/* A press on the trigger never reaches the outside-press handler, so a second press shuts it. */
function popover(trigger, build) {
  let el = null;
  const close = () => { el?.remove(); el = null; trigger.classList.remove('on'); document.removeEventListener('pointerdown', close); };
  trigger.addEventListener('pointerdown', e => e.stopPropagation());
  trigger.addEventListener('click', () => {
    if (el) return close();
    el = build(close);
    el.addEventListener('pointerdown', e => e.stopPropagation());
    trigger.classList.add('on');
    document.addEventListener('pointerdown', close);
  });
}

function deviceMenu(anchor, close) {
  const m = document.createElement('div');
  m.className = 'menu';
  const row = d => `<button class="mi${d.id === S.id ? ' cur' : ''}" data-pick="${esc(d.id)}"><span class="ck">${d.id === S.id ? ic('check', 13, 2.4) : ''}</span><span class="ell">${esc(d.name)}</span><span class="os">${esc(d.os)}</span></button>`;
  const fill = () => {
    const on = S.devices.filter(d => d.booted), off = S.devices.filter(d => !d.booted);
    m.innerHTML = (on.length ? `<h6>Running</h6>${on.map(row).join('')}` : '') + (off.length ? `<h6>Not running</h6>${off.map(row).join('')}` : '');
  };
  fill();
  const r = anchor.getBoundingClientRect();
  m.style.top = r.bottom + 6 + 'px';
  m.style.left = Math.max(8, Math.min(r.left, innerWidth - 288)) + 'px';
  m.addEventListener('click', e => {
    const p = e.target.closest('[data-pick]');
    if (!p) return;
    close();
    if (p.dataset.pick !== S.id) connect(p.dataset.pick);
  });
  document.body.appendChild(m);
  loadDevices().then(() => m.isConnected && fill()).catch(() => {});
  return m;
}

/* ================= setup ================= */
async function showSetup() {
  document.body.classList.add('needs-setup');
  const el = $('[data-setup]');
  el.hidden = false;
  S.setup.checking = true;
  renderSetup();
  S.setup.reqs = await getJSON('api/setup').then(r => r.requirements ?? {}, () => ({}));
  S.setup.checking = false;
  renderSetup();
}

const PLATFORM = { ios: 'iOS', android: 'Android' };
function renderSetup() {
  const reqs = S.setup.reqs ?? {};
  const all = Object.entries(reqs).flatMap(([p, list]) => (list ?? []).map(r => ({ ...r, platform: p })));
  const missing = all.filter(r => !r.found);
  const fixable = missing.filter(r => r.install);
  const host = !!window.ipc;
  const row = r => {
    const cmd = !r.found && r.install ? `<div class="cmd"><span class="ell">${esc(r.install)}</span><button data-copy-cmd="${esc(r.install)}">Copy</button></div>` : '';
    const act = host && !r.found && !r.install && /xcode/i.test(r.name) ? '<button class="btn act" data-appstore>Open App Store</button>' : '';
    return `<div class="req ${r.found ? 'ok' : 'miss'}"><span class="st">${r.found ? SEAL : ic('warn', 18)}</span><div class="rt"><b>${esc(r.name)}</b><span class="d">${esc(r.found || r.why)}</span>${cmd}</div>${act}</div>`;
  };
  const groups = Object.entries(reqs).filter(([, list]) => list?.length)
    .map(([p, list]) => `<h6>${PLATFORM[p] ?? esc(p)}</h6>${list.map(r => row({ ...r })).join('')}`).join('');
  const notes = S.problems.map(p => `<div class="note">${esc(p.message ?? p)}</div>`).join('');
  const ready = S.setup.reqs && !missing.length;
  $('[data-setup]').innerHTML = `<div class="setup-card">
    <span class="setup-ic">${ic('phone', 22, 2)}</span>
    <h2>${ready ? 'No devices found' : 'Set up Zoes devices'}</h2>
    <p>${S.setup.reqs ? (ready ? 'Start a simulator or an emulator, then check again.' : `This machine needs ${missing.length > 1 ? 'a few things' : 'one more thing'} before it can show a simulator or emulator.`) : 'Checking this machine…'}</p>
    ${groups ? `<div class="reqs">${groups}</div>` : ''}
    <div class="setup-actions">
      ${host && fixable.length ? `<button class="btn${S.setup.asked ? '' : ' primary'}" data-ask>${ic('spark', 13, 2)}${S.setup.asked ? 'Ask again' : `Ask the agent to install ${fixable.length > 1 ? 'them' : 'it'}`}</button>` : ''}
      <button class="btn${S.setup.asked || !fixable.length || !host ? ' primary' : ''}" data-recheck ${S.setup.checking ? 'disabled' : ''}>${S.setup.checking ? 'Checking…' : 'Check again'}</button>
      ${QS.has('close') ? '<button class="btn" data-close-setup>Close</button>' : ''}
    </div>
    ${S.setup.asked ? `<div class="note">Sent to the agent in this session. Check again once it's done.</div>` : ''}${notes}
  </div>`;
  S.setup.fixable = fixable;
}

function copyText(text) {
  if (navigator.clipboard?.writeText) return navigator.clipboard.writeText(text);
  const t = document.createElement('textarea');
  t.value = text; t.style.cssText = 'position:fixed;opacity:0';
  document.body.appendChild(t); t.select();
  const ok = document.execCommand('copy');
  t.remove();
  return ok ? Promise.resolve() : Promise.reject(new Error('copy failed'));
}

$('[data-setup]').addEventListener('click', e => {
  if (e.target.closest('[data-ask]')) {
    const todo = S.setup.fixable.map(r => `${r.name} (\`${r.install}\`)`).join(' and ');
    S.setup.asked = true;
    tell({ kind: 'sim.ask', text: `Install what Zoes needs to show simulators and emulators on this machine: ${todo}.` });
    renderSetup();
  } else if (e.target.closest('[data-recheck]')) init();
  else if (e.target.closest('[data-appstore]')) tell({ kind: 'sim.appstore' });
  else if (e.target.closest('[data-close-setup]')) tell({ kind: 'sim.close' });
  else {
    const c = e.target.closest('[data-copy-cmd]');
    if (c) copyText(c.dataset.copyCmd).then(() => toast(`${ic('check', 14)}Copied`), () => toast('Select the command to copy it'));
  }
});

/* ================= layout: the screen fits the room, bezel and all ================= */
function fitScreen() {
  const box = $('[data-fitbox]'), frame = $('[data-dev]');
  const p = picture();
  let a = p.w && p.h ? p.w / p.h : S.screen.width / S.screen.height || 0.46;
  a = a || 0.46;
  const cs = getComputedStyle(box);
  const bw = box.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
  const bh = box.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
  const pad = matchMedia('(max-width:520px)').matches ? 0 : Math.round(Math.min(bw, bh) * 0.012 + 6);
  let h = bh - pad * 2, wd = h * a;
  if (wd > bw - pad * 2) { wd = bw - pad * 2; h = wd / a; }
  const short = Math.max(0, Math.min(wd, h));
  scr.style.width = Math.max(0, wd) + 'px'; scr.style.height = Math.max(0, h) + 'px';
  scr.style.setProperty('--srad', short * 0.135 + 'px');
  frame.style.setProperty('--bez', pad + 'px');
  frame.style.setProperty('--rad', short * 0.135 + pad + 'px');
}

/* ================= the live screen: touches and keys out ================= */
function wireScreen() {
  let down = null, last = null, raf = 0, dot = null;
  const held = new Set();
  const at = e => {
    const r = scr.getBoundingClientRect();
    return { x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) };
  };
  const showDot = p => {
    if (!dot) { dot = document.createElement('span'); dot.className = 'touch'; scr.appendChild(dot); }
    dot.style.left = p.x * 100 + '%'; dot.style.top = p.y * 100 + '%';
  };
  scr.addEventListener('pointerdown', e => {
    if (!S.ready || e.button > 0) return;
    e.preventDefault();
    scr.focus({ preventScroll: true });
    scr.setPointerCapture(e.pointerId);
    down = last = at(e);
    send({ type: 'touch', phase: 'down', ...down }); showDot(down);
  });
  scr.addEventListener('pointermove', e => {
    if (!down) return;
    last = at(e); showDot(last);
    if (!raf) raf = requestAnimationFrame(() => { raf = 0; if (down) send({ type: 'touch', phase: 'move', ...last }); });
  });
  const end = () => {
    if (!down) return;
    cancelAnimationFrame(raf); raf = 0;
    send({ type: 'touch', phase: 'up', ...last });
    const dx = last.x - down.x, dy = last.y - down.y;
    if (Math.hypot(dx, dy) < 0.012) log('tap', `Tap at ${down.x.toFixed(2)}, ${down.y.toFixed(2)}`);
    else log('swipe', `Swipe ${Math.abs(dy) > Math.abs(dx) ? (dy < 0 ? 'up' : 'down') : (dx < 0 ? 'left' : 'right')}`);
    down = null;
    const d = dot; dot = null; d?.classList.add('up'); setTimeout(() => d?.remove(), 220);
  };
  scr.addEventListener('pointerup', end);
  scr.addEventListener('pointercancel', end);

  const release = () => { for (const code of held) send({ type: 'key', code, down: false }); held.clear(); };
  scr.addEventListener('focus', () => kchip.classList.add('on'));
  scr.addEventListener('blur', () => { kchip.classList.remove('on'); release(); });
  scr.addEventListener('keydown', e => {
    if (e.metaKey && !e.shiftKey && e.code === 'KeyS') { e.preventDefault(); screenshot(); return; }
    if (e.metaKey && e.shiftKey && e.code === 'KeyH') { e.preventDefault(); press('home'); return; }
    if (!S.ready || e.metaKey || e.ctrlKey || e.altKey) return;
    if (S.features.keys) {
      e.preventDefault(); e.stopPropagation();
      if (!e.repeat || /^(Arrow|Backspace)/.test(e.code)) { held.add(e.code); send({ type: 'key', code: e.code, down: true }); }
      return;
    }
    const special = { Enter: '\n', Backspace: '\b', Tab: '\t', Escape: '\x1b' }[e.key];
    const text = special ?? (e.key.length === 1 ? e.key : null);
    if (text == null) return;
    e.preventDefault();
    send({ type: 'type', text });
  });
  scr.addEventListener('keyup', e => {
    if (!held.delete(e.code)) return;
    e.preventDefault(); e.stopPropagation();
    send({ type: 'key', code: e.code, down: false });
  });
  scr.addEventListener('paste', e => {
    const text = e.clipboardData?.getData('text');
    if (S.ready && text) { e.preventDefault(); send({ type: 'type', text }); }
  });
}

/* ================= mount ================= */
let inspector = localStorage.getItem('zoes-device-inspector') !== 'off';

function mount() {
  const devbtn = $('[data-devbtn]'), panel = $('[data-toolspanel]'), toggle = $('[data-tools-toggle]');
  devbtn.innerHTML = `${ic('phone', 15)}<span class="ell" data-devname></span><span class="os" data-devos></span>${ic('chev', 13, 2)}`;
  kchip.innerHTML = `${ic('key', 13)}<span>Typing goes to the device</span>`;
  toggle.innerHTML = `${ic('panel', 16)}<span class="tip">Inspector</span>`;
  const stats = $('[data-stats]');
  stats.innerHTML = `${ic('info', 16)}<span class="tip">Stream stats</span>`;
  stats.addEventListener('click', () => { statsBox.hidden = !statsBox.hidden; stats.classList.toggle('on', !statsBox.hidden); renderStats(); });
  // The phone app hides its own title bar and asks for the close button here, so the bar is one row.
  if (QS.has('close')) {
    const close = $('[data-close]');
    close.hidden = false;
    close.innerHTML = ic('x', 16);
    close.addEventListener('click', () => tell({ kind: 'sim.close' }));
  }
  // Narrow tabs open the inspector as an overlay; that choice isn't saved, so widening restores the docked preference.
  const narrow = matchMedia('(max-width:639px)');
  let overlay = false;
  const showInspector = () => { const open = narrow.matches ? overlay : inspector; panel.hidden = !open; toggle.classList.toggle('on', open); fitScreen(); };
  toggle.addEventListener('click', () => {
    if (narrow.matches) overlay = !overlay;
    else { inspector = !inspector; localStorage.setItem('zoes-device-inspector', inspector ? 'on' : 'off'); }
    showInspector();
  });
  narrow.addEventListener('change', () => { overlay = false; showInspector(); });
  showInspector();
  $('[data-dock]').addEventListener('click', e => {
    const b = e.target.closest('.ib');
    if (!b) return;
    if (b.dataset.press) press(b.dataset.press);
    else if ('shot' in b.dataset) screenshot();
    else if ('rotate' in b.dataset) rotate();
  });
  popover(devbtn, close => deviceMenu(devbtn, close));
  wireTools($('[data-toolsbody]'));
  wireScreen();
  new ResizeObserver(fitScreen).observe($('[data-fitbox]'));
  renderAll();
}

async function loadDevices() {
  const r = await getJSON('api/devices');
  S.devices = Array.isArray(r) ? r : r.devices ?? [];
  S.problems = r.problems ?? [];
}

async function init() {
  try {
    await loadDevices();
  } catch (e) {
    showVeil(`Couldn't list devices: ${e.message}`, false);
    setTimeout(init, 2000);
    return;
  }
  if (!S.devices.length) { showSetup(); return; }
  document.body.classList.remove('needs-setup');
  $('[data-setup]').hidden = true;
  const want = QS.get('device') || localStorage.getItem('zoes-device') || '';
  const first = S.devices.find(d => d.id === want) || S.devices.find(d => d.booted) || S.devices[0];
  connect(first.id);
}

mount();
if (useMse && !player) showVeil("This browser can't play the stream (no WebCodecs or Media Source).", false);
else init();
})();
