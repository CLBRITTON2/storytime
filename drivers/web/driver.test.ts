import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import type { ChildProcessWithoutNullStreams } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir, userInfo } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";
import { inflateSync } from "node:zlib";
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
  video: { file: string; start: number } | null;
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
<a href="data:text/plain,a token" download="token.jwt">Download token</a>
<svg id="logo" width="10" height="10"></svg>
<div class="menu-item" onclick="done.textContent = 'menu opened'"><span>Identities</span></div>
<label for="tag">Tag</label><input id="tag" onkeyup="if (event.key === 'Enter') { done.textContent = 'tag ' + tag.value }">
<label for="greeting">Greeting</label><input id="greeting" value="old" onkeyup="done.textContent = 'keyed ' + greeting.value">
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

test("driver with no --video names no recording", async () => {
  const open = await send("open", { url: pageURL });

  assert.equal(open.video, null);
});

// gdigrab records only the screen of the console session, the one shown on the screen.
function inConsoleSession(): boolean {
  const consoleSession =
    "Add-Type -Name Session -Namespace Win32 -MemberDefinition " +
    "'[DllImport(\"kernel32.dll\")] public static extern uint WTSGetActiveConsoleSessionId();'; " +
    "[Win32.Session]::WTSGetActiveConsoleSessionId() -eq (Get-Process -Id $PID).SessionId";
  const check = spawnSync("powershell", ["-NoProfile", "-Command", consoleSession], { encoding: "utf8" });
  assert.equal(check.status, 0, check.stderr);
  return check.stdout.trim() === "True";
}

test("driver with --video records its 1280 by 800 page from before its first action into one file", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  const videoDir = mkdtempSync(join(workDir, "videos-"));
  const started = Date.now();
  const recordingDriver = startDriver(["--video", videoDir]);

  const open = await sendTo(recordingDriver, 1, "open", { url: pageURL });
  const opened = Date.now();
  const click = await sendTo(recordingDriver, 2, "click", { window: "Sign up", id: "submit", name: "" });
  assert.equal(await stopDriver(recordingDriver), 0);

  assert.equal(open.error, "");
  assert.ok(open.video !== null);
  assert.deepEqual(click.video, open.video);
  assert.ok(open.video.file.startsWith(videoDir), open.video.file);
  assert.ok(open.video.start >= started, `${open.video.start}`);
  assert.ok(open.video.start <= opened, `${open.video.start}`);
  const probe = spawnSync("ffmpeg", ["-hide_banner", "-i", open.video.file], { encoding: "utf8" });
  assert.ok(probe.stderr.includes(", 1280x800"), probe.stderr);
});

function webDriverProfiles(): string[] {
  return readdirSync(tmpdir()).filter((name) => name.startsWith("storytime-web-") && !name.startsWith("storytime-web-driver-"));
}

test("driver with --video that cannot start ffmpeg removes its browser profile", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video places its 1280 by 800 page on the screen, and only the console session has a screen that holds it");
    return;
  }
  const profilesBefore = webDriverProfiles();
  const path = process.env.PATH;
  let recordingDriver: DriverProcess;
  try {
    process.env.PATH = (path ?? "").split(";").filter((folder) => !existsSync(join(folder, "ffmpeg.exe"))).join(";");
    recordingDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);
  } finally {
    process.env.PATH = path;
  }

  const open = await sendTo(recordingDriver, 1, "open", { url: pageURL });
  const exitCode = await stopDriver(recordingDriver);

  assert.ok(open.error.includes("--video starts ffmpeg from the PATH"), open.error);
  assert.notEqual(exitCode, 0);
  assert.deepEqual(webDriverProfiles(), profilesBefore);
});

