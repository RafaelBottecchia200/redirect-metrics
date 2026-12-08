const by = (selector) => document.querySelector(selector);

function linkFor(code) {
  const link = document.createElement("a");
  link.href = "/r/" + code;
  link.textContent = code;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  return link;
}

async function refresh() {
  const response = await fetch("/api/links");
  if (!response.ok) throw new Error("Could not load recent links.");
  const links = await response.json();
  const rows = links.map(({code, target, clicks}) => {
    const row = document.createElement("tr");
    row.insertCell().append(linkFor(code));
    row.insertCell().textContent = target;
    row.insertCell().textContent = clicks.toLocaleString("en");
    return row;
  });
  by("#rows").replaceChildren(...rows);
}

by("#create").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.submitter;
  button.disabled = true;
  try {
    const response = await fetch("/api/links", {
      method: "POST",
      headers: {"Content-Type":"application/json"},
      body: JSON.stringify({target: by("#target").value}),
    });
    if (!response.ok) throw new Error(response.status === 400 ? "Enter a valid HTTP or HTTPS URL." : "Link creation unavailable.");
    const link = linkFor((await response.json()).code);
    const copy = document.createElement("button");
    copy.textContent = "Copy link";
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(link.href);
        by("#message").textContent = "Copied to clipboard.";
      } catch {
        by("#message").textContent = link.href;
      }
    });
    by("#created").replaceChildren(link, copy);
    by("#message").textContent = "Short link created.";
    await refresh();
  } catch (error) {
    by("#message").textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

async function bench() {
  const response = await fetch("/benchmark.json");
  if (!response.ok) throw new Error();
  const results = await response.json();
  const max = Math.max(...results.map((result) => result.latencyMs.p99));
  by("#bench-note").textContent = `k6 · ${results[0].requestedRps} requests/s target · ${results[0].duration} per run`;
  for (const result of results) {
    const row = document.createElement("div");
    row.className = "bar-row";
    const title = document.createElement("b");
    title.textContent = result.scenario;
    const value = document.createElement("code");
    value.textContent = `p95 ${result.latencyMs.p95.toFixed(2)} ms · p99 ${result.latencyMs.p99.toFixed(2)} ms`;
    const bar = document.createElement("i");
    bar.style.width = Math.max(2, result.latencyMs.p99 / max * 100) + "%";
    row.append(title, value, bar);
    by("#benchmark").append(row);
  }
}
refresh().catch((error) => { by("#message").textContent = error.message; });
setInterval(() => refresh().catch(() => {}), 1500);
bench().catch(() => { by("#bench-note").textContent = "Recorded benchmark data could not be loaded."; });
