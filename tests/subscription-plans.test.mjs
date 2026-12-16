import { test, afterEach } from "node:test";
import assert from "node:assert/strict";
import { createRequire, registerHooks } from "node:module";
import { readFile } from "node:fs/promises";

const require = createRequire(import.meta.url);
const { Webhook } = require("svix");
const environment = {
  CLERK_SECRET_KEY: "test-clerk-key",
  CLERK_WEBHOOK_SIGNING_SECRET: `whsec_${Buffer.from("test-webhook-secret").toString("base64")}`,
  ZUPLO_ACCOUNT_NAME: "test-account",
  ZUPLO_API_KEY_SERVICE_BUCKET_NAME: "test-bucket",
  ZAPI_DEVELOPER_API_KEY: "test-zuplo-key",
};
globalThis.__tierTestEnvironment = environment;
const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === "@zuplo/runtime") return {
      url: "data:text/javascript,export const environment = globalThis.__tierTestEnvironment;",
      shortCircuit: true,
    };
    if (specifier.startsWith(".") && context.parentURL?.includes("/modules/") && !specifier.endsWith(".ts")) {
      return nextResolve(`${specifier}.ts`, context);
    }
    return nextResolve(specifier, context);
  },
});
const api = {
  ...await import("../modules/subscription-plans.ts"),
  ...await import("../modules/tiered-rate-limit.ts"),
  ...await import("../modules/tiered-quota.ts"),
  ...await import("../modules/consumer-ops.ts"),
  ...await import("../modules/consumer-page.ts"),
  createKey: (await import("../modules/create-api-keys.ts")).default,
  webhook: (await import("../modules/clerk-webhook.ts")).default,
};
hooks.deregister();
const originalFetch = globalThis.fetch;
afterEach(() => { globalThis.fetch = originalFetch; });
const context = { log: { info() {}, error() {} } };
const plans = (beans = "free", espresso = "free") => ({ beans: { tier: beans }, espresso: { tier: espresso } });
const json = (body, status = 200) => Response.json(body, { status });
const user = (plan = plans()) => ({ id: "user_test", primary_email_address_id: "email_primary",
  email_addresses: [{ id: "email_other", email_address: "other@example.test" }, { id: "email_primary", email_address: "primary@example.test" }],
  public_metadata: { subscription_plan: plan } });
const consumer = (name = "key-a") => ({ name, tags: { sub: "user_test", other: "kept" }, metadata: { other: "kept" } });
function request(path, plan = plans(), sub = "key-a") {
  const req = new Request(`https://example.test${path}`);
  req.user = { sub, data: { clerk_user_id: "user_test", subscription_plan: plan } };
  return req;
}
function signedEvent(type, data) {
  const body = JSON.stringify({ type, data });
  const id = "msg_test";
  const timestamp = new Date();
  const signature = new Webhook(environment.CLERK_WEBHOOK_SIGNING_SECRET).sign(id, timestamp, body);
  return new Request("https://example.test/v1/developer/webhooks/clerk", { method: "POST", body, headers: {
    "svix-id": id, "svix-timestamp": String(Math.floor(timestamp.getTime() / 1000)), "svix-signature": signature,
  } });
}

test("missing, malformed and legacy tiers default independently to Free", () => {
  for (const value of [undefined, null, "premium", [], { beans: { tier: "baller" } }, { beans: { tier: "Premium" } }]) {
    assert.deepEqual(api.normalizePlans(value), plans());
  }
  assert.deepEqual(api.normalizePlans({ beans: { tier: "plus" } }), plans("plus"));
});

test("all tiers have the specified rate and monthly allowances for both suites", async () => {
  for (const product of ["beans", "espresso"]) {
    for (const [tier, rate, quota] of [["free", 100, 5000], ["plus", 1000, 50000], ["premium", 10000, 500000]]) {
      const req = request(`/${product}/mcp`, plans(tier, tier));
      assert.deepEqual(api.rateLimit(req, context), { key: `user_test:${product}`, requestsAllowed: rate, timeWindowMinutes: 1 });
      assert.deepEqual(await api.getQuotaDetail(req, context, "quota"), { key: `user_test:${product}`, allowances: { requests: quota } });
    }
  }
});

