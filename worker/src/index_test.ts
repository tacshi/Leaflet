import { assertEquals } from "jsr:@std/assert@1";
import worker, { type Env, type RateLimit } from "./index.ts";

const ORIGIN = "https://leaflet-auth.example.workers.dev";

async function withSupabase(fn: (env: Env, sent: { auth?: string; form?: URLSearchParams }) => Promise<void>) {
  const sent: { auth?: string; form?: URLSearchParams } = {};
  const server = Deno.serve({ port: 0, onListen() {} }, async (req) => {
    sent.auth = req.headers.get("authorization") ?? undefined;
    sent.form = new URLSearchParams(await req.text());
    return Response.json({ access_token: "a", refresh_token: "r", expires_in: 3600, token_type: "Bearer" });
  });
  const env: Env = {
    CLIENT_ID: "leaflet-app",
    CLIENT_SECRET: "s3cret",
    SUPABASE_TOKEN_URL: `http://127.0.0.1:${server.addr.port}/v1/oauth/token`,
  };
  try {
    await fn(env, sent);
  } finally {
    await server.shutdown();
  }
}

function post(form: Record<string, string>): Request {
  return new Request(`${ORIGIN}/token`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(form),
  });
}

Deno.test("the redirect page sends the browser on to the app", async () => {
  const res = await worker.fetch(new Request(`${ORIGIN}/auth/supabase?code=c&state=s`), {} as Env);
  assertEquals(res.status, 200);
  const page = await res.text();
  assertEquals(page.includes(`location.replace("http://127.0.0.1:51741/auth/callback" + location.search)`), true);
  assertEquals(res.headers.get("content-security-policy"), "frame-ancestors 'none'");
  assertEquals(res.headers.get("x-frame-options"), "DENY");
});

Deno.test("the site association names the iOS apps for their web sessions", async () => {
  const req = () => new Request(`${ORIGIN}/.well-known/apple-app-site-association`);
  const res = await worker.fetch(req(), { APPLE_TEAM_ID: "ABCDE12345" } as Env);
  assertEquals(res.status, 200);
  assertEquals(res.headers.get("content-type"), "application/json");
  assertEquals(await res.json(), {
    webcredentials: { apps: ["ABCDE12345.app.capyvibe.leaflet", "ABCDE12345.app.capyvibe.leaflet.debug"] },
  });
  assertEquals((await worker.fetch(req(), {} as Env)).status, 404);
});

Deno.test("a code goes on with the secret, its verifier and the redirect URL", async () => {
  await withSupabase(async (env, sent) => {
    const res = await worker.fetch(
      post({
        grant_type: "authorization_code",
        client_id: "leaflet-app",
        code: "c",
        code_verifier: "v",
        redirect_uri: `${ORIGIN}/auth/supabase`,
      }),
      env,
    );
    assertEquals(res.status, 200);
    assertEquals((await res.json()).access_token, "a");
    assertEquals(sent.auth, "Basic " + btoa("leaflet-app:s3cret"));
    assertEquals(sent.form?.get("code_verifier"), "v");
    assertEquals(sent.form?.get("redirect_uri"), `${ORIGIN}/auth/supabase`);
    assertEquals(sent.form?.has("client_secret"), false);
  });
});

Deno.test("the form's media type is read in any case, with its parameters", async () => {
  await withSupabase(async (env, sent) => {
    const heard = () => sent.form?.get("refresh_token");
    const send = async (type: string): Promise<[number, string | null | undefined]> => {
      sent.form = undefined;
      const req = post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" });
      req.headers.set("Content-Type", type);
      const res = await worker.fetch(req, env);
      await res.body?.cancel();
      return [res.status, heard()];
    };
    for (const type of ["Application/X-WWW-Form-URLEncoded", "application/x-www-form-urlencoded; charset=UTF-8"]) {
      assertEquals(await send(type), [200, "r"], type);
    }
    for (const type of ["application/json", "application/x-www-form-urlencodedx", ""]) {
      assertEquals(await send(type), [415, undefined], type);
    }
  });
});

