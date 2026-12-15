import { spawn } from "node:child_process";
import type { ChildProcessByStdio } from "node:child_process";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import type { Readable, Writable } from "node:stream";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { chromium, firefox } from "playwright";
import type { BrowserContext, Locator, Page } from "playwright";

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
  rest: boolean | null;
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
  | { id: number; action: "window_text"; args: WindowTextRequest }
  | { id: number; action: "front"; args: Record<string, never> };

// start is when the file's first frame was taken, in milliseconds since the Unix epoch.
interface Recording {
  file: string;
  start: number;
}

interface Point {
  x: number;
  y: number;
}

interface CursorMove {
  from: Point;
  to: Point;
  ms: number;
}

// A driver started with --video shows its pages in a window on the screen, which ffmpeg records. shownPage is the tab
// the window shows, and cursorAt where the cursor was drawn last, in the page's pixels.
interface RecordedWindow {
  ffmpeg: ChildProcessByStdio<Writable, null, Readable>;
  recording: Recording;
  errorLines: string[];
  shownPage: Page;
  cursorAt: Point;
}

interface DriverSession {
  context: BrowserContext;
  recorded: RecordedWindow | null;
}

type PersistentContextOptions = NonNullable<Parameters<typeof chromium.launchPersistentContext>[1]>;

interface DriverReply {
  id: number;
  ok: boolean;
  error: string;
  files: string[];
  text: string;
  url: string;
  video: Recording | null;
}

interface Capture {
  files: string[];
  text: string;
  url: string;
}

const nothingCaptured: Capture = { files: [], text: "", url: "" };

const pageWaitMs = 15000;

const viewport = { width: 1280, height: 800 };

const cursorMoveMs = 500;

// ffmpeg's gdigrab prints its input's start once the first frame is in: the wall-clock time of that frame, in seconds.
const firstFrameLine = /Duration: .*, start: (\d+\.\d+)/;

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

