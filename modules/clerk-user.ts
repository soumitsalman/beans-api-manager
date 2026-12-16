import { environment } from "@zuplo/runtime";
import { normalizePlans, record } from "./subscription-plans";

export class ClerkUserNotFoundError extends Error {}

// Read the current profile, rather than trusting client input or an older JWT.
export async function getClerkUser(userId: string) {
  if (!userId.startsWith("user_")) throw new Error("Invalid Clerk user ID");
  if (!environment.CLERK_SECRET_KEY) throw new Error("CLERK_SECRET_KEY is required");
  const response = await fetch(`https://api.clerk.com/v1/users/${encodeURIComponent(userId)}`, {
    headers: { Authorization: `Bearer ${environment.CLERK_SECRET_KEY}` },
    signal: AbortSignal.timeout(10_000),
  });
  if (response.status === 404) throw new ClerkUserNotFoundError("Clerk user no longer exists");
  if (!response.ok) throw new Error(`Clerk user lookup failed (${response.status})`);
  const user = record(await response.json());
  if (user.id !== userId) throw new Error("Unexpected Clerk user identity");
  const addresses = Array.isArray(user.email_addresses) ? user.email_addresses : [];
  const primary = addresses.map(record).find(email => email.id === user.primary_email_address_id);
  return {
    id: userId,
    email: typeof primary?.email_address === "string" ? primary.email_address : undefined,
    subscription_plan: normalizePlans(record(user.public_metadata).subscription_plan),
  };
}
