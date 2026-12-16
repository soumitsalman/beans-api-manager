// Node 24+: native TypeScript stripping loads the shared normalization rules.
import { normalizePlans } from "../modules/subscription-plans.ts";
import { parseConsumerPage } from "../modules/consumer-page.ts";

const apply = process.argv.includes("--apply");
const required = ["CLERK_SECRET_KEY", "ZUPLO_ACCOUNT_NAME", "ZUPLO_API_KEY_SERVICE_BUCKET_NAME", "ZAPI_DEVELOPER_API_KEY"];
for (const name of required) {
  if (!process.env[name]) throw new Error(`Missing ${name}`);
}
const base = `https://dev.zuplo.com/v1/accounts/${process.env.ZUPLO_ACCOUNT_NAME}/key-buckets/${process.env.ZUPLO_API_KEY_SERVICE_BUCKET_NAME}`;
async function json(url, token, options = {}) {
  const response = await fetch(url, {
    ...options,
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
    signal: AbortSignal.timeout(10_000),
  });
  if (!response.ok) throw new Error(`Request failed (${response.status})`);
  return response.status === 204 ? {} : response.json();
}

// Fetch all pages before mutation so changes cannot affect pagination.
const consumers = [];
for (let offset = 0; ;) {
  const page = parseConsumerPage(
    await json(`${base}/consumers?limit=100&offset=${offset}`, process.env.ZAPI_DEVELOPER_API_KEY), offset,
  );
  consumers.push(...page.data);
  if (page.nextOffset === null) break;
  offset = page.nextOffset;
}
let changed = 0;
let skipped = 0;
for (const consumer of consumers) {
  const userId = consumer.tags?.sub;
  if (typeof userId !== "string" || !userId.startsWith("user_")) {
    skipped++;
    continue;
  }
  const user = await json(`https://api.clerk.com/v1/users/${encodeURIComponent(userId)}`, process.env.CLERK_SECRET_KEY);
  if (user.id !== userId) throw new Error("Unexpected Clerk user identity");
  const metadata = {
    ...consumer.metadata,
    clerk_user_id: userId,
    subscription_plan: normalizePlans(user.public_metadata?.subscription_plan),
  };
  if (JSON.stringify(metadata) === JSON.stringify(consumer.metadata)) continue;
  changed++;
  if (apply) {
    await json(`${base}/consumers/${encodeURIComponent(consumer.name)}`, process.env.ZAPI_DEVELOPER_API_KEY, {
      method: "PATCH", body: JSON.stringify({ metadata }),
    });
  }
}
console.log(JSON.stringify({ mode: apply ? "apply" : "dry-run", consumers: consumers.length, changed, skipped }));
if (skipped) process.exitCode = 1;
