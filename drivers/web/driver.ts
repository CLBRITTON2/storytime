import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { chromium, firefox } from "playwright";
import type { BrowserContext, BrowserContextOptions, Locator, Page } from "playwright";

interface Control {
  window: string;
  id: string;
  name: string;
}

interface TypedText extends Control {
  text: string;
}

interface PickedItem extends Control {
  item: string;
}

interface ShotRequest {
  window: string;
  crop: object | null;
  mark: string[] | null;
  // "window" keeps the window's height, "" grows the window to the page's content.
  height: "" | "window";
  path: string;
}

interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

interface PageOpen {
  url: string;
}

interface FileDownload extends Control {
  path: string;
}

// name is a part of a control's name and kind its role. Either may be empty.
interface ControlFilter {
  window: string;
  name: string;
  kind: string;
}

interface WindowTextRequest {
  window: string;
}

interface ListedControl {
  kind: string;
  id: string;
  name: string;
}

type DriverRequest =
  | { id: number; action: "open"; args: PageOpen }
  | { id: number; action: "click"; args: Control }
  | { id: number; action: "type"; args: TypedText }
  | { id: number; action: "pick"; args: PickedItem }
  | { id: number; action: "shot"; args: ShotRequest }
  | { id: number; action: "download"; args: FileDownload }
  | { id: number; action: "controls"; args: ControlFilter }
  | { id: number; action: "window_text"; args: WindowTextRequest };

// start is when the file's first frame was taken, in milliseconds since the Unix epoch.
interface Recording {
  file: string;
  start: number;
}

interface DriverReply {
  id: number;
  ok: boolean;
  error: string;
  files: string[];
  text: string;
  url: string;
  video: Recording | null;
}

// page is the page the action went to, whose recording the reply names.
interface Capture {
  files: string[];
  text: string;
  url: string;
  page: Page;
}

function nothingCapturedOn(page: Page): Capture {
  return { files: [], text: "", url: "", page: page };
}

const pageWaitMs = 15000;

const viewport = { width: 1280, height: 800 };

const controlRoles = [
  "button",
  "link",
  "checkbox",
  "radio",
  "switch",
  "tab",
  "menuitem",
  "option",
  "textbox",
  "searchbox",
  "spinbutton",
  "combobox",
  "listbox",
] as const;

// The newest page comes first, so an action goes to the page the last open made, not an older page with the same title.
async function pageTitled(context: BrowserContext, window: string): Promise<Page> {
  const deadline = Date.now() + pageWaitMs;
  for (;;) {
    const titles: string[] = [];
    for (const page of context.pages().toReversed()) {
      const title = await page.title();
      if (title.includes(window)) {
        return page;
      }
      titles.push(title);
    }
    if (Date.now() > deadline) {
      throw new Error(`no page's title holds "${window}" after ${pageWaitMs} ms, the pages are ${JSON.stringify(titles)}`);
    }
    await sleep(250);
  }
}

// An id matches the element's id or data-testid, a name its accessible name in any role a person acts on, its label or
// its placeholder. A code editor such as Gitea's has only a placeholder, and type clears it before it types, so its text
// cannot find it again. When no element has that label or name, a name matches the exact visible text, since apps such
// as the Ziti console make plain divs clickable with no role or label.
async function controlLocator(page: Page, control: Control): Promise<Locator> {
  if (control.id !== "") {
    return page.locator(`id=${control.id}`).or(page.getByTestId(control.id));
  }
  const byPlaceholder = page
    .getByPlaceholder(control.name, { exact: true })
    .or(page.locator(`[aria-placeholder=${JSON.stringify(control.name)}]`))
    .filter({ visible: true });
  let byName = page.getByLabel(control.name, { exact: true }).or(byPlaceholder);
  for (const role of controlRoles) {
    byName = byName.or(page.getByRole(role, { name: control.name, exact: true }));
  }
  const byText = page.getByText(control.name, { exact: true }).filter({ visible: true });
  await byName.or(byText).first().waitFor({ timeout: pageWaitMs });
  if ((await byName.count()) > 0) {
    return byName;
  }
  return byText;
}

