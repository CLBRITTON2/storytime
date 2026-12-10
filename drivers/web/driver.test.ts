import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import type { ChildProcessWithoutNullStreams } from "node:child_process";
import { existsSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import type { Interface } from "node:readline";
import { after, before, test } from "node:test";
import { pathToFileURL } from "node:url";

interface DriverReply {
  id: number;
  ok: boolean;
  error: string;
  files: string[];
  text: string;
  url: string;
}

const formPage = `<!doctype html>
<title>Sign up - Fixture</title>
<label for="person">Full name</label><input id="person">
<label for="branch">Branch</label><select id="branch"><option>Riverside</option><option>Hillcrest</option></select>
<div role="combobox" aria-label="Card color" tabindex="0" onclick="colors.hidden = false">pick a color</div>
<ul id="colors" role="listbox" hidden>
  <li role="option" onclick="chosenColor = 'Green'; colors.hidden = true">Green</li>
</ul>
<button data-testid="submit" onclick="done.textContent = person.value + ' at ' + branch.value + ' in ' + chosenColor">Sign up</button>
<p id="done"></p>
<script>let chosenColor = '';</script>
`;

interface DriverProcess {
  process: ChildProcessWithoutNullStreams;
  lineReader: Interface;
  replyLines: AsyncIterator<string>;
  exited: Promise<number | null>;
}

const workDir = mkdtempSync(join(tmpdir(), "storytime-web-driver-"));
const pageURL = pathToFileURL(join(workDir, "form.html")).href;
let sharedDriver: DriverProcess;
let nextID = 0;

function startDriver(driverArgs: string[]): DriverProcess {
  const started = spawn(process.execPath, [join(import.meta.dirname, "driver.ts"), ...driverArgs], {
    stdio: "pipe",
    cwd: workDir,
  });
  started.stderr.pipe(process.stderr);
  const lineReader = createInterface({ input: started.stdout });
  return {
    process: started,
    lineReader: lineReader,
    replyLines: lineReader[Symbol.asyncIterator](),
    exited: new Promise<number | null>((resolve) => started.on("exit", resolve)),
  };
}

async function sendTo(driver: DriverProcess, id: number, action: string, args: object): Promise<DriverReply> {
  driver.process.stdin.write(JSON.stringify({ id: id, action: action, args: args }) + "\n");
  const line = await driver.replyLines.next();
  return JSON.parse(line.value) as DriverReply;
}

async function stopDriver(driver: DriverProcess): Promise<number | null> {
  driver.process.stdin.end();
  const exitCode = await driver.exited;
  driver.lineReader.close();
  return exitCode;
}

async function send(action: string, args: object): Promise<DriverReply> {
  nextID++;
  return sendTo(sharedDriver, nextID, action, args);
}

before(() => {
  writeFileSync(join(workDir, "form.html"), formPage);
  sharedDriver = startDriver([]);
});

after(async () => {
  assert.equal(await stopDriver(sharedDriver), 0);
});

test("filled form shows in the shot's text, with the page's URL", async () => {
  const shotPath = join(workDir, "form.png");

  await send("open", { url: pageURL });
  await send("type", { window: "Sign up", id: "", name: "Full name", text: "Sam Lee" });
  await send("pick", { window: "Sign up", id: "", name: "Branch", item: "Hillcrest" });
  await send("pick", { window: "Sign up", id: "", name: "Card color", item: "Green" });
  await send("click", { window: "Sign up", id: "submit", name: "" });
  const shot = await send("shot", { window: "Sign up", crop: null, path: shotPath });

  assert.equal(shot.error, "");
  assert.ok(shot.text.includes("Sam Lee at Hillcrest in Green"), shot.text);
  assert.equal(shot.url, pageURL);
  assert.deepEqual(shot.files, [shotPath]);
  assert.ok(existsSync(shotPath));
});

test("shot with a crop fails", async () => {
  const shot = await send("shot", { window: "Sign up", crop: { x: 0, y: 0, width: 10, height: 10 }, path: "unused.png" });

  assert.equal(shot.ok, false);
  assert.equal(shot.error, "the web driver shoots the page's whole visible area and takes no crop");
});

test("pick with no id or name fails", async () => {
  const pick = await send("pick", { window: "Sign up", id: "", name: "", item: "Hillcrest" });

  assert.equal(pick.ok, false);
  assert.equal(pick.error, 'pick of "Hillcrest" names no id or name, and the web driver needs one');
});

test("relative url opens from the driver's working folder", async () => {
  writeFileSync(join(workDir, "relative.html"), "<!doctype html><title>Relative - Fixture</title><p>relative page</p>");

  const open = await send("open", { url: "relative.html" });
  const shot = await send("shot", { window: "Relative", crop: null, path: join(workDir, "relative.png") });

  assert.equal(open.error, "");
  assert.equal(shot.url, pathToFileURL(join(workDir, "relative.html")).href);
});

interface DriverRun {
  replies: DriverReply[];
  exitCode: number | null;
}

async function runDriver(driverArgs: string[], requests: { action: string; args: object }[]): Promise<DriverRun> {
  const ownDriver = startDriver(driverArgs);
  const replies: DriverReply[] = [];
  for (const [index, request] of requests.entries()) {
    replies.push(await sendTo(ownDriver, index + 1, request.action, request.args));
  }
  return { replies: replies, exitCode: await stopDriver(ownDriver) };
}

test("browser named by its exe path takes the shot", async () => {
  const edge = "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe";

  const run = await runDriver(["--browser", edge], [
    { action: "open", args: { url: pageURL } },
    { action: "shot", args: { window: "Sign up", crop: null, path: join(workDir, "by-path.png") } },
  ]);

  assert.equal(run.replies[1].error, "");
  assert.equal(run.replies[1].url, pageURL);
  assert.equal(run.exitCode, 0);
});

test("firefox takes the shot", async () => {
  const run = await runDriver(["--browser", "firefox"], [
    { action: "open", args: { url: pageURL } },
    { action: "shot", args: { window: "Sign up", crop: null, path: join(workDir, "firefox.png") } },
  ]);

  assert.equal(run.replies[1].error, "");
  assert.equal(run.replies[1].url, pageURL);
  assert.equal(run.exitCode, 0);
});

test("browser that does not exist fails the run with its path", async () => {
  const missingBrowser = join(workDir, "no-such-browser.exe");

  const run = await runDriver(["--browser", missingBrowser], [{ action: "open", args: { url: pageURL } }]);

  assert.equal(run.replies[0].ok, false);
  assert.ok(run.replies[0].error.includes(missingBrowser), run.replies[0].error);
  assert.notEqual(run.exitCode, 0);
});