test("keys and REST/MCP share suite identity; suites and tier changes preserve independence", () => {
  const first = api.requestEntitlement(request("/beans/articles", plans("plus"), "key-a"));
  const second = api.requestEntitlement(request("/beans/mcp", plans("premium"), "key-b"));
  const espresso = api.requestEntitlement(request("/espresso/events", plans("plus")));
  assert.equal(first.key, second.key);
  assert.notEqual(first.key, espresso.key);
  assert.equal(espresso.perMonth, 5000);
  assert.throws(() => api.requestEntitlement(request("/cortado/events")), /Unsupported/);
  const legacy = request("/beans/articles");
  delete legacy.user.data.clerk_user_id;
  assert.throws(() => api.requestEntitlement(legacy), /reconciliation/);
});

test("key creation ignores forged plans and email, using current Clerk metadata and primary email", async () => {
  let created;
  globalThis.fetch = async (url, options) => {
    if (url.startsWith("https://api.clerk.com/")) return json(user(plans("plus")));
    assert.match(url, /test-bucket\/consumers\?with-api-key=true$/);
    created = JSON.parse(options.body);
    return json({ name: created.name });
  };
  const req = new Request("https://example.test/v1/developer/api-key", { method: "POST", body: JSON.stringify({
    email: "forged@example.test", metadata: { subscription_plan: plans("premium", "premium") }, description: "My key",
  }) });
  req.user = { sub: "user_test" };
  await api.createKey(req, context);
  assert.deepEqual(created.metadata, { clerk_user_id: "user_test", subscription_plan: plans("plus") });
  assert.equal(created.tags.email, "primary@example.test");
  assert.equal(created.description, "My key");
});

test("key creation rejects anonymous callers and fails closed on Clerk errors", async () => {
  globalThis.fetch = async () => json({}, 503);
  const make = () => new Request("https://example.test/v1/developer/api-key", { method: "POST", body: "{}" });
  assert.equal((await api.createKey(make(), context)).status, 401);
  const req = make(); req.user = { sub: "user_test" };
  assert.equal((await api.createKey(req, context)).status, 503);
});

test("consumer synchronization paginates and preserves unrelated metadata and tags", async () => {
  const patches = [];
  globalThis.fetch = async (url, options) => {
    assert.match(url, /test-bucket/);
    if (options.method === "PATCH") { patches.push(JSON.parse(options.body)); return json({}); }
    const offset = new URL(url).searchParams.get("offset");
    return json({ data: offset === "2" ? [] : [consumer(offset === "0" ? "key-a" : "key-b")], offset: Number(offset), limit: 1 });
  };
  const result = await api.updateUserConsumers("user_test", { metadata: { subscription_plan: plans("plus") }, tags: { email: "new@example.test" } }, context);
  assert.deepEqual(result, { updated: 2, failed: 0 });
  assert.equal(patches.length, 2);
  assert.equal(patches[1].metadata.other, "kept");
  assert.equal(patches[0].tags.sub, "user_test");
  assert.equal(patches[0].tags.other, "kept");
});

test("signed user updates use current profile, repairing in-flight changes and duplicate events", async () => {
  let reads = 0;
  const patches = [];
  globalThis.fetch = async (url, options) => {
    if (url.startsWith("https://api.clerk.com/")) return json(user(plans(++reads === 1 ? "plus" : "premium")));
    if (options.method === "PATCH") { patches.push(JSON.parse(options.body)); return json({}); }
    return json({ data: [consumer()], offset: 0, limit: 100 });
  };
  const stale = { id: "user_test", public_metadata: { subscription_plan: plans() } };
  assert.equal((await api.webhook(signedEvent("user.updated", stale), context)).status, 200);
  assert.deepEqual(patches.at(-1).metadata.subscription_plan, plans("premium"));
  assert.equal((await api.webhook(signedEvent("user.updated", stale), context)).status, 200);
  assert.deepEqual(patches.at(-1).metadata.subscription_plan, plans("premium"));
});

test("missing status and tiers synchronize as Free without deleting keys", async () => {
  let patch;
  globalThis.fetch = async (url, options) => {
    if (url.startsWith("https://api.clerk.com/")) return json({ ...user(), public_metadata: {} });
    assert.notEqual(options.method, "DELETE");
    if (options.method === "PATCH") { patch = JSON.parse(options.body); return json({}); }
    return json({ data: [consumer()], offset: 0, limit: 100 });
  };
  assert.equal((await api.webhook(signedEvent("user.updated", { id: "user_test" }), context)).status, 200);
  assert.deepEqual(patch.metadata.subscription_plan, plans());
  assert.equal(patch.metadata.clerk_user_id, "user_test");
});