// Runs in the page. The kind is the element's role attribute, else the role its tag implies, and the name its
// aria-label, its label, its placeholder or its own text.
function controlsOnPage(): ListedControl[] {
  const implicitRoles: Record<string, string> = { A: "link", BUTTON: "button", SELECT: "combobox", TEXTAREA: "textbox" };
  const inputRoles: Record<string, string> = { checkbox: "checkbox", radio: "radio", button: "button", submit: "button" };
  const listed: ListedControl[] = [];
  const selector = "[id], [data-testid], [role], a, button, input, select, textarea";
  for (const element of Array.from(document.querySelectorAll(selector))) {
    // An svg with an id is an icon, not a control, and has no innerText.
    if (!(element instanceof HTMLElement)) {
      continue;
    }
    if (element.offsetParent === null && element.tagName !== "BODY") {
      continue;
    }
    let kind = element.getAttribute("role") ?? implicitRoles[element.tagName] ?? "";
    if (element instanceof HTMLInputElement) {
      kind = element.getAttribute("role") ?? inputRoles[element.type] ?? "textbox";
    }
    let label = "";
    if (element instanceof HTMLInputElement || element instanceof HTMLSelectElement || element instanceof HTMLTextAreaElement) {
      label = element.labels?.[0]?.innerText ?? "";
    }
    const placeholder = element.getAttribute("placeholder") ?? element.getAttribute("aria-placeholder") ?? "";
    const ownText = element.innerText.trim().split("\n")[0].slice(0, 80);
    const name = element.getAttribute("aria-label") || label || placeholder || ownText;
    const id = element.id || (element.getAttribute("data-testid") ?? "");
    listed.push({ kind: kind, id: id, name: name.trim() });
  }
  return listed;
}

async function listControls(page: Page, filter: ControlFilter): Promise<string> {
  if (filter.name === "" && filter.kind === "") {
    throw new Error(`listing the controls of page "${filter.window}" needs a name or a kind to filter by`);
  }
  const lines: string[] = [];
  for (const control of await page.evaluate(controlsOnPage)) {
    const kindMatches = filter.kind === "" || control.kind.toLowerCase() === filter.kind.toLowerCase();
    const nameMatches = filter.name === "" || control.name.toLowerCase().includes(filter.name.toLowerCase());
    if (kindMatches && nameMatches) {
      lines.push(`${control.kind} id="${control.id}" name="${control.name}"`);
    }
  }
  if (lines.length === 0) {
    throw new Error(`page "${filter.window}" has no visible control of kind "${filter.kind}" whose name holds "${filter.name}"`);
  }
  return lines.join("\n");
}

// Runs in the page. Apps such as the Ziti console scroll inside an inner element rather than the document, so the
// height also counts each scrolling element's content below its top in the viewport. A document whose overflow is
// hidden counts for nothing: the Ziti console hides it on its policy pages, where a table sized to the window always
// reaches 75 px past it.
function contentHeight(): number {
  let documentOverflowY = getComputedStyle(document.documentElement).overflowY;
  if (documentOverflowY === "visible") {
    documentOverflowY = getComputedStyle(document.body).overflowY;
  }
  let height = 0;
  if (documentOverflowY !== "hidden" && documentOverflowY !== "clip") {
    height = document.documentElement.scrollHeight;
  }
  for (const element of Array.from(document.querySelectorAll("*"))) {
    const overflowY = getComputedStyle(element).overflowY;
    if (overflowY === "auto" || overflowY === "scroll") {
      height = Math.max(height, element.getBoundingClientRect().top + element.scrollHeight);
    }
  }
  return Math.ceil(height);
}

