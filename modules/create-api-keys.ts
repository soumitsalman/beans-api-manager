import { type ZuploContext, type ZuploRequest, environment } from "@zuplo/runtime";
import { ClerkUserNotFoundError, getClerkUser } from "./clerk-user";

export default async function (request: ZuploRequest, context: ZuploContext) {
  const sub = request.user?.sub;
  if (!sub) return new Response("Unauthorized", { status: 401 });

  let body: { description?: string };
  try {
    body = await request.json();
    if (!body || typeof body !== "object" || Array.isArray(body) ||
        (body.description !== undefined && typeof body.description !== "string")) {
      return new Response("Invalid request", { status: 400 });
    }
  } catch {
    return new Response("Invalid request", { status: 400 });
  }

  try {
    const user = await getClerkUser(sub);
    if (!user.email) return new Response("Primary email required", { status: 400 });
    const response = await fetch(
      `https://dev.zuplo.com/v1/accounts/${environment.ZUPLO_ACCOUNT_NAME}/key-buckets/${environment.ZUPLO_API_KEY_SERVICE_BUCKET_NAME}/consumers?with-api-key=true`,
      {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${environment.ZAPI_DEVELOPER_API_KEY}`,
        },
        body: JSON.stringify({
          name: crypto.randomUUID(),
          managers: [{ email: user.email, sub }],
          description: body.description ?? "API Key",
          tags: { sub, email: user.email },
          metadata: { clerk_user_id: sub, subscription_plan: user.subscription_plan },
        }),
      },
    );
    if (!response.ok) throw new Error(`Consumer creation failed (${response.status})`);
    return response.json();
  } catch (err) {
    if (err instanceof ClerkUserNotFoundError) return new Response("Unauthorized", { status: 401 });
    context.log.error("Failed to create API key", err);
    return new Response("Service unavailable; retry.", { status: 503 });
  }
}
