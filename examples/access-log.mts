import { appendFileSync } from "node:fs";
import type { IncomingMessage, ServerResponse } from "node:http";

// logRequest appends one line per request to logPath once its answer is sent, as a web server's access log does. A
// rejected request's line ends with the reason.
export function logRequest(
  logPath: string,
  request: IncomingMessage,
  response: ServerResponse,
  reason: () => string,
): void {
  const started = performance.now();
  response.on("finish", () => {
    const duration = (performance.now() - started).toFixed(1);
    let line = `${new Date().toISOString()} ${request.method} ${request.url} ${response.statusCode} ${duration} ms`;
    if (response.statusCode >= 400) {
      line += ` ${reason()}`;
    }
    appendFileSync(logPath, line + "\n");
  });
}
