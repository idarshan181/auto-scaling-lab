const POOL_URL = "/proxy/";
const MAX_LINES = 300;
const SLOTS = 20;
const MAX_DOTS = 40;
const INKS = ["#2f6fd6", "#f2b134", "#2e9b5d", "#b06bd6", "#4fc3c7"];
const reduced = matchMedia("(prefers-reduced-motion: reduce)");
const $ = (id) => document.getElementById(id);

let rate = 0, timer = null, inFlight = 0, rejected = 0, dots = 0;
let limitsShown = false, firstInstances = true;
const rails = new Map(); // instance_name -> {el, slots, count, claim, ...fields}

const STATUS_TEXT = { steady: "Steady", scaling_out: "Scaling out", at_max: "At max", low_load: "Low load", scaling_in: "Scaling in" };

// ---- traffic generator ----
function setRate(n) {
  rate = Math.max(0, Math.min(50, n));
  $("rps-slider").value = rate;
  $("rps-value").textContent = `${rate} req/s`;
  for (const id of ["load-down", "load-off"]) $(id).disabled = rate === 0;
  clearInterval(timer);
  // 2 requests per tick from 10 req/s (brief); the interval is stretched so the real rate matches the readout.
  timer = rate > 0 ? setInterval(burst, Math.max(20, Math.floor((1000 * perTick()) / rate))) : null;
}
const perTick = () => (rate >= 10 ? 2 : 1);
function burst() {
  for (let i = 0; i < perTick(); i++) {
    if (inFlight >= 200) return;
    inFlight++;
    fetch(POOL_URL, { cache: "no-store" })
      .then(async (res) => {
        const ok = res.status === 200;
        if (res.status === 429) {
          $("refused-total").textContent = String(++rejected);
          $("refused").classList.add("some");
        }
        if (!ok && res.status !== 429) return;
        const rail = rails.get((await res.json().catch(() => ({}))).instance_name);
        if (!rail) return;
        if (!ok) { rail.rej.push(Date.now()); showRejects(rail); }
        sendDot(rail, ok);
      })
      .catch(() => {})
      .finally(() => inFlight--);
  }
}

// One dot per real response: it rides the instance's line into the slot it took, or stops red at a full rail.
function sendDot(r, ok) {
  if (reduced.matches || dots >= MAX_DOTS) return;
  const idx = ok ? Math.min(SLOTS - 1, r.count + r.claim++) : -1;
  const track = r.el.querySelector(".track");
  const base = track.getBoundingClientRect().left;
  const first = r.slots[0].getBoundingClientRect();
  const target = ok ? r.slots[idx].getBoundingClientRect() : null;
  const start = parseFloat(getComputedStyle(track).getPropertyValue("--terminus")) || 10;
  const x = ok ? target.left + target.width / 2 - 6 - base - start : first.left - 14 - base - start;
  const dot = document.createElement("span");
  dot.className = ok ? "dot" : "dot rej";
  track.appendChild(dot);
  dots++;
  const travel = dot.animate([{ transform: "translateX(0)" }, { transform: `translateX(${x}px)` }], {
    duration: ok ? 450 : 380, easing: "cubic-bezier(0.3, 0.6, 0.3, 1)", fill: "forwards",
  });
  travel.finished.then(() => {
    if (ok) r.slots[idx].classList.add("on");
    return dot.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 180, easing: "steps(2, jump-none)", fill: "forwards" }).finished;
  }).catch(() => {}).finally(() => { dot.remove(); dots--; });
}

// 429s per rail over the slots' 60 s window: shows which rail is turning traffic away once the red dots fade.
function showRejects(r, now = Date.now()) {
  while (r.rej.length && now - r.rej[0] >= 60000) r.rej.shift();
  r.stamp.textContent = r.rej.length ? `429 ×${r.rej.length}` : "";
}

// ---- log ----
// Newest first, like ticket tape: the latest line sits under the heading, in view without scrolling.
function logLine(text) {
  const log = $("journal-lines");
  const div = document.createElement("div");
  div.className = /DETECTED/.test(text) ? "entry cause" : /Scaled (out|in)\./.test(text) ? "entry act" : "entry";
  div.textContent = text;
  log.prepend(div);
  while (log.children.length > MAX_LINES) log.lastChild.remove();
}

// ---- the pass ----
function setValue(id, text, snap) {
  const el = $(id);
  if (el.textContent === text) return;
  el.textContent = text;
  if (snap && !reduced.matches) { el.classList.remove("snap"); void el.offsetWidth; el.classList.add("snap"); }
}
function renderStatus(s) {
  setValue("fleet-now", String(s.active_instances), true);
  $("fleet-cap").textContent = `of ${s.max_instances} max`;
  setValue("stat-limits", `${s.min_instances} / ${s.max_instances}`);
  setValue("stat-room", String(s.total_capacity));
  setValue("stat-demand", String(s.incoming_rpm));
  setValue("stat-load", `${s.average_utilization}%`);
  setValue("verdict", STATUS_TEXT[s.scaling_status] || String(s.scaling_status), true);
  if (!limitsShown) {
    limitsShown = true;
    for (const input of limitInputs()) input.value = s[input.name];
  }
}

