export interface RateLimit {
  limit(options: { key: string }): Promise<{ success: boolean }>;
}

export interface Env {
  CLIENT_ID: string;
  CLIENT_SECRET: string;
  APPLE_TEAM_ID?: string;
  TOKEN_LIMIT?: RateLimit;
  SUPABASE_TOKEN_URL?: string;
}

const TOKEN_TIMEOUT_MS = 20_000;

const LOOPBACK = "http://127.0.0.1:51741/auth/callback";

const IOS_APPS = ["app.capyvibe.leaflet", "app.capyvibe.leaflet.debug"];

function siteAssociation(env: Env): Response {
  if (!env.APPLE_TEAM_ID) return new Response("Not found", { status: 404 });
  return Response.json({ webcredentials: { apps: IOS_APPS.map((id) => `${env.APPLE_TEAM_ID}.${id}`) } }, {
    headers: { "Cache-Control": "max-age=3600" },
  });
}

const PAGE = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>Leaflet</title>
<script>location.replace(${JSON.stringify(LOOPBACK)} + location.search);</script>
<style>
  body { font: 16px -apple-system, system-ui, sans-serif; display: grid; place-items: center; height: 90vh; margin: 0; color: #16181d; background: #fff; }
  p { color: #565c67; margin: 0; }
  @media (prefers-color-scheme: dark) { body { color: #e8e9ec; background: #16181d; } p { color: #9aa0aa; } }
</style>
</head>
<body>
<div style="text-align:center">
  <h2 style="margin:0 0 8px">Returning to Leaflet…</h2>
  <p>If nothing happens, open Leaflet and sign in with Supabase again.</p>
</div>
</body>
</html>`;

const MAX_TOKEN_BODY = 16 * 1024;

function refuse(status: number, error: string, description: string): Response {
  return Response.json({ error, error_description: description }, {
    status,
    headers: { "Cache-Control": "no-store" },
  });
}

async function readBodyCapped(request: Request, maxBytes: number): Promise<string | null> {
  const len = request.headers.get("content-length");
  if (len !== null && Number(len) > maxBytes) return null;
  if (!request.body) return "";
  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > maxBytes) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    merged.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return new TextDecoder().decode(merged);
}

export function rateLimitKey(raw: string): string {
  const ip = raw.trim().toLowerCase();
  if (!ip.includes(":")) return ip;
  const clean = ip.split("%", 1)[0];
  const parts = clean.split("::");
  if (parts.length > 2) return ip;
  const left = parts[0] ? parts[0].split(":") : [];
  const right = parts.length === 2 && parts[1] ? parts[1].split(":") : [];
  const missing = 8 - (left.length + right.length);
  if (missing < 0 || (parts.length === 1 && missing !== 0)) return ip;
  const groups = [...left, ...Array<string>(missing).fill("0"), ...right];
  if (groups.length !== 8 || groups.some((g) => !/^[0-9a-f]{1,4}$/.test(g))) return ip;
  return groups.slice(0, 4).map((g) => g.padStart(4, "0")).join(":") + "::/64";
}

// The media type of a Content-Type header, without its parameters, in lower
// case: media types are case-insensitive (RFC 9110 §8.3.1).
function mediaType(header: string | null): string {
  return (header ?? "").split(";", 1)[0].trim().toLowerCase();
}

async function token(request: Request, env: Env): Promise<Response> {
  if (mediaType(request.headers.get("content-type")) !== "application/x-www-form-urlencoded") {
    return refuse(415, "invalid_request", "Send the form url-encoded.");
  }
  const rawBody = await readBodyCapped(request, MAX_TOKEN_BODY);
  if (rawBody === null) {
    return refuse(413, "invalid_request", "Request body too large.");
  }
  const form = new URLSearchParams(rawBody);
  if (form.get("client_id") !== env.CLIENT_ID) {
    return refuse(401, "invalid_client", "This proxy serves Leaflet only.");
  }
  const out = new URLSearchParams({ grant_type: form.get("grant_type") ?? "" });
  switch (out.get("grant_type")) {
    case "authorization_code": {
      const code = form.get("code"), verifier = form.get("code_verifier");
      const redirect = new URL("/auth/supabase", request.url).href;
      if (!code || !verifier) return refuse(400, "invalid_request", "A code goes with its PKCE verifier.");
      if (form.get("redirect_uri") !== redirect) return refuse(400, "invalid_grant", "Unknown redirect URL.");
      out.set("code", code);
      out.set("code_verifier", verifier);
      out.set("redirect_uri", redirect);
      break;
    }
    case "refresh_token": {
      const refresh = form.get("refresh_token");
      if (!refresh) return refuse(400, "invalid_request", "No refresh token.");
      out.set("refresh_token", refresh);
      break;
    }
    default:
      return refuse(400, "unsupported_grant_type", "Only codes and refresh tokens.");
  }
  let res: Response;
  try {
    res = await fetch(env.SUPABASE_TOKEN_URL ?? "https://api.supabase.com/v1/oauth/token", {
      method: "POST",
      headers: {
        "Content-Type": "application/x-www-form-urlencoded",
        "Accept": "application/json",
        "Authorization": "Basic " +
          btoa(`${encodeURIComponent(env.CLIENT_ID)}:${encodeURIComponent(env.CLIENT_SECRET)}`),
      },
      body: out,
      signal: AbortSignal.timeout(TOKEN_TIMEOUT_MS),
    });
  } catch (e) {
    console.error("token endpoint:", e);
    return refuse(502, "server_error", "Supabase could not be reached. Try again.");
  }
  return new Response(res.body, {
    status: res.status,
    headers: { "Content-Type": res.headers.get("Content-Type") ?? "application/json", "Cache-Control": "no-store" },
  });
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const { pathname } = new URL(request.url);
    if ((pathname === "/auth/supabase" || pathname === "/auth/supabase/") && request.method === "GET") {
      return new Response(PAGE, {
        headers: {
          "Content-Type": "text/html; charset=utf-8",
          "Cache-Control": "no-store",
          "Referrer-Policy": "no-referrer",
          // The page hands an OAuth code to the app: no other site frames it.
          "Content-Security-Policy": "frame-ancestors 'none'",
          "X-Frame-Options": "DENY",
        },
      });
    }
    if (pathname === "/.well-known/apple-app-site-association" && request.method === "GET") {
      return siteAssociation(env);
    }
    if (pathname === "/token" && request.method === "POST") {
      if (!env.CLIENT_SECRET) return refuse(500, "server_error", "The proxy has no client secret.");
      const caller = rateLimitKey(request.headers.get("CF-Connecting-IP") ?? "");
      if (env.TOKEN_LIMIT && !(await env.TOKEN_LIMIT.limit({ key: caller })).success) {
        return refuse(429, "slow_down", "Too many sign-ins from here. Try again in a minute.");
      }
      return await token(request, env);
    }
    return new Response("Not found", { status: 404 });
  },
};
