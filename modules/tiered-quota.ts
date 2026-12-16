import type { GetQuotaDetailFunction } from "@zuplo/runtime";
import { requestEntitlement } from "./subscription-plans";

export const getQuotaDetail: GetQuotaDetailFunction = async (request) => {
  const entitlement = requestEntitlement(request);
  return { key: entitlement.key, allowances: { requests: entitlement.perMonth } };
};
