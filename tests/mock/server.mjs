// Mock of the autoscaler contract (PLAN.md) for developing viz/. Not the real thing:
// the "60 s" window is 8 s and the cooldown 6 s so the click flow is quick.
import http from "node:http";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";

const WIN = 8000, COOLDOWN = 6000, CAP = 20;
const root = path.join(path.dirname(fileURLToPath(import.meta.url)), "../../viz");
const cfg = { min: 2, max: 5 };
const inst = new Map(); // name -> {id, hits:[ts]}
const logs = [], subs = new Set();
let atMaxLogged = false, rr = 0, lastScale = 0, lowSince = 0, status = "steady", busy = false, holdUntil = 0;

const stamp = () => new Date().toTimeString().slice(0, 8);
const hex = () => Math.random().toString(16).slice(2, 14).padEnd(12, "0");
const send = (res, data, event) => res.write(`${event ? `event: ${event}\n` : ""}data: ${JSON.stringify(data)}\n\n`);
function log(m) {
  const line = `[${stamp()}] ${m}`;
  logs.push(line);
  if (logs.length > 200) logs.shift();
  for (const r of subs) send(r, { message: line });
}
const add = (n) => inst.set(n, { id: hex(), hits: [] });
const names = () => [...inst.keys()].sort((a, b) => a.slice(4) - b.slice(4));
const count = (i, now = Date.now()) => (i.hits = i.hits.filter((t) => now - t < WIN)).length;

function instances() {
  return { instances: names().map((n) => { const i = inst.get(n), c = count(i);
    return { instance_name: n, container_id: i.id, requests_last_60s: c, capacity: CAP, utilization_percent: Math.round(c / CAP * 10000) / 100, status: "running" }; }) };
}
function statusBody() {
  const l = instances().instances, total = l.reduce((s, i) => s + i.requests_last_60s, 0);
  return { active_instances: l.length, min_instances: cfg.min, max_instances: cfg.max, capacity_per_instance: CAP, total_capacity: l.length * CAP,
    incoming_rpm: total, scaling_status: Date.now() < holdUntil ? status : (busy ? status : "steady"),
    average_utilization: l.length ? Math.round(total / (l.length * CAP) * 10000) / 100 : 0, scale_out_threshold: 80, scale_in_threshold: 20, scaling_cooldown: COOLDOWN / 1000 };
}
const push = () => { for (const r of subs) { send(r, statusBody(), "status"); send(r, instances(), "instances"); } };

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function tick() {
  const s = statusBody(), now = Date.now();
  if (s.average_utilization <= 80) atMaxLogged = false;
  if (busy) return push();
  if (s.average_utilization > 80 && s.active_instances < cfg.max) {
    lowSince = 0;
    if (now - lastScale < COOLDOWN) return push();
    busy = true; status = "scaling_out"; holdUntil = now + 5000;
    const n = `app-${Math.max(...names().map((x) => +x.slice(4))) + 1}`;
    log(`HIGH LOAD DETECTED. Average utilization: ${s.average_utilization}%.`); log(`Creating new instance ${n}...`); push();
    await sleep(1500); add(n); log(`Instance ${n} healthy.`); log("Nginx reloaded.");
    log(`Scaled out. Active instances: ${inst.size}.`);
    lastScale = Date.now(); busy = false;
  } else if (s.average_utilization > 80) {
    status = "at_max"; holdUntil = now + 2500;
    if (!atMaxLogged) { log("Maximum instance limit reached; cannot scale out."); atMaxLogged = true; }
  } else if (s.active_instances > cfg.min && s.average_utilization < 20) {
    status = "low_load"; holdUntil = now + 2500;
    lowSince ||= now;
    if (now - lowSince >= COOLDOWN && now - lastScale >= COOLDOWN) {
      const n = names().at(-1);
      busy = true; status = "scaling_in"; holdUntil = now + 5000;
      log(`LOW LOAD DETECTED. Average utilization: ${s.average_utilization}%.`); log(`Terminating ${n}.`); log("Nginx reloaded.");
      inst.delete(n); log(`Scaled in. Active instances: ${inst.size}.`);
      lastScale = Date.now(); lowSince = 0; busy = false;
    }
  } else lowSince = 0;
  push();
}

function config(body) {
  const bad = (f) => ({ error: `${f} must be an integer from 1 to 20`, field: f });
  const ok = (v) => Number.isInteger(v) && v >= 1 && v <= 20;
  if (body.min_instances === undefined && body.max_instances === undefined) return [400, { error: "nothing to update", field: "" }];
  if (body.min_instances !== undefined && !ok(body.min_instances)) return [400, bad("min_instances")];
  if (body.max_instances !== undefined && !ok(body.max_instances)) return [400, bad("max_instances")];
  const min = body.min_instances ?? cfg.min, max = body.max_instances ?? cfg.max;
  if (min > max) return [400, { error: "min_instances must not be greater than max_instances", field: "max_instances" }];
  cfg.min = min; cfg.max = max;
  log(`Configuration updated. Min: ${min}, Max: ${max}.`); tick();
  return [200, { min_instances: min, max_instances: max }];
}

const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css" };
http.createServer(async (req, res) => {
  let pathname;
  try { pathname = decodeURIComponent(new URL(req.url, "http://x").pathname); } catch { res.writeHead(400); return res.end("bad url"); }
  const json = (c, b) => { res.writeHead(c, { "Content-Type": "application/json" }); res.end(JSON.stringify(b)); };
  if (pathname === "/api/events") {
    res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" });
    logs.slice(-200).forEach((m) => send(res, { message: m }));
    send(res, statusBody(), "status"); send(res, instances(), "instances");
    subs.add(res); req.on("close", () => subs.delete(res));
  } else if (pathname === "/api/status") json(200, statusBody());
  else if (pathname === "/api/instances") json(200, instances());
  else if (pathname === "/api/config" && req.method === "POST") {
    let raw = ""; for await (const c of req) raw += c;
    let body; try { body = JSON.parse(raw); } catch { return json(400, { error: "invalid JSON", field: "" }); }
    json(...config(body ?? {}));
  } else if (pathname.startsWith("/proxy/")) {
    const names_ = names();
    if (!names_.length) return json(502, { error: "no instances" });
    const name = names_[rr++ % names_.length], i = inst.get(name);
    if (count(i) >= CAP) return json(429, { error: "overloaded", capacity: CAP, instance_name: name });
    i.hits.push(Date.now()); json(200, { instance_name: name });
  } else {
    const f = pathname === "/" ? "index.html" : pathname.slice(1);
    const file = path.resolve(root, f);
    if (!file.startsWith(root + path.sep)) { res.writeHead(404); return res.end("not found"); }
    try { const b = await readFile(file); res.writeHead(200, { "Content-Type": types[path.extname(f)] || "text/plain" }); res.end(b); }
    catch { res.writeHead(404); res.end("not found"); }
  }
}).listen(5103, "127.0.0.1", () => console.log("mock on http://127.0.0.1:5103"));

add("app-1"); add("app-2"); log("Autoscaler started.");
setInterval(tick, 2000);