Deno.test("a refresh token goes on", async () => {
  await withSupabase(async (env, sent) => {
    const res = await worker.fetch(
      post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" }),
      env,
    );
    assertEquals(res.status, 200);
    assertEquals(sent.form?.get("refresh_token"), "r");
  });
});

Deno.test("anything else is refused before Supabase", async () => {
  await withSupabase(async (env, sent) => {
    const cases: [Record<string, string>, number][] = [
      [{ grant_type: "authorization_code", client_id: "other", code: "c", code_verifier: "v" }, 401],
      [{ grant_type: "authorization_code", client_id: "leaflet-app", code: "c" }, 400],
      [
        {
          grant_type: "authorization_code",
          client_id: "leaflet-app",
          code: "c",
          code_verifier: "v",
          redirect_uri: "https://evil.example/cb",
        },
        400,
      ],
      [{ grant_type: "client_credentials", client_id: "leaflet-app" }, 400],
    ];
    for (const [form, status] of cases) {
      const res = await worker.fetch(post(form), env);
      assertEquals(res.status, status, JSON.stringify(form));
      await res.body?.cancel();
    }
    assertEquals(sent.form, undefined);
    const res = await worker.fetch(new Request(`${ORIGIN}/token`), env);
    assertEquals(res.status, 404);
  });
});

Deno.test("Supabase out of reach fails as OAuth does", async () => {
  const env: Env = {
    CLIENT_ID: "leaflet-app",
    CLIENT_SECRET: "s3cret",
    SUPABASE_TOKEN_URL: "http://127.0.0.1:1/token",
  };
  const res = await worker.fetch(
    post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" }),
    env,
  );
  assertEquals(res.status, 502);
  assertEquals((await res.json()).error, "server_error");
});

Deno.test("token exchanges are rate limited by address", async () => {
  await withSupabase(async (env, sent) => {
    const keys: string[] = [];
    let left = 1;
    const limit: RateLimit = {
      limit: ({ key }) => {
        keys.push(key);
        return Promise.resolve({ success: left-- > 0 });
      },
    };
    const req = () => {
      const r = post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" });
      r.headers.set("CF-Connecting-IP", "203.0.113.7");
      return r;
    };
    assertEquals((await worker.fetch(req(), { ...env, TOKEN_LIMIT: limit })).status, 200);
    sent.form = undefined;
    const res = await worker.fetch(req(), { ...env, TOKEN_LIMIT: limit });
    assertEquals([res.status, (await res.json()).error], [429, "slow_down"]);
    assertEquals(sent.form, undefined);
    assertEquals(keys, ["203.0.113.7", "203.0.113.7"]);
  });
});

Deno.test("IPv6 addresses normalize to /64, oversized bodies are rejected, and refuse sets no-store", async () => {
  await withSupabase(async (env) => {
    const keys: string[] = [];
    const limit: RateLimit = {
      limit: ({ key }) => {
        keys.push(key);
        return Promise.resolve({ success: true });
      },
    };
    const r1 = post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" });
    r1.headers.set("CF-Connecting-IP", "2001:db8:abcd:1::42");
    assertEquals((await worker.fetch(r1, { ...env, TOKEN_LIMIT: limit })).status, 200);
    const r2 = post({ grant_type: "refresh_token", client_id: "leaflet-app", refresh_token: "r" });
    r2.headers.set("CF-Connecting-IP", "2001:0db8:abcd:0001:ffff::99");
    assertEquals((await worker.fetch(r2, { ...env, TOKEN_LIMIT: limit })).status, 200);
    assertEquals(keys, ["2001:0db8:abcd:0001::/64", "2001:0db8:abcd:0001::/64"]);

    const big = new Request(`${ORIGIN}/token`, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: "a=".concat("x".repeat(20_000)),
    });
    const res = await worker.fetch(big, env);
    assertEquals(res.status, 413);
    assertEquals(res.headers.get("cache-control"), "no-store");
    await res.body?.cancel();
  });
});
