import http from "k6/http";
import { check } from "k6";

const rate = Number(__ENV.RATE || 600);
const duration = __ENV.DURATION || "15s";
const base = __ENV.BASE_URL || "http://127.0.0.1:8080";
const targets = (__ENV.CODES || "").split(",").filter(Boolean);

if (!targets.length) throw new Error("Set CODES to a comma-separated list of seeded link codes.");

export const options = {
  scenarios: {
    redirects: {
      executor: "constant-arrival-rate",
      rate,
      timeUnit: "1s",
      duration,
      preAllocatedVUs: 64,
      maxVUs: 200,
    },
  },
  summaryTrendStats: ["avg", "med", "p(95)", "p(99)", "max"],
  thresholds: { checks: ["rate==1"], dropped_iterations: ["count==0"] },
};

export default function () {
  const target = targets[(__ITER + __VU) % targets.length];
  const response = http.get(base + "/r/" + target, { redirects: 0, timeout: "2s" });
  check(response, {
    "returns expected 302": (r) => r.status === 302,
    "includes seeded destination": (r) => r.headers.Location === "https://example.org/redirect-demo",
  });
}

export function handleSummary(data) {
  const metrics = data.metrics;
  const latency = metrics.http_req_duration.values;
  const result = {
    scenario: __ENV.SCENARIO || "custom",
    requestedRps: rate,
    duration,
    requests: metrics.http_reqs.values.count,
    requestsPerSecond: metrics.http_reqs.values.rate,
    failedChecks: metrics.checks.values.fails,
    droppedIterations: metrics.dropped_iterations?.values.count || 0,
    latencyMs: { median: latency.med, p95: latency["p(95)"], p99: latency["p(99)"], max: latency.max },
  };
  return { [__ENV.SUMMARY_FILE || "summary.json"]: JSON.stringify(result, null, 2) + "\n", stdout: JSON.stringify(result) + "\n" };
}