// Runs in the page. A body or wrapper stretched to the window by min-height draws nothing, so it does not pad the shot.
function drawnContentBottom(): number {
  const transparent = "rgba(0, 0, 0, 0)";
  let pageBackground = getComputedStyle(document.body).backgroundColor;
  if (pageBackground === transparent) {
    pageBackground = getComputedStyle(document.documentElement).backgroundColor;
  }
  let bottom = 0;
  const textNodes = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const range = document.createRange();
  for (let node = textNodes.nextNode(); node !== null; node = textNodes.nextNode()) {
    const parent = node.parentElement;
    if (parent === null || node.textContent?.trim() === "" || getComputedStyle(parent).visibility !== "visible") {
      continue;
    }
    range.selectNodeContents(node);
    bottom = Math.max(bottom, range.getBoundingClientRect().bottom);
  }
  const drawnTags = "img, svg, canvas, video, iframe, input, select, textarea, button, hr";
  const sides = ["top", "right", "bottom", "left"];
  for (const element of Array.from(document.body.querySelectorAll("*"))) {
    const style = getComputedStyle(element);
    const box = element.getBoundingClientRect();
    if (style.visibility !== "visible" || box.width === 0 || box.height === 0) {
      continue;
    }
    const bordered = sides.some((side) => parseFloat(style.getPropertyValue(`border-${side}-width`)) > 0);
    const ownBackground =
      style.backgroundImage !== "none" ||
      (style.backgroundColor !== transparent && style.backgroundColor !== pageBackground);
    if (element.matches(drawnTags) || bordered || ownBackground) {
      bottom = Math.max(bottom, box.bottom);
    }
  }
  return bottom;
}

// Runs in the page. A marked element in a table row marks the whole row.
function markedBox(element: Element): Box {
  const box = (element.closest("tr, [role=row]") ?? element).getBoundingClientRect();
  return { x: box.x, y: box.y, width: box.width, height: box.height };
}

// Marked boxes that overlap or touch, such as marked rows of one table, become one box around their union, so stacked
// rows show one callout, not one each.
function markUnions(boxes: Box[]): Box[] {
  const unions = boxes.map((box) => ({ ...box }));
  for (let merged = true; merged; ) {
    merged = false;
    for (let first = 0; first < unions.length && !merged; first++) {
      for (let second = first + 1; second < unions.length && !merged; second++) {
        const firstBox = unions[first];
        const secondBox = unions[second];
        const touching =
          firstBox.x <= secondBox.x + secondBox.width + 1 && secondBox.x <= firstBox.x + firstBox.width + 1 &&
          firstBox.y <= secondBox.y + secondBox.height + 1 && secondBox.y <= firstBox.y + firstBox.height + 1;
        if (touching) {
          const left = Math.min(firstBox.x, secondBox.x);
          const top = Math.min(firstBox.y, secondBox.y);
          const right = Math.max(firstBox.x + firstBox.width, secondBox.x + secondBox.width);
          const bottom = Math.max(firstBox.y + firstBox.height, secondBox.y + secondBox.height);
          unions[first] = { x: left, y: top, width: right - left, height: bottom - top };
          unions.splice(second, 1);
          merged = true;
        }
      }
    }
  }
  return unions;
}

// The callout's stroke starts 6 px outside the union and is cut to the shot, so a box at the shot's edge still shows
// its stroke there.
function calloutBox(union: Box, shot: Box): Box {
  const gap = 6;
  const stroke = 3;
  const left = Math.max(union.x - gap - stroke, shot.x);
  const top = Math.max(union.y - gap - stroke, shot.y);
  const right = Math.min(union.x + union.width + gap + stroke, shot.x + shot.width);
  const bottom = Math.min(union.y + union.height + gap + stroke, shot.y + shot.height);
  return { x: left, y: top, width: right - left, height: bottom - top };
}

// Runs in the page.
function drawCallouts(callouts: Box[]): void {
  for (const box of callouts) {
    const callout = document.createElement("div");
    callout.setAttribute("data-storytime-mark", "");
    callout.style.cssText =
      `position: fixed; left: ${box.x}px; top: ${box.y}px; width: ${box.width}px; height: ${box.height}px; ` +
      "border: 3px solid #F4044D; border-radius: 8px; box-sizing: border-box; " +
      "z-index: 2147483647; pointer-events: none;";
    document.body.append(callout);
  }
}

function removeMarks(): void {
  for (const callout of Array.from(document.querySelectorAll("[data-storytime-mark]"))) {
    callout.remove();
  }
}

