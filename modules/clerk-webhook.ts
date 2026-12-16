import { type ZuploContext, type ZuploRequest, environment } from "@zuplo/runtime";
import { Webhook } from "svix";
import { deleteUserConsumers, updateUserConsumers } from "./consumer-ops";
import { ClerkUserNotFoundError, getClerkUser } from "./clerk-user";
import { record } from "./subscription-plans";

function jsonResponse(body: Record<string, unknown>, status = 200) {
  return new Response(JSON.stringify(body), {
    status, headers: { "Content-Type": "application/json" },
  });
}

export default async function (request: ZuploRequest, context: ZuploContext) {
  if (!environment.CLERK_WEBHOOK_SIGNING_SECRET) {
    return jsonResponse({ error: "Service unavailable; retry." }, 503);
  }
  let evt: { type: string; data: Record<string, unknown> };
  try {
    const wh = new Webhook(environment.CLERK_WEBHOOK_SIGNING_SECRET);
    evt = wh.verify(await request.text(), {
      "svix-id": request.headers.get("svix-id") ?? "",
      "svix-timestamp": request.headers.get("svix-timestamp") ?? "",
      "svix-signature": request.headers.get("svix-signature") ?? "",
    }) as typeof evt;
  } catch {
    return jsonResponse({ error: "Webhook verification failed" }, 400);
  }

  if (!["user.created", "user.updated", "user.deleted"].includes(evt.type)) {
    return jsonResponse({ ok: true, ignored: true });
  }
  const userId = record(evt.data).id;
  if (typeof userId !== "string" || !userId.startsWith("user_")) {
    return jsonResponse({ error: "Invalid user event" }, 400);
  }

  try {
    if (evt.type === "user.deleted") {
      const result = await deleteUserConsumers(userId, context);
      if (result.failed) throw new Error("Consumer deletion incomplete");
    } else {
      // Re-read Clerk so replayed/older events do not restore stale tiers.
      let converged = false;
      for (let attempt = 0; attempt < 3; attempt++) {
        const user = await getClerkUser(userId);
        const result = await updateUserConsumers(userId, {
          tags: user.email ? { email: user.email } : undefined,
          metadata: { clerk_user_id: userId, subscription_plan: user.subscription_plan },
        }, context);
        if (result.failed) throw new Error("Consumer synchronization incomplete");
        // Check again after writing to repair changes that arrived during synchronization.
        const current = await getClerkUser(userId);
        if (JSON.stringify(current.subscription_plan) === JSON.stringify(user.subscription_plan) &&
            current.email === user.email) {
          converged = true;
          break;
        }
      }
      if (!converged) throw new Error("User changed during synchronization; retry");
    }
    return jsonResponse({ ok: true });
  } catch (err) {
    // A delayed update can arrive after user.deleted. Do not recreate access.
    if (err instanceof ClerkUserNotFoundError) {
      try {
        const result = await deleteUserConsumers(userId, context);
        if (!result.failed) return jsonResponse({ ok: true });
      } catch (deletionError) {
        context.log.error("Consumer cleanup failed", deletionError);
      }
    }
    context.log.error("Clerk consumer synchronization failed", err);
    return jsonResponse({ error: "Service unavailable; retry." }, 503);
  }
}
