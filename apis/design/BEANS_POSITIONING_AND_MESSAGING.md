# Beans: positioning and messaging

| Field | Value |
|---|---|
| Status | target; Proposed positioning; current product direction supplied by the owner |
| Authority | Internal strategy and messaging brief; not an API contract or implementation authorization |
| Audience | Product, engineering, developer relations, and marketing |
| Last verified | 2026-12-10 |
| Owner | Beans product owner |
| Superseded by | None |

## 1. Positioning decision

**Beans is a search and data discovery engine for applications that need current public information during execution.**

The product ambition is high-precision retrieval: let developers express what their application needs, narrow the relevant material, and consume results as structured records. Generic search, news, blogs, press releases, lawsuits, filters, feeds, and related coverage belong to this single proposition. News is a useful entry point and retained capability, not the definition of the product.

**Primary audience:** application builders and developers whose software depends on external information to answer a question, populate a view, refresh context, or execute a workflow. AI agents are an important use case within this audience; conventional applications and scheduled services belong equally.

**Positioning statement:**

> For developers building applications that depend on current public information, Beans is a search and data discovery engine that combines broad discovery with focused content retrieval and structured results. It gives applications ways to find relevant source material, narrow their scope, and consume it through an API.

The opportunity is not simply “put search results in JSON.” It is **reducing the work between finding information and using it correctly inside an application**. Precision, usable structure, freshness, and predictable retrieval behavior must reinforce one another.

- **Pro:** Accommodates the expanded search offering while giving existing feeds and filters a coherent role.
- **Con:** A broad category can sound generic; concrete workflows and measured retrieval quality must make the positioning credible.

This brief revises the narrow Source Packs positioning proposed in [BEANS_BUSINESS_PRODUCT_SPEC.md](BEANS_BUSINESS_PRODUCT_SPEC.md). That document remains historical research, not evidence that the broader audience has been validated. No pricing or packaging change is proposed here.

## 2. Brand and language

Keep **Beans** as the product name, consistently paired with a descriptive category. Use **“Beans — Search and Data Discovery”** in product headings and **“Beans Search API”** where developers are looking for an integration. Retire “Beans News API” as the umbrella label; retain news as a capability page and use case.

- **Pro:** Preserves the existing identity and makes the expanded purpose immediately legible.
- **Con:** “Beans” alone says little about the product; the descriptor needs consistent use.

### Recommended message hierarchy

| Layer | Copy | Purpose |
|---|---|---|
| Category | Search and data discovery for applications | Establish what it is and who uses it |
| Headline | Current information. Built into your app. | Connect retrieval to application execution |
| Subheading | Search public information, narrow your scope with content and metadata filters, and consume structured results through one API. | Explain the capability; qualify filter availability in the detailed feature section |
| Precision statement | Built for applications where relevance matters. | Express the ambition without an unsupported superiority claim |
| Supporting line | From broad discovery to focused news, blog, press-release, and legal-content workflows. | Show breadth without claiming exhaustive coverage |
| Primary CTA | Try a search | Bring developers to a real request and response |
| Secondary CTA | Explore the API | Serve developers evaluating the contract |

**Short description:**

> Beans brings search and public-data discovery into your application. Find relevant source material, explore focused content feeds, and work with structured results your software can consume.

**Expanded description:**

> Beans is a search and data discovery engine for developers building applications that need access to current public information. It combines general search with focused retrieval across content such as news, blogs, press releases, and lawsuits. Semantic queries, supported metadata filters, structured responses, and source context help developers build information-dependent features and workflows.

**Precision-led campaign line, once supported by evaluation:** “High-precision search for applications.” Use “designed for precision” before measurements justify the stronger claim. Avoid repeatedly saying “high precision” without explaining which controls or outcomes make it meaningful.

Voice: technical, direct, concrete. Show the request, the response, and what the application does next. Coffee references can add personality to the name; they should not replace clear API terminology. Avoid “Google killer,” “all the world's data,” “perfect results,” and “real-time truth.”

## 3. Audience and feature fit

These are prioritized product-fit hypotheses, not established customer-demand findings. The common need is execution-time access to external information; different buyers value different parts of the product.

| Priority / audience | Application job | Features most attractive | Message to lead with | Evidence needed |
|---|---|---|---|---|
| Primary: developers of monitoring and intelligence features | Refresh a company, sector, or topic view with relevant material | Content types, tags/entities/regions, dates, latest feeds, canonical source links | “Keep your product informed about the subjects it tracks.” | Relevant matches per run, freshness, false positives, integration effort |
| Primary: builders of research assistants and retrieval-augmented apps | Retrieve source material when a user asks a question | General search, semantic retrieval, available text, structured responses, source attribution | “Bring current source material into your app's answers.” | Useful evidence in top results, citation quality, latency, cost per completed task |
| Secondary: vertical SaaS builders | Add external context to an existing operational workflow | Focused content retrieval, metadata filters, source discovery | “Discover the public information your workflow needs.” | Reliable coverage for the specific vertical and usable metadata |
| Secondary: briefing, newsletter, and editorial product builders | Select and group recent reporting | News/blog/press-release feeds, trending, Stories, similar Articles, sources | “Build a focused information product around your audience.” | Relevance, repeated-coverage reduction, editorial time saved |
| Exploratory: legal or regulatory research app builders | Find relevant lawsuits and related public documents | Supported legal content types, dates, entities, source links | “Discover legal source material for further review.” | Jurisdiction coverage, document completeness, provenance; no completeness guarantee |
| Cross-cutting: agent and automation developers | Call retrieval as a step in a larger execution | REST, MCP, structured envelopes, explicit empty results | “Give workflows a callable source of current information.” | Task completion, error handling, result usability |