async function shootMarked(page: Page, window: string, marked: string[], clip: Box, path: string): Promise<void> {
  try {
    const boxes: Box[] = [];
    for (const name of marked) {
      const element = await controlLocator(page, { window: window, id: "", name: name });
      boxes.push(await element.evaluate(markedBox));
    }
    const callouts = markUnions(boxes).map((union) => calloutBox(union, clip));
    await page.evaluate(drawCallouts, callouts);
    await page.screenshot({ path: path, clip: clip, animations: "disabled", caret: "hide" });
  } finally {
    await page.evaluate(removeMarks);
  }
}

// A clip of the grown window, not a smaller window, so the page does not lay itself out again for the shot. The marks
// are placed in the grown window, where the page has its shot's layout.
async function shootDrawnContent(page: Page, window: string, marked: string[], path: string): Promise<void> {
  const height = Math.min(Math.max(await page.evaluate(contentHeight), viewport.height), 3000);
  await page.setViewportSize({ width: viewport.width, height: height });
  try {
    const drawnHeight = Math.ceil(await page.evaluate(drawnContentBottom)) + 48;
    const clip = { x: 0, y: 0, width: viewport.width, height: Math.min(drawnHeight, height) };
    await shootMarked(page, window, marked, clip, path);
  } finally {
    await page.setViewportSize(viewport);
    // Resize handlers run before the next frame, so after it the page has seen its window back at 800.
    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(resolve)));
  }
}

async function runAction(context: BrowserContext, request: DriverRequest): Promise<Capture> {
  switch (request.action) {
    case "open": {
      const page = await context.newPage();
      await page.goto(request.args.url);
      return nothingCapturedOn(page);
    }
    case "click": {
      const page = await pageTitled(context, request.args.window);
      const control = await controlLocator(page, request.args);
      await control.click();
      return nothingCapturedOn(page);
    }
    case "type": {
      const page = await pageTitled(context, request.args.window);
      const control = await controlLocator(page, request.args);
      // Real keys, with "\n" as Enter: some pages act only on key events (ZAC's tag fields commit on Enter's keyup).
      await control.fill("");
      await control.pressSequentially(request.args.text);
      return nothingCapturedOn(page);
    }
    case "pick": {
      const picked = request.args;
      if (picked.id === "" && picked.name === "") {
        throw new Error(`pick of "${picked.item}" names no id or name, and the web driver needs one`);
      }
      const page = await pageTitled(context, picked.window);
      const control = await controlLocator(page, picked);
      const tagName = await control.evaluate((element) => element.tagName);
      if (tagName === "SELECT") {
        await control.selectOption({ label: picked.item });
        return nothingCapturedOn(page);
      }
      await control.click();
      await page.getByRole("option", { name: picked.item, exact: true }).click();
      return nothingCapturedOn(page);
    }
    case "shot": {
      const shot = request.args;
      if (shot.crop !== null) {
        throw new Error("the web driver shoots the page's whole visible area and takes no crop");
      }
      const page = await pageTitled(context, shot.window);
      // The text is read before the shot, so the shot is never older than the text expect checks: a page can
      // still be waiting on its server when the shot is asked for.
      const text = await page.locator("body").innerText();
      if (shot.height === "window") {
        await shootMarked(page, shot.window, shot.mark ?? [], { x: 0, y: 0, ...viewport }, shot.path);
      } else {
        await shootDrawnContent(page, shot.window, shot.mark ?? [], shot.path);
      }
      return { files: [shot.path], text: text, url: page.url(), page: page };
    }
    case "download": {
      const download = request.args;
      const page = await pageTitled(context, download.window);
      const control = await controlLocator(page, download);
      const [file] = await Promise.all([page.waitForEvent("download", { timeout: pageWaitMs }), control.click()]);
      const path = resolve(download.path);
      await file.saveAs(path);
      return { files: [path], text: "", url: "", page: page };
    }
    case "controls": {
      const page = await pageTitled(context, request.args.window);
      return { files: [], text: await listControls(page, request.args), url: "", page: page };
    }
    case "window_text": {
      const page = await pageTitled(context, request.args.window);
      return { files: [], text: await page.locator("body").innerText(), url: "", page: page };
    }
    default: {
      const unknown: { action: string } = request;
      throw new Error(`the web driver has no action ${unknown.action}`);
    }
  }
}

