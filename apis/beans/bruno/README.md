# Beans Bruno collection (maintainer)

Executable HTTP examples for the **local Beans process** (`baseUrl` defaults to `http://localhost:8080`). Gateway clients use `https://api.cafecito.tech` and the `/beans` prefix.

This collection is **not** the public contract. Align requests with `apis/beans/router` and `config/beans.oas.json`. Portal examples live under `docs/pages/products/beans/`.

## Variables

| Variable | Typical value | Notes |
| --- | --- | --- |
| `baseUrl` | `http://localhost:8080` | No `/beans` prefix on the backend. |
| `apiKey` | Bearer token | Required for every request except `GET /health` when the process has `API_KEY` set. Public clients send `Authorization: Bearer <key>`. |

Do not document or rely on preview backend headers in public copy.

## Contract reminders

- Collection envelope: `data`, `pagination.limit`, `pagination.num_results`, `pagination.next_cursor`, `meta.as_of`.
- Errors: `{ "error": { "code", "message" } }`. Empty collections are HTTP 200. Missing detail is 404.
- `GET /news/top-headlines`, `GET /news/latest`, and `GET /news/trending` map to the matching public `/beans/news/...` paths. Do not send `ids`, `urls`, or `to`; top-headlines rejects `from` and automatically forces the news type. Latest/trending accept an inclusive UTC `from` publication date (YYYY-MM-DD).
- Article feeds (`/articles/latest`, `/articles/trending`) accept optional content_type and an inclusive `from` publication date. There is no supported `to` filter because these are ongoing feeds. Feed `q` is fuzzy semantic matching; score_threshold is optional and recommended for precision. Combine supported tags, entities, and regions for more specific filtering.
- General search has no content_type selector; Article feeds support their documented enum.
- `full_content=true` requests body text when available; it is not a full-text guarantee.

Operation names in the public folders match public `operationId` values (for example Search Content → `searchContent`, List Top Headlines → `getTopHeadlines`).

Folders follow the backend route groups: Articles (`/articles` and `/news`), Health, Preview (`/preview`), Search (`/search`), Stories, Sources, and Tags (`/categories`, `/entities`, `/regions`, `/sentiments`).

The `preview` folder calls internal backend paths under `/preview`. Those routes are not in the public OpenAPI or portal docs.

Search uses `/search?q=...&limit=5`, URL-based structured results, and no continuation. Send q and limit explicitly. Domain/date controls and language/region/entity hints differ from Article filters.

Supported `content_type` query values: `announcement`, `blog`, `documentation`, `event_information`, `financial_report`, `government_report`, `job`, `legal_case`, `legislation_and_regulation`, `news`, `offering`, `podcast`, `procurement`, `repository`, `research`, `sec_filing`. Send one exact value; omit it to leave the type unrestricted. Definitions: [Beans content types](../../../docs/pages/products/beans/content-types.mdx).
