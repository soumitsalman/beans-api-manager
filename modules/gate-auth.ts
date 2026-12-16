import type { ZuploRequest } from "@zuplo/runtime";

export default async function (request: ZuploRequest) {
  if (!request.user?.sub) return new Response("Unauthorized", { status: 401 });
  return request;
}