// Playwright records each page to a file of its own from when the page is created, so the reply of an action names
// the recording of the page it went to.
async function recordingOf(page: Page): Promise<Recording | null> {
  const video = page.video();
  if (video === null) {
    return null;
  }
  const start = pageStarts.get(page);
  if (start === undefined) {
    throw new Error(`page "${await page.title()}" is recorded, but the driver did not see it open`);
  }
  return { file: await video.path(), start: start };
}

// Firefox is Playwright's own build, since Playwright cannot drive an installed Firefox. The browser connects directly,
// since an app under test may point the Windows proxy at one that refuses it. The page a persistent context opens with
// is created during launch, so its start is when launch returns.
async function launchContext(commandLine: string[], profile: string): Promise<BrowserContext> {
  const { values } = parseArgs({
    args: commandLine,
    options: { browser: { type: "string" }, video: { type: "string" } },
  });
  // A relative url in open resolves against the driver's working folder, the story file's folder.
  const contextOptions: BrowserContextOptions = { viewport: viewport, baseURL: pathToFileURL(process.cwd() + "/").href };
  if (values.video !== undefined) {
    contextOptions.recordVideo = { dir: values.video, size: viewport };
  }
  let context: BrowserContext;
  if (values.browser === "firefox") {
    context = await firefox.launchPersistentContext(profile, {
      ...contextOptions,
      firefoxUserPrefs: { "network.proxy.type": 0 },
    });
  } else {
    // Edge and Chrome on Windows test a new profile's account for a blank password by logging it on with an empty one,
    // a failed logon (Security event 4625) that counts toward a lockout policy, and skip the test while
    // os_password_last_changed is not older than the account's password. internal/browser seeds chromedp's alike.
    await writeFile(
      join(profile, "Local State"),
      JSON.stringify({ password_manager: { os_password_blank: false, os_password_last_changed: "9223372036854775807" } }),
    );
    if (values.browser === undefined) {
      context = await chromium.launchPersistentContext(profile, {
        ...contextOptions,
        channel: "msedge",
        args: ["--no-proxy-server"],
      });
    } else {
      context = await chromium.launchPersistentContext(profile, {
        ...contextOptions,
        executablePath: values.browser,
        args: ["--no-proxy-server"],
      });
    }
  }
  const launched = Date.now();
  for (const page of context.pages()) {
    pageStarts.set(page, launched);
  }
  context.on("page", (page) => pageStarts.set(page, Date.now()));
  return context;
}

// When each page opened, in milliseconds since the Unix epoch: its recording's first frame.
const pageStarts = new Map<Page, number>();
const profile = await mkdtemp(join(tmpdir(), "storytime-web-"));
// A browser that fails to launch fails each request with the reason, so the run's error names it. The empty catch
// only keeps Node from exiting on the rejection before the first request awaits it.
const contextReady = launchContext(process.argv.slice(2), profile);
contextReady.catch(() => {});
for await (const line of createInterface({ input: process.stdin })) {
  const request = JSON.parse(line) as DriverRequest;
  let reply: DriverReply;
  try {
    const captured = await runAction(await contextReady, request);
    const video = await recordingOf(captured.page);
    reply = { id: request.id, ok: true, error: "", files: captured.files, text: captured.text, url: captured.url, video: video };
  } catch (error) {
    let message = String(error);
    if (error instanceof Error) {
      message = error.message;
    }
    reply = { id: request.id, ok: false, error: message, files: [], text: "", url: "", video: null };
  }
  process.stdout.write(JSON.stringify(reply) + "\n");
}
try {
  // A failed launch throws here again, so the driver exits non-zero.
  const context = await contextReady;
  await context.close();
} finally {
  await rm(profile, { recursive: true, force: true, maxRetries: 10 });
}
