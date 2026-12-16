import type { ZuploContext, ZuploRequest } from "@zuplo/runtime";
import { requestEntitlement } from "./subscription-plans";

export function rateLimit(request: ZuploRequest, _context: ZuploContext) {
  const entitlement = requestEntitlement(request);
  return {
    key: entitlement.key,
    requestsAllowed: entitlement.perMinute,
    timeWindowMinutes: 1,
  };
}
