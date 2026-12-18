// Sign-in for the VMFA-225 pilot records site (Cloudflare Pages Functions).
//
// Every request passes through here. Nobody sees a page without a session cookie, and the only way to get one is
// "Sign in with Discord": the pilot approves it in Discord, and Discord tells us their roles in the squadron server.
//   - holds MEMBER_ROLE_ID (or an LSO role)  -> the site
//   - holds one of LSO_ROLE_IDS              -> also the parts marked data-lso (ratings, readiness, the PDF reports)
// No emails, no passwords, no user database: access follows the Discord role, checked at each sign-in (sessions
// last SESSION_DAYS, so taking a role away locks a pilot out within that time).
//
// Settings (Pages project secrets; .dev.vars for a local run):
//   DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET   the Discord application
//   GUILD_ID                                   the squadron's Discord server
//   MEMBER_ROLE_ID                             the role that lets a pilot in (comma list allowed)
//   LSO_ROLE_IDS                               comma list of roles that also see the LSO-only parts
//   SESSION_SECRET                             a long random string; signs the cookie
//   AGENT_KEY                                  the dev box's key for /api/agent/sync (region switching)
// and the QUEUE store (a KV namespace, bound in wrangler.toml) for region-switch requests.

const SESSION_DAYS = 7;
const COOKIE = "pr_session";
const STATE = "pr_state";
const API = "https://discord.com/api/v10";
const enc = new TextEncoder();