Start acquisition with developers building a **focused monitoring feature or cited research assistant**. They can evaluate relevance on real tasks and need both discovery and consumption. This is an initial validation focus, not a permanent market restriction.

- **Pro:** Provides specific demos and measurable jobs while using the expanded feature set.
- **Con:** Monitoring stresses coverage and freshness; assistants stress retrieval quality and latency. Each needs its own evaluation.

Do not lead with trending for precision buyers: popularity is a different ranking objective from relevance. Do not lead with MCP for every developer: it is an access method, not the core value. Legal content should be a capability example until coverage supports a dedicated vertical promise.

## 4. What makes the promise tangible

**Precision of intent:** semantic retrieval captures meaning; supported tags, entities, regions, content types, sources, and dates narrow scope. Semantic similarity is fuzzy. A higher optional `score_threshold` can tighten matching but is neither a calibrated probability nor a guarantee of correctness. Stricter retrieval may omit useful material.

**Structure for consumption:** machine-readable results, explicit fields, canonical URLs, available content and publication metadata, and predictable response envelopes reduce parsing work. Structured results do not imply that every source is complete or that Beans returns a normalized factual database of every subject.

**Continuity:** applications can perform a search for a specific task and poll latest/trending feeds for ongoing discovery. `from` supports a starting date. Feeds are not automatically a push subscription or a freshness SLA. “Live access” means requests can retrieve currently available information; it does not mean every page is fetched at request time or every publication is immediately indexed.

**Context:** sources, Stories, similar Articles, and mentions let applications explore material beyond an initial match. Describe these as navigation and coverage context, not automatic fact verification.

### Capability boundary observed in the repository

The current runtime separates general `/search` from `/articles/latest`, `/articles/trending`, and specialized `/news` feeds. News routes automatically force `content_type=news`. Feed filters and general-search hints do not have identical semantics or availability. Avoid a hero example that combines every feature into one invented request.

General search currently binds `q` and dispatches to SearchEngine; some annotations and portal prose still describe older `query` and content-type dispatch behavior. Search results and feed Articles also use different models. Resolve those contract discrepancies before publishing integration examples. This brief intentionally proposes messaging rather than changing that code.

Lawsuit and other content-type selectors express retrieval categories, not proven complete datasets. Enrichment labels can be imperfect. Metadata filtering improves control but does not turn inferred tags into authoritative facts. Beans supplies source material and discovery context; Espresso's structured Events and Signals remain a separate product proposition.

## 5. Competitive framing

The owner's problem framing is useful: an application needs more control and structure than a person browsing a regular search page. However, **“existing search engines don't provide this” is too broad for public messaging**.

Exa documents category targeting and domain/path filters in its [Search API reference](https://docs.exa.ai/reference/search-api). Tavily documents structured search results and agent/application integrations in its [Dify integration guide](https://docs.tavily.com/documentation/integrations/dify). These establish that developer-oriented, structured search is an existing category; they do not establish customer satisfaction or comparative quality.

The differentiation hypothesis is Beans' combination of general discovery, focused indexed content, metadata filtering, continuing feeds, and coverage context for the same application. That combination must prove better results or less integration work for a specific job. JSON, semantic search, and MCP individually are not defensible uniqueness claims.

Recommended comparison language:

> Beans is built for applications that need to find, filter, and consume current public information as part of their execution.

- **Pro:** Addresses the actual developer job and avoids a weak blanket competitor claim.
- **Con:** Less dramatic than “better than Google”; requires workflow demonstrations and task-level comparison to earn preference.

## 6. Product story and proof

Organize the website narrative around **discover → focus → consume → keep current**. Introduce general search first, then show focused content retrieval and structured outputs, then ongoing feeds and related coverage. Put REST/MCP and integration details after the application value. Keep news, blogs, press releases, and legal-content discovery visible as examples of the larger engine.

- **Pro:** Makes legacy strengths part of the expanded product and helps buyers find the relevant capability.
- **Con:** Can imply a uniform API unless examples clearly identify which route supports each control.

Use two primary demos: a research assistant retrieving current, cited source material; and an application refreshing a focused company or sector feed. Show actual responses, missing fields, empty results, and source dates. Keep a third editorial demo for the established news audience.

- **Pro:** Demonstrates application outcomes rather than a catalogue of endpoints.
- **Con:** A curated demo can conceal weak coverage; pair it with reproducible evaluation tasks.

Before asserting superior precision, evaluate representative customer queries against the customer's existing retrieval workflow, including another developer search API where relevant. Label relevance independently; measure precision at the application's chosen result count, false positives, coverage on a bounded known set, freshness lag, field completeness, latency, and cost per usable result. Track retrieval precision separately from downstream answer correctness. Report stricter-threshold recall losses alongside precision gains.

Interview builders using their recent failed or costly searches. Ask what the app needed, what results it received, what filtering or parsing they added, and whether the failure mattered. A successful validation is repeated use in a real execution path with measured benefit—not approval of a tagline. Current audience rankings and willingness to pay remain hypotheses until that evidence exists.

## 7. Sources and next decision

Repository grounding: [registered routes](../beans/router/routes.go), [search request/dispatch](../beans/router/searchroutes.go), [Article feed filters](../beans/router/articleroutes.go), [search result types](../beans/search/types.go), and [gateway specification](../../config/beans.oas.json). Checked on 2026-12-10; public documentation drift noted above.

External check: the Exa and Tavily official documentation linked above was consulted only to test competitive claims. No new customer interviews, demand validation, or comparative precision benchmark was performed for this brief.

**Recommended direction:** keep Beans as the brand; lead with “search and data discovery for applications”; make precision the demonstrable product ambition; explain structured consumption and ongoing access; use news and other focused content capabilities as reasons to choose Beans for specific application jobs.
