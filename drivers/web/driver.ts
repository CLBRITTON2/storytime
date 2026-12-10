import { createInterface } from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { chromium, firefox } from "playwright";
import type { Browser, BrowserContext, Locator, Page } from "playwright";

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
  path: string;
}

interface PageOpen {
  url: string;
}

type DriverRequest =
  | { id: number; action: "open"; args: PageOpen }
  | { id: number; action: "click"; args: Control }
  | { id: number; action: "type"; args: TypedText }
  | { id: number; action: "pick"; args: PickedItem }
  | { id: number; action: "shot"; args: ShotRequest };

interface DriverReply {
  id: number;
  ok: boolean;
  error: string;
  files: string[];
  text: string;
  url: string;
}

interface Capture {
  files: string[];
  text: string;
  url: string;
}

const nothingCaptured: Capture = { files: [], text: "", url: "" };

const pageWaitMs = 15000;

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

async function pageTitled(context: BrowserContext, window: string): Promise<Page> {
  const deadline = Date.now() + pageWaitMs;
  for (;;) {
    const titles: string[] = [];
    for (const page of context.pages()) {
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

// An id matches the element's id or data-testid, a name its accessible name in any role a person acts on, or its label.
function controlLocator(page: Page, control: Control): Locator {
  if (control.id !== "") {
    return page.locator(`id=${control.id}`).or(page.getByTestId(control.id));
  }
  let byName = page.getByLabel(control.name, { exact: true });
  for (const role of controlRoles) {
    byName = byName.or(page.getByRole(role, { name: control.name, exact: true }));
  }
  return byName;
}

async function runAction(context: BrowserContext, request: DriverRequest): Promise<Capture> {
  switch (request.action) {
    case "open": {
      const page = await context.newPage();
      await page.goto(request.args.url);
      return nothingCaptured;
    }
    case "click": {
      const page = await pageTitled(context, request.args.window);
      await controlLocator(page, request.args).click();
      return nothingCaptured;
    }
    case "type": {
      const page = await pageTitled(context, request.args.window);
      await controlLocator(page, request.args).fill(request.args.text);
      return nothingCaptured;
    }
    case "pick": {
      const picked = request.args;
      if (picked.id === "" && picked.name === "") {
        throw new Error(`pick of "${picked.item}" names no id or name, and the web driver needs one`);
      }
      const page = await pageTitled(context, picked.window);
      const control = controlLocator(page, picked);
      const tagName = await control.evaluate((element) => element.tagName);
      if (tagName === "SELECT") {
        await control.selectOption({ label: picked.item });
        return nothingCaptured;
      }
      await control.click();
      await page.getByRole("option", { name: picked.item, exact: true }).click();
      return nothingCaptured;
    }
    case "shot": {
      const shot = request.args;
      if (shot.crop !== null) {
        throw new Error("the web driver shoots the page's whole visible area and takes no crop");
      }
      const page = await pageTitled(context, shot.window);
      await page.screenshot({ path: shot.path, animations: "disabled", caret: "hide" });
      const text = await page.locator("body").innerText();
      return { files: [shot.path], text: text, url: page.url() };
    }
    default: {
      const unknown: { action: string } = request;
      throw new Error(`the web driver has no action ${unknown.action}`);
    }
  }
}

// Firefox is Playwright's own build, since Playwright cannot drive an installed Firefox. The browser connects directly,
// since an app under test may point the Windows proxy at one that refuses it.
async function launchBrowser(commandLine: string[]): Promise<Browser> {
  const { values } = parseArgs({ args: commandLine, options: { browser: { type: "string" } } });
  if (values.browser === undefined) {
    return chromium.launch({ channel: "msedge", args: ["--no-proxy-server"] });
  }
  if (values.browser === "firefox") {
    return firefox.launch({ firefoxUserPrefs: { "network.proxy.type": 0 } });
  }
  return chromium.launch({ executablePath: values.browser, args: ["--no-proxy-server"] });
}

// A browser that fails to launch fails each request with the reason, so the run's error names it. The empty catch
// only keeps Node from exiting on the rejection before the first request awaits it.
const launched = launchBrowser(process.argv.slice(2));
// A relative url in open resolves against the driver's working folder, the story file's folder.
const contextReady = launched.then((browser) =>
  browser.newContext({ viewport: { width: 800, height: 600 }, baseURL: pathToFileURL(process.cwd() + "/").href }),
);
contextReady.catch(() => {});
for await (const line of createInterface({ input: process.stdin })) {
  const request = JSON.parse(line) as DriverRequest;
  let reply: DriverReply;
  try {
    const captured = await runAction(await contextReady, request);
    reply = { id: request.id, ok: true, error: "", ...captured };
  } catch (error) {
    let message = String(error);
    if (error instanceof Error) {
      message = error.message;
    }
    reply = { id: request.id, ok: false, error: message, ...nothingCaptured };
  }
  process.stdout.write(JSON.stringify(reply) + "\n");
}
// A failed launch throws here again, so the driver exits non-zero.
const browser = await launched;
await browser.close();