const b64u = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const unb64u = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const hmacKey = (secret) => crypto.subtle.importKey("raw", enc.encode(secret), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
const list = (s) => (s || "").split(",").map((x) => x.trim()).filter(Boolean);
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

async function seal(obj, secret) {
  const body = b64u(enc.encode(JSON.stringify(obj)));
  return body + "." + b64u(await crypto.subtle.sign("HMAC", await hmacKey(secret), enc.encode(body)));
}

async function unseal(token, secret) {
  try {
    const [body, sig] = (token || "").split(".");
    if (!body || !sig || !(await crypto.subtle.verify("HMAC", await hmacKey(secret), unb64u(sig), enc.encode(body)))) return null;
    const obj = JSON.parse(new TextDecoder().decode(unb64u(body)));
    return obj.exp > Date.now() / 1000 ? obj : null;
  } catch (e) {
    return null;
  }
}

function cookies(request) {
  const out = {};
  for (const part of (request.headers.get("Cookie") || "").split(";")) {
    const i = part.indexOf("=");
    if (i > 0) out[part.slice(0, i).trim()] = part.slice(i + 1).trim();
  }
  return out;
}

const setCookie = (name, value, maxAge) => `${name}=${value}; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=${maxAge}`;

// Only a path on this site may be a place to return to after sign-in.
const safeNext = (n) => (n && n.startsWith("/") && !n.startsWith("//") && !n.startsWith("/auth/") ? n : "/");

function page(title, inner, status, extraHeaders) {
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>${esc(title)}</title>
<style>body{margin:0;background:#0d1117;color:#c9d1d9;font:16px/1.5 "Segoe UI",Arial,sans-serif;display:flex;min-height:100vh;align-items:center;justify-content:center}
.box{background:#161b22;border:1px solid #30363d;border-radius:10px;padding:32px 36px;max-width:440px;text-align:center}img{height:96px}h1{color:#e6edf3;font-size:22px;margin:12px 0 4px}
p{color:#8b949e;font-size:14px}.btn{display:inline-block;background:#5865f2;color:#fff;border-radius:6px;padding:11px 22px;font-weight:600;text-decoration:none;margin-top:10px}.btn:hover{background:#4752c4}</style></head>
<body><div class="box"><img src="/patch.png" alt=""><h1>VMFA-225 Vikings &middot; Pilot Records</h1>${inner}</div></body></html>`;
  const headers = new Headers({ "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
  for (const [k, v] of extraHeaders || []) headers.append(k, v);
  return new Response(html, { status: status || 200, headers });
}

const signIn = (next, note) =>
  page("Sign in", `${note ? `<p>${note}</p>` : ""}<p>For squadron members. Sign in with the Discord account you use on the squadron server.</p>
<a class="btn" href="/auth/login?next=${encodeURIComponent(next)}">Sign in with Discord</a>`, 401);

async function login(url, env) {
  const state = b64u(crypto.getRandomValues(new Uint8Array(18)));
  const next = safeNext(url.searchParams.get("next"));
  const to = new URL("https://discord.com/oauth2/authorize");
  to.search = new URLSearchParams({
    client_id: env.DISCORD_CLIENT_ID, response_type: "code", redirect_uri: url.origin + "/auth/callback",
    scope: "identify guilds.members.read", state, prompt: "none",
  }).toString();
  return new Response(null, { status: 302, headers: { Location: to.toString(), "Set-Cookie": setCookie(STATE, state + "|" + encodeURIComponent(next), 600) } });
}

async function callback(url, request, env) {
  const [state, next] = (cookies(request)[STATE] || "").split("|");
  const code = url.searchParams.get("code");
  if (!code || !state || state !== url.searchParams.get("state")) return signIn("/", "That sign-in did not finish. Please try again.");
  const tok = await fetch(API + "/oauth2/token", {
    method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      client_id: env.DISCORD_CLIENT_ID, client_secret: env.DISCORD_CLIENT_SECRET, grant_type: "authorization_code", code,
      redirect_uri: url.origin + "/auth/callback",
    }),
  });
  if (!tok.ok) return signIn("/", "Discord did not accept that sign-in. Please try again.");
  const { access_token } = await tok.json();
  const res = await fetch(`${API}/users/@me/guilds/${env.GUILD_ID}/member`, { headers: { Authorization: "Bearer " + access_token } });
  const denied = (why) => page("No access", `<p>${why}</p><p>If that is wrong, ask squadron command for the role, then sign in again.</p><a class="btn" href="/auth/login">Try again</a>`, 403);
  if (res.status === 404) return denied("This Discord account is not a member of the squadron server.");
  if (!res.ok) return signIn("/", "Discord could not be reached. Please try again.");
  const member = await res.json();
  const roles = member.roles || [];
  const lso = list(env.LSO_ROLE_IDS).some((r) => roles.includes(r));
  if (!lso && !list(env.MEMBER_ROLE_ID).some((r) => roles.includes(r))) return denied("This Discord account does not hold the squadron role.");
  const user = member.user || {};
  const name = member.nick || user.global_name || user.username || "pilot";
  const session = await seal({ id: user.id, name, lso, exp: Math.floor(Date.now() / 1000) + SESSION_DAYS * 86400 }, env.SESSION_SECRET);
  // With nowhere particular to go, open the pilot's own page: the server nickname carries the callsign ("Raider 302 | Jedi").
  let dest = safeNext(decodeURIComponent(next || "/"));
  const cs = /\b(raider|venom)\W{0,2}(\d{3})\b/i.exec(name);
  if (dest === "/" && cs) {
    const own = `/pilots/${cs[1].toLowerCase()}-${cs[2]}`;
    const hit = await env.ASSETS.fetch(new URL(own, url.origin));
    if (hit.status === 200) dest = own;
  }
  const headers = new Headers({ Location: dest });
  headers.append("Set-Cookie", setCookie(COOKIE, session, SESSION_DAYS * 86400));
  headers.append("Set-Cookie", setCookie(STATE, "", 0));
  return new Response(null, { status: 302, headers });
}

// ---------------------------------------------------------------- switching a rig's ATC region (command only)
//
// Command asks on the status page; the request waits in the QUEUE store; the dev box (switch_agent.py, every minute)
// collects it and tells that rig's launcher on the LAN. The dev box only ever calls out: nothing here can reach the
// LAN, and a request can only name a rig and a region the dev box itself listed.
//   state  what the dev box last reported: {at, rigs: {name: {label, online, current[], regions[], flying[]}}}
//   queue  requests not finished yet       log  the last 40 finished requests
const STALE_S = 600; // no word from the dev box for this long: it is not running, so take no requests
const json = (obj, status) => new Response(JSON.stringify(obj), { status: status || 200, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" } });
const kvGet = async (env, key, def) => (await env.QUEUE.get(key, "json")) ?? def;
const kvPut = (env, key, value) => env.QUEUE.put(key, JSON.stringify(value));
const fresh = (state) => state && state.at && Date.now() / 1000 - state.at < STALE_S;

async function agentSync(request, env) {
  const key = (request.headers.get("Authorization") || "").replace(/^Bearer /, "");
  if (!env.AGENT_KEY || key.length !== env.AGENT_KEY.length || key !== env.AGENT_KEY) return json({ error: "no" }, 401);
  if (request.method !== "POST") return json({ error: "POST" }, 405);
  const body = await request.json().catch(() => ({}));
  if (body.state) await kvPut(env, "state", body.state);
  let queue = await kvGet(env, "queue", []);
  let changed = false;
  if (body.results && body.results.length) {
    const log = await kvGet(env, "log", []);
    for (const res of body.results) {
      const req = queue.find((q) => q.id === res.id);
      if (!req) continue;
      queue = queue.filter((q) => q.id !== res.id);
      log.unshift({ ...req, status: res.ok ? "done" : "failed", message: String(res.message || "").slice(0, 300), doneAt: Math.floor(Date.now() / 1000) });
    }
    await kvPut(env, "log", log.slice(0, 40));
    changed = true;
  }
  const todo = queue.filter((q) => q.status === "queued");
  for (const q of todo) { q.status = "running"; changed = true; }
  if (changed) await kvPut(env, "queue", queue);
  return json({ todo });
}

async function switchApi(url, request, env, who) {
  if (!who.lso) return json({ error: "Command only." }, 403);
  const state = await kvGet(env, "state", null);
  let queue = await kvGet(env, "queue", []);
  if (request.method === "GET") return json({ state, fresh: !!fresh(state), queue, log: await kvGet(env, "log", []), me: who.name });
  if (request.method !== "POST") return json({ error: "POST" }, 405);
  if (request.headers.get("Origin") !== url.origin) return json({ error: "Refused: not sent from this site." }, 403);
  const body = await request.json().catch(() => ({}));
  if (url.pathname === "/api/switch/cancel") {
    const req = queue.find((q) => q.id === body.id);
    if (!req || req.status !== "queued") return json({ error: "Too late to cancel: the dev box has already picked it up." }, 409);
    await kvPut(env, "queue", queue.filter((q) => q.id !== body.id));
    return json({ ok: true });
  }
  if (!fresh(state)) return json({ error: "The dev box has not reported for over 10 minutes, so nothing would carry this out. No request was made." }, 503);
  const rig = state.rigs && state.rigs[body.rig];
  if (!rig) return json({ error: "Unknown server." }, 400);
  if (!rig.online) return json({ error: rig.label + " is offline." }, 409);
  if (!(rig.regions || []).includes(body.region)) return json({ error: "That region is not available on " + rig.label + "." }, 400);
  if ((rig.current || []).length === 1 && rig.current[0] === body.region) return json({ error: rig.label + " is already on " + body.region + "." }, 409);
  if (queue.some((q) => q.rig === body.rig)) return json({ error: "A switch for " + rig.label + " is already waiting." }, 409);
  if ((rig.flying || []).length && !body.confirm) return json({ needConfirm: true, flying: rig.flying }, 409);
  const req = { id: b64u(crypto.getRandomValues(new Uint8Array(9))), rig: body.rig, label: rig.label, from: rig.current || [], region: body.region,
    by: who.name, byId: who.id, at: Math.floor(Date.now() / 1000), confirmed: !!body.confirm, flying: rig.flying || [], status: "queued" };
  queue.push(req);
  await kvPut(env, "queue", queue);
  return json({ ok: true, request: req });
}

export async function onRequest(context) {
  const { request, env } = context;
  const url = new URL(request.url);
  for (const k of ["DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET", "GUILD_ID", "MEMBER_ROLE_ID", "SESSION_SECRET"]) {
    if (!env[k]) return new Response("The site is not set up yet (" + k + " is missing).", { status: 503 });
  }
  if (url.pathname === "/auth/login") return login(url, env);
  if (url.pathname === "/auth/callback") return callback(url, request, env);
  if (url.pathname === "/auth/logout") return page("Signed out", `<p>You are signed out.</p><a class="btn" href="/auth/login">Sign in with Discord</a>`, 200, [["Set-Cookie", setCookie(COOKIE, "", 0)]]);
  if (url.pathname === "/patch.png") return context.next(); // the sign-in page's badge
  if (url.pathname === "/api/agent/sync") return agentSync(request, env); // the dev box, with its own key

  const who = await unseal(cookies(request)[COOKIE], env.SESSION_SECRET);
  if (!who) return url.pathname.startsWith("/api/") ? json({ error: "Sign in again." }, 401) : signIn(url.pathname + url.search);
  if (url.pathname === "/api/switch" || url.pathname === "/api/switch/cancel") return switchApi(url, request, env, who);
  if (!who.lso && /\/(report|status|command)(\.pdf|\.html)?$/i.test(url.pathname)) return page("Command only", "<p>This page is for LSOs and command.</p>", 403);

  const res = await context.next();
  const out = new Response(res.body, res);
  out.headers.set("Cache-Control", "private, no-store");
  out.headers.set("X-Robots-Tag", "noindex");
  if (!(res.headers.get("Content-Type") || "").includes("text/html")) return out;
  let rw = new HTMLRewriter()
    .on(".pv", { element: (e) => e.remove() }) // the "local preview" banner
    .on("header .r", { element: (e) => e.append(` &nbsp;&middot;&nbsp; <span style="font-weight:400">${esc(who.name)}${who.lso ? " (LSO)" : ""}</span> &nbsp;<a href="/auth/logout">Sign out</a>`, { html: true }) });
  if (!who.lso) rw = rw.on("[data-lso]", { element: (e) => e.remove() });
  return rw.transform(out);
}
