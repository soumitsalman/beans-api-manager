# Search analytics cache design

| Field | Value |
| --- | --- |
| Status | target |
| Authority | Internal design record; implementation is authoritative |
| Audience | Backend maintainers |
| Last verified | 2026-12-16 |
| Owner | Backend maintainers |
| Superseded by | n/a |

Lifecycle classification reviewed on 2026-12-16; implementation claims below have not been revalidated.

Record each completed search as one query row and each returned item as a separate result row linked by query ID. Append to local Vortex files regardless of S3 configuration. The caller runs `CacheResults` in a goroutine; the cache performs its work synchronously within that call.

This is a design only. It follows [the lessons learned](analytics.md) and the existing [`SearchCache` interface](../cache/base.go).

## Input contract

```go
CacheResults(ctx context.Context, params *adapters.SearchParams, results []adapters.SearchResult) error
```

One invocation represents one search execution, including searches with zero results. Repeated searches with identical parameters create different query IDs. Do not deduplicate queries or result URLs.

Call analytics once after the final search outcome is selected. Currently, `Configuration.search` invokes caching after each successful provider call; using that location unchanged would record provider attempts rather than one row per completed search. Moving analytics to the final outcome must preserve the processing cache's existing behavior.

The caller must keep parameters, results, and their nested slices unchanged until the goroutine finishes, or make an owned copy before launching it. Copying inside the goroutine does not prevent a race before that copy runs. Capture the search completion timestamp before launch if exact completion time is required; the current interface can only supply cache-recording time.

## Tables

Each table has its own files and row counter. Relationships use IDs, never matching filenames or row positions.

| Query column | Representation and source |
| --- | --- |
| `id` | Native UUID for this invocation |
| `query` | `params.Query` |
| `params` | Native struct containing every field of the effective `SearchParams`, including pagination |
| `limit` | `params.Limit` |
| `timestamp` | UTC cache-recording timestamp |

| Result column | Representation and source |
| --- | --- |
| `query_id` | The invocation's query UUID |
| `url` | `SearchResult.URL` |
| `body` | Native struct containing the complete `SearchResult`, including its internal `ID` |
| `timestamp` | Same timestamp as the query row |

Use these row structures with `vortex.NewRowWriter[QueryRow]` and `vortex.NewRowWriter[ResultRow]`:

```go
import (
    "time"

    "github.com/google/uuid"
    "github.com/soumitsalman/cafecito-api-platform/apis/adapters"
)

type QueryRow struct {
    ID        uuid.UUID             `vortex:"id"`
    Query     string                `vortex:"query"`
    Params    adapters.SearchParams `vortex:"params"`
    Limit     int64                 `vortex:"limit"`
    Timestamp time.Time             `vortex:"timestamp"`
    
}

type ResultRow struct {
    QueryID   uuid.UUID             `vortex:"query_id"`
    URL       string                `vortex:"url"`
    Body      adapters.SearchResult `vortex:"body"`
    Timestamp time.Time             `vortex:"timestamp"`
    Provider  string                `vortex:provider`   // search provider
}
```

Populate `Params` from `*params`, `Limit` from `int64(params.Limit)`, and `Body` from each result. Generate one UUID and timestamp per invocation and reuse them across its query and result rows.

| Go data | Native Vortex representation |
| --- | --- |
| `SearchParams`, `SearchResult` | Struct with typed child fields |
| `[]string` domains, regions, entities, keywords, and tags | List of UTF-8 strings |
| `string` fields | UTF-8 string |
| `int`, `int64` | 64-bit signed integer |
| `uuid.UUID` | UUID backed by 16 bytes |
| `time.Time` | UTC timestamp with microsecond precision by default |