// In a recorded window, the page an action goes to becomes the shown tab first, so the video shows the action.
async function pageShown(context: BrowserContext, window: string, recorded: RecordedWindow | null): Promise<Page> {
  const page = await pageTitled(context, window);
  if (recorded !== null && page !== recorded.shownPage) {
    await page.bringToFront();
    recorded.shownPage = page;
  }
  return page;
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
    await page.screenshot({
      path: path,
      clip: clip,
      animations: "disabled",
      caret: "hide",
      style: "[data-storytime-cursor] { visibility: hidden !important; }",
    });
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

// Runs in the page. The cursor is an arrow drawn over the page, which ignores the pointer, so it never takes a click.
function moveCursor(move: CursorMove): void {
  let cursor = document.querySelector<HTMLElement>("[data-storytime-cursor]");
  if (cursor === null) {
    cursor = document.createElement("div");
    cursor.setAttribute("data-storytime-cursor", "");
    cursor.innerHTML =
      '<svg width="24" height="24" viewBox="0 0 24 24"><path d="M2 2 L2 19 L7 14.5 L10.5 22 L13.5 20.7 L10 13.2 L16.5 13 Z" ' +
      'fill="#000" stroke="#fff" stroke-width="1.5" stroke-linejoin="round"/></svg>';
    cursor.style.cssText = "position: fixed; left: -2px; top: -2px; z-index: 2147483647; pointer-events: none;";
    cursor.style.transform = `translate(${move.from.x}px, ${move.from.y}px)`;
    document.documentElement.append(cursor);
  }
  // Reading the box lays the cursor out where it is, so the transition starts there and not at the new spot.
  cursor.getBoundingClientRect();
  cursor.style.transition = `transform ${move.ms}ms ease-in-out`;
  cursor.style.transform = `translate(${move.to.x}px, ${move.to.y}px)`;
}

// Runs in the page. A smooth scroll has ended once the element has not moved for 5 frames.
function scrollSmoothlyIntoView(element: Element): Promise<void> {
  const box = element.getBoundingClientRect();
  if (box.top >= 0 && box.bottom <= innerHeight) {
    return Promise.resolve();
  }
  element.scrollIntoView({ behavior: "smooth", block: "center" });
  return new Promise((resolve) => {
    let lastTop = Number.NaN;
    let stillFrames = 0;
    const watch = (): void => {
      const top = element.getBoundingClientRect().top;
      if (top === lastTop) {
        stillFrames++;
      } else {
        stillFrames = 0;
      }
      lastTop = top;
      if (stillFrames >= 5) {
        resolve();
      } else {
        requestAnimationFrame(watch);
      }
    };
    requestAnimationFrame(watch);
  });
}

async function moveCursorTo(page: Page, control: Locator, recorded: RecordedWindow): Promise<void> {
  await control.evaluate(scrollSmoothlyIntoView);
  const box = await control.boundingBox();
  if (box === null) {
    throw new Error(`the control ${control} is not drawn on page "${await page.title()}", so the cursor cannot move to it`);
  }
  const to = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
  await page.evaluate(moveCursor, { from: recorded.cursorAt, to: to, ms: cursorMoveMs });
  await sleep(cursorMoveMs);
  recorded.cursorAt = to;
}

async function clickControl(page: Page, control: Locator, recorded: RecordedWindow | null): Promise<void> {
  if (recorded !== null) {
    await moveCursorTo(page, control, recorded);
  }
  await control.click();
}

interface WindowBounds {
  left?: number;
  top?: number;
  width?: number;
  height?: number;
  windowState?: "normal" | "minimized";
}

async function setWindowBounds(page: Page, bounds: WindowBounds): Promise<void> {
  const session = await page.context().newCDPSession(page);
  const { windowId } = await session.send("Browser.getWindowForTarget");
  await session.send("Browser.setWindowBounds", { windowId: windowId, bounds: bounds });
  await session.detach();
}

// Windows gives the foreground only to the window a process restores, so the window is minimized, then restored.
// Windows animates the restore after the call returns, for about 250 ms, so the driver replies 500 ms later and the
// video, which cuts this request, shows none of it.
async function bringWindowToFront(page: Page): Promise<void> {
  await setWindowBounds(page, { windowState: "minimized" });
  await setWindowBounds(page, { windowState: "normal" });
  await sleep(500);
}

async function runAction(session: DriverSession, request: DriverRequest): Promise<Capture> {
  const { context, recorded } = session;
  switch (request.action) {
    case "open": {
      const page = await context.newPage();
      if (recorded !== null) {
        recorded.shownPage = page;
      }
      await page.goto(request.args.url);
      if (recorded !== null) {
        // goto returns at the load event, before a page's own requests fill it and before the new tab first paints,
        // which the screen shows black.
        await page.waitForLoadState("networkidle");
        await page.evaluate(() => new Promise((painted) => requestAnimationFrame(() => requestAnimationFrame(painted))));
        await sleep(100);
      }
      return nothingCaptured;
    }
    case "click": {
      const page = await pageShown(context, request.args.window, recorded);
      await clickControl(page, await controlLocator(page, request.args), recorded);
      return nothingCaptured;
    }
    case "type": {
      const page = await pageShown(context, request.args.window, recorded);
      const control = await controlLocator(page, request.args);
      let keyDelayMs = 0;
      if (recorded !== null) {
        // Typing scrolls nothing itself, so a field that fills half the window, as a code editor does, stays put.
        const fillsHalfTheWindow = await control.evaluate((element) => {
          const box = element.getBoundingClientRect();
          return Math.min(box.bottom, innerHeight) - Math.max(box.top, 0) >= innerHeight / 2;
        });
        if (!fillsHalfTheWindow) {
          await control.evaluate(scrollSmoothlyIntoView);
        }
        keyDelayMs = 60;
      }
      // Real keys, with "\n" as Enter: some pages act only on key events (ZAC's tag fields commit on Enter's keyup).
      await control.fill("");
      await control.pressSequentially(request.args.text, { delay: keyDelayMs });
      return nothingCaptured;
    }
    case "pick": {
      const picked = request.args;
      if (picked.id === "" && picked.name === "") {
        throw new Error(`pick of "${picked.item}" names no id or name, and the web driver needs one`);
      }
      const page = await pageShown(context, picked.window, recorded);
      const control = await controlLocator(page, picked);
      const tagName = await control.evaluate((element) => element.tagName);
      if (tagName === "SELECT") {
        if (recorded !== null) {
          await moveCursorTo(page, control, recorded);
        }
        await control.selectOption({ label: picked.item });
        return nothingCaptured;
      }
      await clickControl(page, control, recorded);
      await clickControl(page, page.getByRole("option", { name: picked.item, exact: true }), recorded);
      return nothingCaptured;
    }
    case "shot": {
      const shot = request.args;
      if (shot.crop !== null) {
        throw new Error("the web driver shoots the page's whole visible area and takes no crop");
      }
      if (typeof shot.rest === "boolean") {
        throw new Error("the web driver has no rest wait, so a web shot takes no rest: take rest out of it");
      }
      const page = await pageShown(context, shot.window, recorded);
      // The text is read before the shot, so the shot is never older than the text expect checks: a page can
      // still be waiting on its server when the shot is asked for.
      const text = await page.locator("body").innerText();
      if (shot.height === "window") {
        await shootMarked(page, shot.window, shot.mark ?? [], { x: 0, y: 0, ...viewport }, shot.path);
      } else {
        await shootDrawnContent(page, shot.window, shot.mark ?? [], shot.path);
      }
      return { files: [shot.path], text: text, url: page.url() };
    }
    case "download": {
      const download = request.args;
      const page = await pageShown(context, download.window, recorded);
      const control = await controlLocator(page, download);
      const [file] = await Promise.all([
        page.waitForEvent("download", { timeout: pageWaitMs }),
        clickControl(page, control, recorded),
      ]);
      const path = resolve(download.path);
      await file.saveAs(path);
      return { files: [path], text: "", url: "" };
    }
    case "controls": {
      const page = await pageTitled(context, request.args.window);
      return { files: [], text: await listControls(page, request.args), url: "" };
    }
    case "window_text": {
      const page = await pageTitled(context, request.args.window);
      return { files: [], text: await page.locator("body").innerText(), url: "" };
    }
    case "front": {
      if (recorded === null) {
        throw new Error("front puts a recorded window in front, and this driver was started with no --video");
      }
      await bringWindowToFront(recorded.shownPage);
      return nothingCaptured;
    }
    default: {
      const unknown: { action: string } = request;
      throw new Error(`the web driver has no action ${unknown.action}`);
    }
  }
}

// Firefox is Playwright's own build, since Playwright cannot drive an installed Firefox. The browser connects directly,
// since an app under test may point the Windows proxy at one that refuses it.
async function launchContext(browser: string | undefined, options: PersistentContextOptions, profile: string): Promise<BrowserContext> {
  if (browser === "firefox") {
    return firefox.launchPersistentContext(profile, { ...options, firefoxUserPrefs: { "network.proxy.type": 0 } });
  }
  // Edge and Chrome on Windows test a new profile's account for a blank password by logging it on with an empty one,
  // a failed logon (Security event 4625) that counts toward a lockout policy, and skip the test while
  // os_password_last_changed is not older than the account's password. internal/browser seeds chromedp's alike.
  await writeFile(
    join(profile, "Local State"),
    JSON.stringify({ password_manager: { os_password_blank: false, os_password_last_changed: "9223372036854775807" } }),
  );
  // A headed Edge offers to save the password a story signs in with, in a bubble over the page the video shows.
  await mkdir(join(profile, "Default"));
  await writeFile(
    join(profile, "Default", "Preferences"),
    JSON.stringify({ credentials_enable_service: false, profile: { password_manager_enabled: false } }),
  );
  if (browser === undefined) {
    return chromium.launchPersistentContext(profile, { ...options, channel: "msedge", args: ["--no-proxy-server"] });
  }
  return chromium.launchPersistentContext(profile, { ...options, executablePath: browser, args: ["--no-proxy-server"] });
}

// placeWindow sizes the window so its page is 1280 by 800 pixels, at the screen's top left, and returns where the page
// is on the screen. Edge's frame around the page is wider than the one Playwright allows for, so Playwright's own
// sizing cuts 8 pixels off the page's right.
async function placeWindow(page: Page): Promise<Box> {
  const frame = await page.evaluate(() => ({ width: outerWidth - innerWidth, height: outerHeight - innerHeight }));
  const bounds = { left: 0, top: 0, width: viewport.width + frame.width, height: viewport.height + frame.height };
  await setWindowBounds(page, bounds);
  try {
    await page.waitForFunction((size) => innerWidth === size.width && innerHeight === size.height, viewport, {
      timeout: pageWaitMs,
    });
  } catch (error) {
    const shown = await page.evaluate(() => `${innerWidth}x${innerHeight} at ${devicePixelRatio}x`);
    throw new Error(`the window ${JSON.stringify(bounds)} shows its page at ${shown}, not ${viewport.width}x${viewport.height}`, {
      cause: error,
    });
  }
  const placed = await page.evaluate(() => ({ x: screenX, y: screenY, width: outerWidth, height: outerHeight, scale: devicePixelRatio }));
  if (placed.scale !== 1) {
    throw new Error(`the screen scales pages by ${placed.scale}, and --video records a page at 1 screen pixel per page pixel`);
  }
  const side = (placed.width - viewport.width) / 2;
  return { x: placed.x + side, y: placed.y + placed.height - viewport.height - side, ...viewport };
}

// recordScreen returns once gdigrab has the first frame of area, so the recording's start is that frame's time.
async function recordScreen(area: Box, file: string): Promise<Omit<RecordedWindow, "shownPage" | "cursorAt">> {
  const ffmpeg = spawn("ffmpeg", ["-hide_banner", "-f", "gdigrab", "-framerate", "30", "-draw_mouse", "0",
    "-offset_x", String(area.x), "-offset_y", String(area.y), "-video_size", `${area.width}x${area.height}`, "-i", "desktop",
    "-c:v", "libx264rgb", "-crf", "0", "-preset", "ultrafast", "-y", file],
    // ffmpeg reads q from stdin to stop, and must not write over the driver's replies.
    { stdio: ["pipe", "ignore", "pipe"] });
  const errorLines: string[] = [];
  const start = await new Promise<number>((resolveStart, rejectStart) => {
    createInterface({ input: ffmpeg.stderr }).on("line", (line) => {
      errorLines.push(line);
      if (errorLines.length > 20) {
        errorLines.shift();
      }
      const firstFrame = firstFrameLine.exec(line);
      if (firstFrame !== null) {
        resolveStart(Math.round(Number(firstFrame[1]) * 1000));
      }
    });
    ffmpeg.on("error", (error) => rejectStart(new Error(`--video starts ffmpeg from the PATH: ${error.message}`)));
    ffmpeg.on("exit", (code) => {
      rejectStart(new Error(`ffmpeg gdigrab to ${file} exited ${code} before its first frame: ${errorLines.join("\n")}`));
    });
  });
  return { ffmpeg: ffmpeg, recording: { file: file, start: start }, errorLines: errorLines };
}

async function stopRecording(recorded: RecordedWindow): Promise<void> {
  const exited = new Promise<number | null>((resolveExit) => recorded.ffmpeg.on("exit", resolveExit));
  recorded.ffmpeg.stdin.end("q");
  const code = await exited;
  if (code !== 0) {
    throw new Error(`ffmpeg recording ${recorded.recording.file} exited ${code}: ${recorded.errorLines.join("\n")}`);
  }
}

// With --video the browser shows its window, which the driver places and records with ffmpeg's gdigrab. The window is
// the page's size, so the recording shows what a shot shows. Chromium's sandbox stays on, since Edge shows a bar
// about the --no-sandbox Playwright passes otherwise.
async function startSession(commandLine: string[], profile: string): Promise<DriverSession> {
  const { values } = parseArgs({
    args: commandLine,
    options: { browser: { type: "string" }, video: { type: "string" } },
  });
  // A relative url in open resolves against the driver's working folder, the story file's folder.
  const baseURL = pathToFileURL(process.cwd() + "/").href;
  if (values.video === undefined) {
    return { context: await launchContext(values.browser, { viewport: viewport, baseURL: baseURL }, profile), recorded: null };
  }
  if (values.browser === "firefox") {
    throw new Error("--video records an Edge or Chrome window, and Firefox has none the driver can place");
  }
  const windowOptions = { viewport: null, baseURL: baseURL, headless: false, chromiumSandbox: true };
  const context = await launchContext(values.browser, windowOptions, profile);
  const firstPage = context.pages()[0];
  let screen: Omit<RecordedWindow, "shownPage" | "cursorAt">;
  try {
    const area = await placeWindow(firstPage);
    screen = await recordScreen(area, join(values.video, `web-${process.pid}.mkv`));
  } catch (error) {
    // A browser left open holds its profile's lockfile, so the profile cannot be removed.
    await context.close();
    throw error;
  }
  const recorded = { ...screen, shownPage: firstPage, cursorAt: { x: viewport.width / 2, y: viewport.height / 2 } };
  // A page that loads in a recorded window gets the cursor where it was on the page before. A page that navigates
  // again while the cursor is drawn loses it to the next load, so that failure is only noted on stderr.
  context.on("page", (page) => {
    page.on("domcontentloaded", () => {
      const move = { from: recorded.cursorAt, to: recorded.cursorAt, ms: 0 };
      page.evaluate(moveCursor, move).catch((error: Error) => {
        process.stderr.write(`draw the cursor on ${page.url()}: ${error.message}\n`);
      });
    });
  });
  return { context: context, recorded: recorded };
}

const profile = await mkdtemp(join(tmpdir(), "storytime-web-"));
// A browser that fails to launch fails each request with the reason, so the run's error names it. The empty catch
// only keeps Node from exiting on the rejection before the first request awaits it.
const sessionReady = startSession(process.argv.slice(2), profile);
sessionReady.catch(() => {});
for await (const line of createInterface({ input: process.stdin })) {
  const request = JSON.parse(line) as DriverRequest;
  let reply: DriverReply;
  try {
    const session = await sessionReady;
    const captured = await runAction(session, request);
    const video = session.recorded?.recording ?? null;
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
  const session = await sessionReady;
  if (session.recorded !== null) {
    await stopRecording(session.recorded);
  }
  await session.context.close();
} finally {
  await rm(profile, { recursive: true, force: true, maxRetries: 10 });
}
