// Node 22+: node --env-file=.env .tmp/test-beans-rate-limit.mjs --concurrency 10 --requests 150
const options = {
  concurrency: '10',
  requests: '150',
  url: 'http://localhost:9000/beans/articles/latest?limit=5',
  'timeout-ms': '30000',
};
for (let i = 2; i < process.argv.length; i += 2) {
  const name = process.argv[i].replace(/^--/, '');
  if (!(name in options) || !process.argv[i + 1]) {
    console.error('Usage: node --env-file=.env .tmp/test-beans-rate-limit.mjs [--concurrency 10] [--requests 150] [--timeout-ms 30000] [--url URL]');
    process.exit(1);
  }
  options[name] = process.argv[i + 1];
}
const concurrency = Number(options.concurrency);
const requests = Number(options.requests);
const timeout = Number(options['timeout-ms']);
for (const [name, value] of Object.entries({ concurrency, requests, timeout })) {
  if (!Number.isSafeInteger(value) || value <= 0) throw new Error(`${name} must be a positive integer`);
}
const apiKey = process.env.BEANS_API_KEY;
if (!apiKey) throw new Error('Set BEANS_API_KEY in .env');
const url = new URL(options.url);
if (!['http:', 'https:'].includes(url.protocol)) throw new Error('URL must use HTTP or HTTPS');
let next = 0;
let completed = 0;
let errors = 0;
let first429;
let firstError;
const statuses = {};
const failures = {};
const start = performance.now();
console.log(`Sending ${requests} requests with concurrency ${concurrency} to ${url}`);
async function worker() {
  while (next < requests) {
    const index = ++next;
    try {
      const response = await fetch(url, {
        headers: { Authorization: `Bearer ${apiKey}`, 'ngrok-skip-browser-warning': 'true' },
        signal: AbortSignal.timeout(timeout),
        redirect: 'error',
      });
      statuses[response.status] = (statuses[response.status] ?? 0) + 1;
      // Consume the response so connections can be reused; never print article payloads or keys.
      await response.arrayBuffer();
      if (response.status === 429 && !first429) {
        first429 = { request: index, afterSeconds: Number(((performance.now() - start) / 1000).toFixed(3)), retryAfter: response.headers.get('retry-after') };
      }
    } catch (error) {
      errors++;
      const code = error?.cause?.code ?? error?.code;
      const name = code ? `${error?.name ?? 'Error'}:${code}` : error?.name ?? 'Error';
      const redact = value => typeof value === 'string' ? value.replaceAll(apiKey, '[REDACTED]') : value;
      firstError ??= {
        name: error?.name,
        message: redact(error?.message),
        code,
        cause: redact(error?.cause?.message),
      };
      failures[name] = (failures[name] ?? 0) + 1;
    }
    completed++;
  }
}
await Promise.all(Array.from({ length: Math.min(concurrency, requests) }, worker));
const seconds = (performance.now() - start) / 1000;
console.log(JSON.stringify({ requests: completed, concurrency, seconds: Number(seconds.toFixed(3)), requestsPerSecond: Number((completed / seconds).toFixed(2)), statuses, errors, failures, firstError: firstError ?? null, first429: first429 ?? null }, null, 2));
if (errors || Object.keys(statuses).some(status => Number(status) >= 400 && Number(status) !== 429)) process.exitCode = 1;