// ---- rails, diffed by instance_name ----
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
function makeRail(name) {
  const root = el("article", "rail");
  const n = Number(name.split("-").pop()) || 1;
  root.style.setProperty("--ink", INKS[(n - 1) % INKS.length]);
  const head = el("header", "rail-head");
  const r = { el: root, count: 0, claim: 0, slots: [], rej: [] };
  r.badge = el("span", "badge");
  r.cid = el("span", "cid");
  r.stamp = el("b", "stamp");
  r.stamp.setAttribute("aria-hidden", "true"); // the slots' label carries the count
  head.append(el("span", "stop"), el("h3", "", name), r.badge, r.cid, r.stamp);
  const track = el("div", "track");
  r.slotBox = el("div", "slots");
  r.slotBox.setAttribute("role", "img");
  for (let i = 0; i < SLOTS; i++) r.slots.push(r.slotBox.appendChild(el("i")));
  track.append(el("span", "line"), r.slotBox);
  const figs = el("dl", "rail-figs");
  for (const [key, label] of [["req", "Requests (60s)"], ["cap", "Capacity"]]) {
    const d = el("div");
    r[key] = el("dd");
    d.append(el("dt", "", label), r[key]);
    figs.appendChild(d);
  }
  r.util = el("p", "util");
  figs.appendChild(r.util);
  root.append(head, track, figs);
  return r;
}
function updateRail(r, i) {
  const util = Number(i.utilization_percent) || 0;
  const cap = Number(i.capacity) || SLOTS;
  r.count = Number(i.requests_last_60s) || 0;
  r.claim = 0;
  r.req.textContent = String(r.count);
  r.cap.textContent = String(i.capacity ?? "—");
  r.util.replaceChildren("Utilization ", el("b", "", `${util}%`));
  r.badge.textContent = i.status || "unknown";
  r.cid.textContent = i.container_id || "";
  const filled = Math.min(SLOTS, Math.round((r.count / cap) * SLOTS));
  r.slots.forEach((s, k) => s.classList.toggle("on", k < filled));
  showRejects(r);
  r.slotBox.setAttribute("aria-label", `${r.count} of ${cap} requests in the last 60 seconds` + (r.rej.length ? `, ${r.rej.length} rejected (429)` : ""));
  r.el.classList.toggle("high", util >= 80);
  r.el.classList.toggle("down", i.status !== "running");
}
function renderInstances(list) {
  const box = $("rail-list");
  const seen = new Set(list.map((i) => i.instance_name));
  for (const [name, r] of rails) {
    if (seen.has(name)) continue;
    rails.delete(name);
    if (reduced.matches) r.el.remove();
    else { r.el.classList.add("leaving"); setTimeout(() => r.el.remove(), 320); }
  }
  for (const i of list) {
    let r = rails.get(i.instance_name);
    if (!r) {
      r = makeRail(i.instance_name);
      rails.set(i.instance_name, r);
      const fresh = !firstInstances && !reduced.matches;
      if (fresh) r.el.classList.add("entering");
      box.appendChild(r.el);
      if (fresh) requestAnimationFrame(() => requestAnimationFrame(() => {
        r.el.classList.remove("entering");
        r.el.classList.add("new"); // the rail that just opened
        setTimeout(() => r.el.classList.remove("new"), 3000);
      }));
    }
    updateRail(r, i);
  }
  // DOM order = list order (sorted by suffix); move a rail only when out of place.
  const live = [...box.children].filter((c) => !c.classList.contains("leaving") && !c.classList.contains("nothing"));
  list.forEach((i, idx) => {
    const node = rails.get(i.instance_name).el;
    if (live[idx] !== node) box.insertBefore(node, live[idx] || null);
  });
  firstInstances = false;
  const note = box.querySelector(".nothing");
  if (!list.length && !note) box.appendChild(el("p", "nothing", "No instances reported."));
  else if (list.length && note) note.remove();
}

// ---- SSE ----
function connect() {
  const es = new EventSource("/api/events");
  // The server replays the last 200 lines on every connect: start the log over.
  es.onopen = () => $("journal-lines").replaceChildren();
  es.onmessage = (ev) => {
    try { const d = JSON.parse(ev.data); if (d.message) logLine(d.message); } catch { logLine(ev.data); }
  };
  es.addEventListener("status", (ev) => { try { renderStatus(JSON.parse(ev.data)); } catch {} });
  es.addEventListener("instances", (ev) => { try { renderInstances(JSON.parse(ev.data).instances || []); } catch {} });
  es.onerror = () => { es.close(); setTimeout(connect, 3000); };
}

// ---- instance limits form ----
// Each input is named after the /api/config field it edits.
const limitInputs = () => [...$("limits-form").querySelectorAll("input")];

// problems is keyed by field name; any other key is shown above the button.
function report(problems) {
  for (const input of limitInputs()) {
    const text = problems[input.name] || "";
    input.parentElement.querySelector(".problem").textContent = text;
    input.setAttribute("aria-invalid", String(text !== ""));
  }
  $("limits-problem").textContent = problems.other || "";
}

async function saveLimits(event) {
  event.preventDefault();
  const wanted = {}, problems = {};
  for (const input of limitInputs()) {
    const n = Number(input.value);
    if (Number.isInteger(n) && n >= 1 && n <= 20) wanted[input.name] = n;
    else problems[input.name] = "Enter a whole number from 1 to 20.";
  }
  report(problems);
  if (Object.keys(problems).length) return;
  const reply = await fetch("/api/config", {
    method: "POST",
    body: JSON.stringify(wanted),
    headers: { "Content-Type": "application/json" },
  }).catch(() => null);
  if (!reply) return report({ other: "Could not reach the server." });
  if (reply.ok) return;
  const { field, error = `Request failed (${reply.status}).` } = await reply.json().catch(() => ({}));
  report({ [limitInputs().some((i) => i.name === field) ? field : "other"]: error });
}

// ---- controls ----
for (const [id, step] of [["load-up", 5], ["load-down", -5], ["load-off", -Infinity]]) {
  $(id).addEventListener("click", () => setRate(rate + step));
}
$("rps-slider").addEventListener("input", (event) => setRate(event.target.valueAsNumber));
$("limits-form").addEventListener("submit", saveLimits);
connect();