test("webhook listing and update failures request retries", async () => {
  for (const failure of ["list", "patch"]) {
    globalThis.fetch = async (url, options) => {
      if (url.startsWith("https://api.clerk.com/")) return json(user());
      if (failure === "list" || options.method === "PATCH") return json({}, 503);
      return json({ data: [consumer()], offset: 0, limit: 100 });
    };
    assert.equal((await api.webhook(signedEvent("user.updated", { id: "user_test" }), context)).status, 503);
  }
});

test("only user deletion revokes keys; billing events are ignored and signatures enforced", async () => {
  let deletes = 0;
  globalThis.fetch = async (_url, options) => {
    if (options.method === "DELETE") { deletes++; return new Response(null, { status: 204 }); }
    return json({ data: [consumer()], offset: 0, limit: 100 });
  };
  assert.equal((await api.webhook(signedEvent("subscriptionItem.canceled", { id: "item_test" }), context)).status, 200);
  assert.equal(deletes, 0);
  assert.equal((await api.webhook(signedEvent("user.deleted", { id: "user_test" }), context)).status, 200);
  assert.equal(deletes, 1);
  assert.equal((await api.webhook(new Request("https://example.test", { method: "POST", body: "{}" }), context)).status, 400);
});

test("suite policies preserve metering exemptions and share dynamic quota/rate functions", async () => {
  const policies = JSON.parse(await readFile("config/policies.json", "utf8")).policies;
  assert.equal(policies.find(p => p.name === "freeuser-quota-inbound").handler.options.quotaBy, "function");
  assert.equal(policies.find(p => p.name === "zuplo-api-key-inbound").handler.options.cacheTtlSeconds, 300);
  for (const product of ["beans", "espresso"]) {
    const spec = JSON.parse(await readFile(`config/${product}.oas.json`, "utf8"));
    for (const [path, item] of Object.entries(spec.paths)) {
      for (const operation of Object.values(item)) {
        const inbound = operation?.["x-zuplo-route"]?.policies?.inbound;
        if (!inbound) continue;
        if (inbound.includes("freeuser-quota-inbound")) assert.ok(inbound.includes("freeuser-rate-limit-inbound"));
        if (path.endsWith("/health")) assert.ok(!inbound.includes("freeuser-quota-inbound"));
      }
    }
  }
});

test("a delayed update for a deleted Clerk user cleans up keys instead of retrying forever", async () => {
  let deleted = 0;
  globalThis.fetch = async (url, options) => {
    if (url.startsWith("https://api.clerk.com/")) return json({}, 404);
    if (options.method === "DELETE") { deleted++; return new Response(null, { status: 204 }); }
    return json({ data: [consumer()], offset: 0, limit: 100 });
  };
  assert.equal((await api.webhook(signedEvent("user.updated", { id: "user_test" }), context)).status, 200);
  assert.equal(deleted, 1);
});

test("missing webhook configuration returns a retryable service error", async () => {
  const secret = environment.CLERK_WEBHOOK_SIGNING_SECRET;
  try {
    delete environment.CLERK_WEBHOOK_SIGNING_SECRET;
    assert.equal((await api.webhook(new Request("https://example.test", { method: "POST", body: "{}" }), context)).status, 503);
  } finally {
    environment.CLERK_WEBHOOK_SIGNING_SECRET = secret;
  }
});


test("v1 consumer pages omit total; full pages continue and short or empty pages stop", () => {
  assert.equal(api.parseConsumerPage({ data: [consumer()], offset: 0, limit: 1 }, 0).nextOffset, 1);
  assert.equal(api.parseConsumerPage({ data: [consumer()], offset: 1, limit: 2 }, 1).nextOffset, null);
  assert.equal(api.parseConsumerPage({ data: [], offset: 2, limit: 1 }, 2).nextOffset, null);
  for (const page of [null, {}, { data: [], offset: 0, limit: 0 },
    { data: [], offset: 1, limit: 10 }, { data: [{}], offset: 0, limit: 10 }]) {
    assert.throws(() => api.parseConsumerPage(page, 0), /Invalid consumer listing/);
  }
});
