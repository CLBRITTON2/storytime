import { createServer, request } from "node:http";
import { logRequest } from "../access-log.mts";

type CheckoutConfig = { timeout_ms: number };

const port = Number(process.argv[2]);
const configUrl = process.argv[3];
const logPath = process.argv[4];
let config = await fetchConfig();
let checkouts = 0;
let failures = 0;

async function fetchConfig(): Promise<CheckoutConfig> {
  const answer = await fetch(configUrl);
  if (!answer.ok) {
    throw new Error(`GET ${configUrl} answered ${answer.status}: ${await answer.text()}`);
  }
  return (await answer.json()) as CheckoutConfig;
}

createServer(async (incoming, response) => {
  if (incoming.method === "GET" && incoming.url === "/metrics") {
    const metrics = [
      "# HELP checkout_requests_total Checkouts answered.",
      "# TYPE checkout_requests_total counter",
      `checkout_requests_total ${checkouts}`,
      "# HELP checkout_failures_total Checkouts that failed because the payment provider answered after timeout_ms.",
      "# TYPE checkout_failures_total counter",
      `checkout_failures_total ${failures}`,
      "",
    ].join("\n");
    response.writeHead(200, { "Content-Type": "text/plain; version=0.0.4" }).end(metrics);
    return;
  }
  if (incoming.method === "POST" && incoming.url === "/reload") {
    config = await fetchConfig();
    response.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify(config));
    return;
  }
  let reason = "no such page";
  logRequest(logPath, incoming, response, () => reason);
  if (incoming.method !== "POST" || incoming.url !== "/checkout") {
    response.writeHead(404).end();
    return;
  }
  // The payment provider is pretend: it answers in 40 to 120 ms, so a checkout that waits less fails.
  const answerMs = 40 + Math.random() * 80;
  if (answerMs > config.timeout_ms) {
    setTimeout(() => {
      checkouts++;
      failures++;
      reason = `the payment provider did not answer within timeout_ms ${config.timeout_ms}`;
      response.writeHead(504).end();
    }, config.timeout_ms);
    return;
  }
  setTimeout(() => {
    checkouts++;
    response.writeHead(200).end();
  }, answerMs);
}).listen(port, "127.0.0.1");

setInterval(() => {
  const checkout = request({ host: "127.0.0.1", port: port, method: "POST", path: "/checkout" });
  checkout.on("response", (answer) => answer.resume());
  checkout.on("error", (error) => {
    throw error;
  });
  checkout.end();
}, 2000);