test("shot in a recorded window hides the cursor that moved to the clicked control", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  writeFileSync(
    join(workDir, "green.html"),
    `<!doctype html><title>Green - Fixture</title>
<body style="margin: 0; background: #fff">
<button style="position: absolute; left: 100px; top: 100px; width: 300px; height: 200px; background: #0f0; border: 0">Go</button>
</body>`,
  );
  const shotPath = join(workDir, "green.png");
  const recordingDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);

  await sendTo(recordingDriver, 1, "open", { url: pathToFileURL(join(workDir, "green.html")).href });
  const click = await sendTo(recordingDriver, 2, "click", { window: "Green", id: "", name: "Go" });
  const shot = await sendTo(recordingDriver, 3, "shot", { window: "Green", crop: null, mark: null, height: "window", path: shotPath });
  assert.equal(await stopDriver(recordingDriver), 0);

  assert.equal(click.error, "");
  assert.equal(shot.error, "");
  // The cursor's tip is at the button's centre, (250, 200), and its black body below and right of it.
  assert.equal(pixelColour(shotPath, 255, 212), "0,255,0");
});

test("open in a recorded window replies once the screen shows the page its requests after load finish", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  // The page turns green when a request it sends after its load event answers, 1 s later.
  const server = createServer(async (request, response) => {
    if (request.url === "/data") {
      await sleep(1000);
      response.end("ready");
      return;
    }
    response.setHeader("Content-Type", "text/html");
    response.end(`<!doctype html><title>Late green</title><body style="background: #fff">
<script>addEventListener("load", async () => { await fetch("/data"); document.body.style.background = "#0f0"; });</script>`);
  });
  await new Promise<void>((listening) => server.listen(0, "127.0.0.1", listening));
  const framePath = join(workDir, "opened-frame.png");
  const recordingDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);

  const open = await sendTo(recordingDriver, 1, "open", { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/` });
  const opened = Date.now();
  // The recording's last frames are lost when the driver stops, so it stops well after the reply's frame.
  await sleep(1500);
  assert.equal(await stopDriver(recordingDriver), 0);
  server.close();

  assert.equal(open.error, "");
  assert.ok(open.video !== null);
  const openedSecond = ((opened - open.video.start) / 1000).toFixed(3);
  const frame = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-ss", openedSecond, "-i", open.video.file,
    "-frames:v", "1", "-y", framePath], { encoding: "utf8" });
  assert.equal(frame.status, 0, frame.stderr);
  // Away from the page's centre, where the drawn cursor starts.
  assert.equal(pixelColour(framePath, 100, 100), "0,255,0");
});

test("type in a recorded window presses a key each 60 ms", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  const recordingDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);
  await sendTo(recordingDriver, 1, "open", { url: pageURL });

  const typingStarted = Date.now();
  const typed = await sendTo(recordingDriver, 2, "type", { window: "Sign up", id: "", name: "Full name", text: "Sam Lee Park" });
  const typingMs = Date.now() - typingStarted;
  assert.equal(await stopDriver(recordingDriver), 0);

  assert.equal(typed.error, "");
  assert.ok(typingMs >= 12 * 60, `${typingMs} ms`);
});

test("type in a recorded window scrolls to a field below the window, not to one that fills half of it", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  writeFileSync(
    join(workDir, "tall.html"),
    `<!doctype html><title>Tall - Fixture</title>
<body style="margin: 0">
<p id="scrolled">top</p>
<label for="editor">Editor</label><textarea id="editor" style="display: block; height: 1500px"></textarea>
<label for="note">Note</label><input id="note">
<script>addEventListener("scroll", () => { scrolled.textContent = "scrolled"; });</script>
</body>`,
  );
  const recordingDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);
  await sendTo(recordingDriver, 1, "open", { url: pathToFileURL(join(workDir, "tall.html")).href });

  const intoEditor = await sendTo(recordingDriver, 2, "type", { window: "Tall", id: "", name: "Editor", text: "a" });
  const afterEditor = await sendTo(recordingDriver, 3, "window_text", { window: "Tall" });
  const intoNote = await sendTo(recordingDriver, 4, "type", { window: "Tall", id: "", name: "Note", text: "b" });
  const afterNote = await sendTo(recordingDriver, 5, "window_text", { window: "Tall" });
  assert.equal(await stopDriver(recordingDriver), 0);

  assert.equal(intoEditor.error, "");
  assert.ok(afterEditor.text.includes("top"), afterEditor.text);
  assert.equal(intoNote.error, "");
  assert.ok(afterNote.text.includes("scrolled"), afterNote.text);
});

test("front on a driver with no --video fails", async () => {
  const front = await send("front", {});

  assert.equal(front.ok, false);
  assert.equal(front.error, "front puts a recorded window in front, and this driver was started with no --video");
});

function foregroundWindowTitle(): string {
  const foreground =
    "Add-Type -Name Foreground -Namespace Win32 -MemberDefinition " +
    "'[DllImport(\"user32.dll\")] public static extern IntPtr GetForegroundWindow(); " +
    "[DllImport(\"user32.dll\", CharSet = CharSet.Unicode)] " +
    "public static extern int GetWindowText(IntPtr window, System.Text.StringBuilder text, int size);'; " +
    "$title = New-Object System.Text.StringBuilder 512; " +
    "[void][Win32.Foreground]::GetWindowText([Win32.Foreground]::GetForegroundWindow(), $title, 512); $title.ToString()";
  const check = spawnSync("powershell", ["-NoProfile", "-Command", foreground], { encoding: "utf8" });
  assert.equal(check.status, 0, check.stderr);
  return check.stdout.trim();
}

test("front puts the recorded window of the driver it goes to over another driver's window", async (context) => {
  if (!inConsoleSession()) {
    context.skip("--video records the screen, which only the console session has");
    return;
  }
  writeFileSync(join(workDir, "behind.html"), "<!doctype html><title>Behind - Fixture</title><p>behind</p>");
  const behindDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);
  const coveringDriver = startDriver(["--video", mkdtempSync(join(workDir, "videos-"))]);
  await sendTo(behindDriver, 1, "open", { url: pathToFileURL(join(workDir, "behind.html")).href });
  await sendTo(coveringDriver, 1, "open", { url: pageURL });

  const front = await sendTo(behindDriver, 2, "front", {});
  const title = foregroundWindowTitle();
  assert.equal(await stopDriver(behindDriver), 0);
  assert.equal(await stopDriver(coveringDriver), 0);

  assert.equal(front.error, "");
  assert.ok(title.startsWith("Behind - Fixture"), title);
});

test("shot with a crop fails", async () => {
  const shot = await send("shot", { window: "Sign up", crop: { x: 0, y: 0, width: 10, height: 10 }, path: "unused.png" });

  assert.equal(shot.ok, false);
  assert.equal(shot.error, "the web driver shoots the page's whole visible area and takes no crop");
});

test("shot with rest fails", async () => {
  const shot = await send("shot", { window: "Sign up", crop: null, rest: false, path: "unused.png" });

  assert.equal(shot.ok, false);
  assert.equal(shot.error, "the web driver has no rest wait, so a web shot takes no rest: take rest out of it");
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

test("type replaces the text with real keys", async () => {
  await send("type", { window: "Sign up", id: "", name: "Greeting", text: "hi" });
  const shot = await send("shot", { window: "Sign up", crop: null, path: join(workDir, "typed.png") });

  assert.match(shot.text, /keyed hi\b/);
});

test("window_text is the page's text, with no shot", async () => {
  await send("type", { window: "Sign up", id: "", name: "Greeting", text: "hello" });
  const windowText = await send("window_text", { window: "Sign up" });

  assert.equal(windowText.error, "");
  assert.match(windowText.text, /keyed hello\b/);
  assert.deepEqual(windowText.files, []);
});

test("type presses Enter for a newline", async () => {
  await send("type", { window: "Sign up", id: "", name: "Tag", text: "laptops\n" });
  const shot = await send("shot", { window: "Sign up", crop: null, path: join(workDir, "tag.png") });

  assert.match(shot.text, /tag laptops/);
});

interface ShotSize {
  width: number;
  height: number;
}

function pngSize(path: string): ShotSize {
  const png = readFileSync(path);
  return { width: png.readUInt32BE(16), height: png.readUInt32BE(20) };
}

test("shot of a page that fills the window is 1280 by 800 pixels", async () => {
  writeFileSync(
    join(workDir, "full-window.html"),
    `<!doctype html><title>Full window - Fixture</title>
<body style="margin: 0"><div style="height: 100vh; background: #dde"></div></body>`,
  );
  const shotPath = join(workDir, "full-window.png");

  await send("open", { url: "full-window.html" });
  await send("shot", { window: "Full window", crop: null, path: shotPath });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 800 });
});

test("shot of a small card on a body of the window's height ends 48 pixels below the card", async () => {
  writeFileSync(
    join(workDir, "small-card.html"),
    `<!doctype html><title>Small card - Fixture</title>
<body style="margin: 0; min-height: 100vh; background: #eee">
<div style="margin: 40px auto 0; width: 400px; height: 200px; background: #fff"><p>card</p></div>
</body>`,
  );
  const shotPath = join(workDir, "small-card.png");

  await send("open", { url: "small-card.html" });
  await send("shot", { window: "Small card", crop: null, path: shotPath });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 288 });
});

test("shot of a page whose lowest drawing is an svg with no border or background ends 48 pixels below it", async () => {
  writeFileSync(
    join(workDir, "svg-last.html"),
    `<!doctype html><title>Svg last - Fixture</title>
<body style="margin: 0; min-height: 100vh"><p style="margin: 0; height: 20px">plain text</p>
<svg style="display: block; margin-top: 200px" width="40" height="40"></svg></body>`,
  );
  const shotPath = join(workDir, "svg-last.png");

  await send("open", { url: "svg-last.html" });
  await send("shot", { window: "Svg last", crop: null, path: shotPath });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 308 });
});

test("shot of a page whose lowest drawing is plain text ends 48 pixels below the text's line", async () => {
  writeFileSync(
    join(workDir, "text-last.html"),
    `<!doctype html><title>Text last - Fixture</title>
<body style="margin: 0; min-height: 100vh"><p style="margin: 200px 0 0; font: 16px sans-serif">last line</p></body>`,
  );
  const shotPath = join(workDir, "text-last.png");

  await send("open", { url: "text-last.html" });
  await send("shot", { window: "Text last", crop: null, path: shotPath });

  // The line starts at 200 px and its glyphs' box depends on the font, but stays under 24 px tall.
  const height = pngSize(shotPath).height;
  assert.ok(height > 200 + 48 && height <= 224 + 48, `shot height ${height}`);
});

test("shot of a page that scrolls inside an element holds that element's whole content", async () => {
  writeFileSync(
    join(workDir, "inner-scroll.html"),
    `<!doctype html><title>Inner scroll - Fixture</title>
<body style="margin: 0; height: 100vh; overflow: hidden">
<div style="height: 100px"></div>
<div style="height: calc(100vh - 100px); overflow-y: auto"><div style="height: 1700px; background: #dde"></div></div>
</body>`,
  );
  const shotPath = join(workDir, "inner-scroll.png");

  await send("open", { url: "inner-scroll.html" });
  await send("shot", { window: "Inner scroll", crop: null, path: shotPath });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 1800 });
});

function paethPrediction(left: number, up: number, upLeft: number): number {
  const estimate = left + up - upLeft;
  const fromLeft = Math.abs(estimate - left);
  const fromUp = Math.abs(estimate - up);
  const fromUpLeft = Math.abs(estimate - upLeft);
  if (fromLeft <= fromUp && fromLeft <= fromUpLeft) {
    return left;
  }
  if (fromUp <= fromUpLeft) {
    return up;
  }
  return upLeft;
}

// pixelColour reads the "r,g,b" of a pixel in an 8-bit RGB or RGBA PNG with no interlacing, as Playwright writes it.
function pixelColour(path: string, x: number, y: number): string {
  const png = readFileSync(path);
  const width = png.readUInt32BE(16);
  const channels = png[25] === 6 ? 4 : 3;
  const compressed: Buffer[] = [];
  for (let offset = 8; offset < png.length; ) {
    const length = png.readUInt32BE(offset);
    if (png.toString("ascii", offset + 4, offset + 8) === "IDAT") {
      compressed.push(png.subarray(offset + 8, offset + 8 + length));
    }
    offset += length + 12;
  }
  const filtered = inflateSync(Buffer.concat(compressed));
  const stride = width * channels;
  let previous = Buffer.alloc(stride);
  let row = previous;
  for (let rowIndex = 0; rowIndex <= y; rowIndex++) {
    const start = rowIndex * (stride + 1);
    const filter = filtered[start];
    row = Buffer.from(filtered.subarray(start + 1, start + 1 + stride));
    for (let index = 0; index < stride; index++) {
      const left = index >= channels ? row[index - channels] : 0;
      const up = previous[index];
      const upLeft = index >= channels ? previous[index - channels] : 0;
      const predictions = [0, left, up, (left + up) >> 1, paethPrediction(left, up, upLeft)];
      row[index] = (row[index] + predictions[filter]) & 0xff;
    }
    previous = row;
  }
  return Array.from(row.subarray(x * channels, x * channels + 3)).join(",");
}

test("shot with a mark draws one rounded box around each group of touching marked elements", async () => {
  writeFileSync(
    join(workDir, "marked.html"),
    `<!doctype html><title>Marked - Fixture</title>
<body style="margin: 0; background: #fff">
<table style="position: absolute; left: 100px; top: 100px; border-collapse: collapse">
<tr><td style="width: 200px; height: 30px; padding: 0">hello-dial-policy</td><td style="width: 200px; padding: 0">Dial</td></tr>
<tr><td style="height: 30px; padding: 0">hello-bind-policy</td><td style="padding: 0">Bind</td></tr>
<tr><td style="height: 30px; padding: 0">other-policy</td><td style="padding: 0">Dial</td></tr>
</table>
<button style="position: absolute; left: 100px; top: 300px; width: 100px; height: 30px; margin: 0; padding: 0; border: 0">Save</button>
<button style="position: absolute; left: 700px; top: 0; width: 100px; height: 30px; margin: 0; padding: 0; border: 0">Top</button>
</body>`,
  );
  const markedPath = join(workDir, "marked.png");
  const unmarkedPath = join(workDir, "unmarked.png");

  await send("open", { url: "marked.html" });
  const shot = await send("shot", {
    window: "Marked",
    crop: null,
    mark: ["hello-dial-policy", "hello-bind-policy", "Save", "Top"],
    path: markedPath,
  });
  await send("shot", { window: "Marked", crop: null, mark: null, path: unmarkedPath });

  // The rows' union is x 100 to 500, y 100 to 160, so the 3 px stroke runs from 9 to 6 px outside it.
  const pink = "244,4,77";
  const white = "255,255,255";
  assert.equal(shot.error, "");
  assert.equal(pixelColour(markedPath, 92, 130), pink, "stroke left of the rows");
  assert.equal(pixelColour(markedPath, 300, 92), pink, "stroke above the first marked row");
  assert.equal(pixelColour(markedPath, 300, 167), pink, "stroke below the second marked row");
  assert.equal(pixelColour(markedPath, 507, 130), pink, "stroke right of the rows");
  assert.equal(pixelColour(markedPath, 300, 122), white, "no stroke above the second row");
  assert.equal(pixelColour(markedPath, 300, 137), white, "no stroke below the first row");
  assert.equal(pixelColour(markedPath, 450, 115), white, "no tint in a marked row");
  assert.equal(pixelColour(markedPath, 91, 91), white, "rounded corner");
  assert.equal(pixelColour(markedPath, 92, 315), pink, "stroke left of the button");
  assert.equal(pixelColour(markedPath, 750, 1), pink, "stroke of a box cut at the top of the shot");
  assert.equal(pixelColour(unmarkedPath, 92, 130), white, "the next shot's rows");
});

test("shot with height window of a page taller than the window is 1280 by 800 pixels", async () => {
  writeFileSync(
    join(workDir, "tall.html"),
    `<!doctype html><title>Tall - Fixture</title>
<body style="margin: 0"><div style="height: 2000px; background: #dde"></div></body>`,
  );
  const grownPath = join(workDir, "tall-grown.png");
  const windowPath = join(workDir, "tall-window.png");

  await send("open", { url: "tall.html" });
  await send("shot", { window: "Tall", crop: null, mark: null, path: grownPath });
  const shot = await send("shot", { window: "Tall", crop: null, mark: null, height: "window", path: windowPath });

  assert.equal(shot.error, "");
  assert.deepEqual(pngSize(grownPath), { width: 1280, height: 2000 });
  assert.deepEqual(pngSize(windowPath), { width: 1280, height: 800 });
});

test("shot of a page whose document hides its overflow is 1280 by 800 pixels", async () => {
  writeFileSync(
    join(workDir, "hidden-overflow.html"),
    `<!doctype html><title>Hidden overflow - Fixture</title>
<body style="margin: 0; overflow: hidden"><div style="margin-top: 75px; height: 100vh; background: #dde"></div></body>`,
  );
  const shotPath = join(workDir, "hidden-overflow.png");

  await send("open", { url: "hidden-overflow.html" });
  await send("shot", { window: "Hidden overflow", crop: null, path: shotPath });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 800 });
});

test("shot of a page taller than 3000 pixels grows the 800 pixel window to 3000 for the shot only", async () => {
  writeFileSync(
    join(workDir, "tall.html"),
    `<!doctype html><title>Tall - Fixture</title>
<button id="height">none</button><div style="height: 5000px; background: #dde"></div>
<script>onresize = () => { height.textContent = "height " + innerHeight; };</script>`,
  );
  const shotPath = join(workDir, "tall.png");

  await send("open", { url: "tall.html" });
  await send("shot", { window: "Tall", crop: null, path: shotPath });
  const controls = await send("controls", { window: "Tall", name: "", kind: "button" });

  assert.deepEqual(pngSize(shotPath), { width: 1280, height: 3000 });
  assert.equal(controls.text, 'button id="height" name="height 800"');
});

test("shot text is the page before the shot, never a later page than the image", async () => {
  writeFileSync(
    join(workDir, "changes-on-shot.html"),
    `<!doctype html><title>Changes on shot - Fixture</title>
<p id="state">before</p><div style="height: 2000px"></div>
<script>onresize = () => { state.textContent = "after"; };</script>`,
  );

  await send("open", { url: "changes-on-shot.html" });
  const shot = await send("shot", { window: "Changes on shot", crop: null, path: join(workDir, "changes.png") });

  assert.match(shot.text, /^before$/m);
});

test("click by name with no role or label clicks the element showing that exact text", async () => {
  const click = await send("click", { window: "Sign up", id: "", name: "Identities" });
  const shot = await send("shot", { window: "Sign up", crop: null, path: join(workDir, "menu.png") });

  assert.equal(click.error, "");
  assert.match(shot.text, /menu opened/);
});

test("type by name finds a code editor by its aria-placeholder, not the hidden textarea with that placeholder", async () => {
  writeFileSync(
    join(workDir, "editor.html"),
    `<!doctype html><title>Editor - Fixture</title>
<textarea placeholder="Enter file content here" hidden></textarea>
<div contenteditable="true" role="textbox" aria-placeholder="Enter file content here"
  oninput="echo.textContent = 'saved ' + this.textContent"></div>
<p id="echo"></p>`,
  );

  await send("open", { url: "editor.html" });
  const typed = await send("type", { window: "Editor", id: "", name: "Enter file content here", text: "timeout 20" });
  const shot = await send("shot", { window: "Editor", crop: null, path: join(workDir, "editor.png") });
  const controls = await send("controls", { window: "Editor", name: "", kind: "textbox" });

  assert.equal(typed.error, "");
  assert.match(shot.text, /saved timeout 20/);
  assert.equal(controls.text, 'textbox id="" name="Enter file content here"');
});

test("action on a title two pages share goes to the newest page", async () => {
  writeFileSync(join(workDir, "twin-1.html"), "<!doctype html><title>Twin - Fixture</title><p>first</p>");
  writeFileSync(join(workDir, "twin-2.html"), "<!doctype html><title>Twin - Fixture</title><p>second</p>");

  await send("open", { url: "twin-1.html" });
  await send("open", { url: "twin-2.html" });
  const shot = await send("shot", { window: "Twin", crop: null, path: join(workDir, "twin.png") });

  assert.equal(shot.error, "");
  assert.equal(shot.text, "second");
});

test("download saves the file to the path relative to the working folder", async () => {
  const download = await send("download", { window: "Sign up", id: "", name: "Download token", path: "saved/token.jwt" });

  const saved = join(workDir, "saved", "token.jwt");
  assert.equal(download.error, "");
  assert.deepEqual(download.files, [saved]);
  assert.equal(readFileSync(saved, "utf8"), "a token");
});

test("download of a control the page lacks fails without stopping the driver", async () => {
  const run = await runDriver([], [
    { action: "open", args: { url: pageURL } },
    { action: "download", args: { window: "Sign up", id: "", name: "No such link", path: "missing.jwt" } },
    { action: "controls", args: { window: "Sign up", name: "Download token", kind: "" } },
  ]);

  const [, download, controls] = run.replies;
  assert.equal(download.ok, false);
  assert.ok(download.error.includes("No such link"), download.error);
  assert.equal(controls.error, "");
  assert.equal(run.exitCode, 0);
});

test("controls lists the page's controls of the kind, with their ids and names", async () => {
  const controls = await send("controls", { window: "Sign up", name: "", kind: "combobox" });

  assert.equal(controls.error, "");
  assert.equal(controls.text, 'combobox id="branch" name="Branch"\ncombobox id="" name="Card color"');
});

test("controls with no filter fails", async () => {
  const controls = await send("controls", { window: "Sign up", name: "", kind: "" });

  assert.equal(controls.ok, false);
  assert.equal(controls.error, 'listing the controls of page "Sign up" needs a name or a kind to filter by');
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

test("firefox with --video fails the run", async () => {
  const run = await runDriver(["--browser", "firefox", "--video", mkdtempSync(join(workDir, "videos-"))], [
    { action: "open", args: { url: pageURL } },
  ]);

  assert.equal(run.replies[0].error, "--video records an Edge or Chrome window, and Firefox has none the driver can place");
  assert.notEqual(run.exitCode, 0);
});

test("Edge sends no failed logon of the account", async (context) => {
  const started = new Date().toISOString();
  const edgeDriver = startDriver([]);

  const opened = await sendTo(edgeDriver, 1, "open", { url: pageURL });
  // The browser tests the password about half a second after it starts.
  await sleep(3000);
  assert.equal(await stopDriver(edgeDriver), 0);

  assert.equal(opened.error, "");
  const query = `*[System[EventID=4625 and TimeCreated[@SystemTime>='${started}']] and ` +
    `EventData[Data[@Name='TargetUserName']='${userInfo().username}']]`;
  const events = spawnSync("wevtutil", ["qe", "Security", `/q:${query}`, "/f:xml"], { encoding: "utf8" });
  if (events.stderr.includes("Access is denied")) {
    context.skip("reading the Security log needs an elevated shell");
    return;
  }
  assert.equal(events.status, 0, events.stderr);
  assert.equal(events.stdout.trim(), "");
});

test("browser that does not exist fails the run with its path", async () => {
  const missingBrowser = join(workDir, "no-such-browser.exe");

  const run = await runDriver(["--browser", missingBrowser], [{ action: "open", args: { url: pageURL } }]);

  assert.equal(run.replies[0].ok, false);
  assert.ok(run.replies[0].error.includes(missingBrowser), run.replies[0].error);
  assert.notEqual(run.exitCode, 0);
});
