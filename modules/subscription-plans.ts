import type { ZuploRequest } from "@zuplo/runtime";

export type Product = "beans" | "espresso";
export type Tier = "free" | "plus" | "premium";
export type SubscriptionPlan = Record<Product, { tier: Tier }>;

export const PLAN_LIMITS = {
  free: { perMinute: 100, perMonth: 5_000 },
  plus: { perMinute: 1_000, perMonth: 50_000 },
  premium: { perMinute: 10_000, perMonth: 500_000 },
} as const;

export function record(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value)
    ? value as Record<string, unknown>
    : {};
}

export function normalizePlans(value: unknown): SubscriptionPlan {
  const plans = record(value);
  const tier = (product: Product): Tier => {
    const value = record(plans[product]).tier;
    return value === "plus" || value === "premium" ? value : "free";
  };
  return { beans: { tier: tier("beans") }, espresso: { tier: tier("espresso") } };
}

export function requestEntitlement(request: ZuploRequest) {
  const product = new URL(request.url).pathname.split("/")[1];
  if (product !== "beans" && product !== "espresso") {
    throw new Error("Unsupported API suite for tiered limits");
  }
  const metadata = record(request.user?.data);
  const userId = metadata.clerk_user_id;
  if (typeof userId !== "string" || !userId.startsWith("user_")) {
    throw new Error("API key requires entitlement reconciliation");
  }
  const tier = normalizePlans(metadata.subscription_plan)[product].tier;
  return { product, tier, key: `${userId}:${product}`, ...PLAN_LIMITS[tier] };
}
