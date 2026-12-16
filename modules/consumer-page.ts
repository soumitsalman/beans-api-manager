export interface Consumer {
  id?: string;
  name: string;
  tags?: Record<string, string>;
  metadata?: Record<string, unknown>;
}

// The v1 key-bucket API returns { data, offset, limit }, without a total.
export function parseConsumerPage(value: unknown, expectedOffset: number) {
  if (!value || typeof value !== "object") throw new Error("Invalid consumer listing response");
  const page = value as { data?: unknown; offset?: unknown; limit?: unknown };
  if (!Array.isArray(page.data) ||
      !Number.isSafeInteger(page.offset) || page.offset !== expectedOffset ||
      typeof page.limit !== "number" || !Number.isSafeInteger(page.limit) || page.limit <= 0 ||
      page.data.length > page.limit ||
      !page.data.every(item => item && typeof item === "object" && typeof item.name === "string")) {
    throw new Error("Invalid consumer listing response");
  }
  return {
    data: page.data as Consumer[],
    nextOffset: page.data.length < page.limit ? null : expectedOffset + page.data.length,
  };
}