`RowWriter` uses `vortex` tags rather than `json` tags. Nested adapter fields keep their Go field names, so `body.ID` is preserved despite its `json:"-"` tag. Embedded `PaginationParams` is flattened inside `params`, producing `params.Cursor` and `params.Limit`. Nested fields can be filtered directly, for example `vortex.Col("params", "Language").Eq("en")`. No JSON serialization or custom result wrapper is needed. [Vortex type mapping and nested field API](https://github.com/fclairamb/vortex-go/blob/v0.4.1/api.txt)

Keep the defined inputs as structs. Maps suit dynamic key/value collections, and `any` maps to a nullable Variant for varying value types; neither is needed for these fixed schemas. Future nullable fields require pointers or `sql.Null[T]`; the current value fields retain their zero values rather than becoming null. [Vortex RowWriter API](https://github.com/fclairamb/vortex-go/blob/v0.4.1/api.txt)

**Metadata decision before implementation:** the project schema mentions provider, duration, and cost, but neither input type supplies them. Preserve these as unresolved schema requirements; do not fabricate values or claim that nullable columns capture them. If required, the input contract must explicitly provide metadata for the completed search, including how multiple provider attempts are represented. Embeddings remain excluded under the supplied lessons; do not generate or reintroduce them.

## Local storage and rotation

Use the already pinned `github.com/fclairamb/vortex-go v0.4.1`, with a typed `RowWriter` for each table. Repeated `Write` calls append through the same open writer. `Close` writes the footer and leaves the underlying file open; close the `os.File` separately. Writes are buffered internally, so accepting rows does not guarantee a finalized readable file or crash durability. [Vortex API](https://github.com/fclairamb/vortex-go/blob/v0.4.1/api.txt)

Example paths:

```text
<local-dir>/queries/<unique-id>.vortex
<local-dir>/results/<unique-id>.vortex
```

Create files exclusively with unique names; never truncate, overwrite, or reopen a finalized file for appending. After restart, start fresh files and leave existing files untouched. One process owns its active writers; different processes must use different filenames.

Use one positive, configurable row threshold, applied independently to both tables. Following the supplied lessons, rotation uses **`rows > threshold`**, not `>=`; bytes and time do not trigger rotation. No numeric default is assumed.

For each nonempty table append:

1. Lazily create its file and writer if none is active.
2. Call `Write` and increase that table's count by the returned accepted-row count.
3. On success, if its count exceeds the threshold, finalize the writer and close the file.
4. Upload that closed file if S3 is configured, retaining the local copy.
5. Leave the replacement unopened until the next nonempty append.

A whole incoming result batch goes into the active results file before checking its threshold. The threshold is a rotation trigger, not a hard maximum file size. With threshold 100, a count of 100 stays open; a subsequent batch of 10 makes 110 and closes that file. Query and result files rotate independently. Zero results still append a query row and never create a results file.

**Upload trigger interpretation:** “a new file gets created” means rollover uploads the outgoing completed file, not the new empty or active file. Finalization and upload happen when the threshold is exceeded; replacement creation is lazy. The first file has no predecessor to upload. This avoids creating empty replacement files solely to trigger an upload.

## Optional S3 upload

Configure the local directory and threshold independently of S3. No S3 configuration means local writes and rotation still work. Enabling uploads requires credentials or a credential provider, a bucket, and any required endpoint/region; credentials alone cannot identify the destination. Reject incomplete upload configuration during initialization.

Proposed upload library: MinIO Go v7, using `FPutObject` to upload the closed filename directly. It avoids an application wrapper for opening the upload source. The repository currently uses AWS SDK v2 and does not include MinIO; this is a proposed dependency choice, not an implemented switch. [MinIO filename upload API](https://pkg.go.dev/github.com/minio/minio-go/v7#Client.FPutObject)

Use `<prefix>/<table>/<local-basename>` as the object key. Never overwrite a shared `current.vortex` object. Keep local files after success or failure. Make one application-level upload call per finalized file; add no retry queue, retry schedule, startup scan, or deletion policy. The SDK's own request behavior is separate from application retry machinery.

## Concurrency and finalization

Use one mutex around shared writers, counters, and file transitions. Vortex `Write` and `Close` are not safe to call concurrently. Keep uploads synchronous in the caller's cache goroutine, including under this mutex for the initial minimal design. Slow uploads can delay other cache calls; they do not run on the search-response path. [Vortex concurrency contract](https://github.com/fclairamb/vortex-go/blob/v0.4.1/api.txt)

Provide a small explicit `Close(ctx) error` for finalizing remaining nonempty files at orderly shutdown, using the same close/upload operation. This also uploads the final files even if no later file is created. The caller waits for its cache goroutines before calling `Close`; this adds no workers or shutdown coordinator. Without orderly finalization, the active tail can remain unreadable after process exit. Finalization is terminal; subsequent writes return an error.

The caller handles returned errors and supplies a context whose lifetime covers caching. A request context may already be canceled after the response. Do not silently detach it or launch another goroutine inside the cache.

## Errors and consistency limits

Reject nil parameters before appending either table. Construct typed rows without JSON serialization, then append the query row before its results. Schema or encoding failures are reported by the Vortex writer. Stop on a write error, report accepted-row counts, and retire the failed writer because Vortex makes write errors terminal. Close its underlying file and retain it locally; do not upload a file whose finalization failed.

Always attempt the underlying file close even if writer finalization fails. Upload only when both closes succeed. Collect close/upload errors without preventing independent local appends for the other table; an upload error must not cause the same event to be appended again.

There is no transaction across two files or S3 objects. A failure can leave a query with missing results, or only one table uploaded. Report this partial outcome; do not automatically replay `CacheResults`, which would create a new query row and potentially duplicate results. Successful `Write` means accepted by the writer, not fsynced durability. No journal, recovery, or exactly-once guarantee is included.

## Things to avoid

- Internal goroutines, worker pools, command channels, queues, bbolt, journals, completion markers, pending-upload registries, and custom recovery/retry frameworks.
- Holding all records in memory until upload, or encoding Vortex only when S3 is enabled.
- Combining a query and its results into one row; encoding typed parameters or result bodies as JSON strings; dropping input fields or inventing unavailable metadata.
- Rewriting finalized files, reopening them with `O_APPEND`, uploading active files, or assuming `RowWriter.Close` closes the file descriptor.
- Paired rotation, `>=` checks, byte/time thresholds, eagerly created empty results files, and unrequested date partitions.
- Treating identical URLs across searches as duplicates, discarding cache errors, or retrying an entire event after partial success.
- Changing processing-cache behavior, search selection, adapter schemas, or dependencies as part of writing this design.

## Implementation sequence

1. `cache/analytics.go`:
   - Define the agreed rows, local/S3 configuration, two writer/file/count sets, and the single mutex.
   - Implement `CacheResults`, independent append/rotation, closed-file upload, and minimal finalization. Resolve metadata inputs before claiming the full project schema is captured.
2. `cache/analytics_test.go`:
   - Read finalized local files to verify query/result linkage, native struct/list/UUID/timestamp types, complete input fields including result IDs and pagination, repeated appends, zero results, and operation without S3.
   - Verify equality versus exceeding the threshold, batch overshoot, independent rotation, no empty files, and unchanged finalized files.
   - Use a fake uploader to verify it receives a readable closed local file, stable table-specific keys, local retention, and error propagation without event replay.
   - Exercise concurrent calls and finalization with the race detector; cover partial write and close failures. Mock uploads do not establish live S3 compatibility.
3. `main.go` and `go.mod`:
   - Only during a separately requested implementation, integrate analytics once per completed search, caller-owned asynchronous execution/error handling, and the chosen upload dependency. Preserve processing-cache semantics.
