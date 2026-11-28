import { mkdirSync, renameSync, symlinkSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { comment, doc, expect, expectFile, open, cursorAfter, test } from "./harness";

const files = (page: import("@playwright/test").Page) => page.locator(".tree .file");

// A 1x1 PNG.
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("every markdown file at any depth is listed, and nothing else", async ({ page, serve }) => {
  const served = await serve({
    "README.md": "# Root\n",
    "docs/guide.md": "# Guide\n",
    "docs/deep/er/still/notes.markdown": "# Deep\n",
    "docs/image.png": "not markdown",
    "notes.txt": "not markdown",
    ".hidden/secret.md": "# Hidden\n",
    "node_modules/pkg/README.md": "# Dependency\n",
  });
  await open(page, served);
  await expect(files(page)).toHaveText(["notes.markdown", "guide.md", "README.md"]);
  await expect(page.locator(".tree .dir-name")).toHaveText(["docs", "deep", "er", "still"]);
  await expect(page.locator(".tree")).not.toContainText("mdwizard.db");

  await files(page).filter({ hasText: "notes.markdown" }).click();
  await expect(doc(page).locator("h1")).toHaveText("Deep");
  await cursorAfter(page, "Deep");
  await page.keyboard.type("er");
  await expectFile(served, "docs/deep/er/still/notes.markdown", "# Deeper\n");
});

test("files created, changed, deleted and moved on disk show without a reload", async ({ page, serve }) => {
  const served = await serve({ "a.md": "# A\n", "old/b.md": "# B\n" });
  await open(page, served, "a.md");
  await expect(files(page)).toHaveCount(2);

  served.write("new.md", "# New\n");
  served.write("fresh/dir/c.md", "# C\n");
  await expect(files(page)).toHaveText(["c.md", "b.md", "a.md", "new.md"]);

  await files(page).filter({ hasText: "new.md" }).click();
  await expect(doc(page).locator("h1")).toHaveText("New");
  served.write("new.md", "# New, changed\n");
  await expect(doc(page).locator("h1")).toHaveText("New, changed");

  served.remove("new.md");
  await expect(page.locator(".notice")).toHaveText("This file has been deleted or moved.");
  await expect(files(page)).toHaveText(["c.md", "b.md", "a.md"]);

  renameSync(join(served.dir, "old"), join(served.dir, "renamed"));
  await expect(files(page)).toHaveText(["c.md", "b.md", "a.md"]);
  await expect(page.locator(".tree .dir-name")).toHaveText(["fresh", "dir", "renamed"]);
  served.remove("fresh");
  await expect(files(page)).toHaveText(["b.md", "a.md"]);
});

test("open thread counts show in the tree and follow the threads", async ({ page, serve }) => {
  const served = await serve({ "a.md": "Alpha text here.\n", "b.md": "Beta text here.\n" });
  await open(page, served, "a.md");
  await comment(page, "Alpha", "one");
  await comment(page, "here", "two");
  const count = (name: string) => files(page).filter({ hasText: name }).locator(".count");
  await expect(count("a.md")).toHaveText("2");
  await expect(count("b.md")).toHaveCount(0);
  expect(served.cli("resolve", "1").code).toBe(0);
  await expect(count("a.md")).toHaveText("1");
});

test("relative links open in the app and relative images render", async ({ page, serve }) => {
  const served = await serve({
    "README.md": "# Root\n\nSee the [guide](docs/guide.md) and [missing](nope.md) and [site](https://example.com).\n",
    "docs/guide.md": "# Guide\n\nBack to the [readme](../README.md#top).\n\n![logo](img/logo.png)\n\n![remote](https://example.com/x.png)\n",
  });
  mkdirSync(join(served.dir, "docs/img"), { recursive: true });
  writeFileSync(join(served.dir, "docs/img/logo.png"), PNG);
  await open(page, served, "README.md");

  await doc(page).getByText("guide").click({ modifiers: ["ControlOrMeta"] });
  await expect(doc(page).locator("h1")).toHaveText("Guide");
  await expect(page).toHaveURL(/#\/docs\/guide\.md$/);

  const img = doc(page).locator("img[src]");
  await expect(img).toHaveAttribute("src", "/files/docs/img/logo.png");
  await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(1);
  await expect(doc(page).locator(".image-remote")).toHaveText("remote");

  await doc(page).getByText("readme").click({ modifiers: ["ControlOrMeta"] });
  await expect(doc(page).locator("h1")).toHaveText("Root");

  // A plain click places the cursor; it does not navigate.
  await doc(page).getByText("guide").click();
  await expect(doc(page).locator("h1")).toHaveText("Root");
  // A link to a file that is not there goes nowhere.
  await doc(page).getByText("missing").click({ modifiers: ["ControlOrMeta"] });
  await expect(doc(page).locator("h1")).toHaveText("Root");
  expect(served.read("docs/guide.md"), "following links edits nothing").toContain("![logo](img/logo.png)");
});

test("symlinks are not followed out of the served directory", async ({ page, serve }) => {
  const served = await serve({ "a.md": "# A\n" });
  const outside = join(served.dir, "..", `outside-${Date.now()}`);
  mkdirSync(outside);
  writeFileSync(join(outside, "secret.md"), "# TOPSECRET\n");
  symlinkSync(join(outside, "secret.md"), join(served.dir, "link.md"));
  symlinkSync(outside, join(served.dir, "linkdir"));
  served.write("b.md", "# B\n");
  await open(page, served);
  await expect(files(page)).toHaveText(["a.md", "b.md"]);
  for (const path of ["link.md", "linkdir/secret.md", "../" + outside.split("/").pop() + "/secret.md"]) {
    const res = await page.request.get(new URL(`/api/versions?path=${encodeURIComponent(path)}`, page.url()).href);
    expect(res.status(), path).toBe(403);
    expect(await res.text()).not.toContain("TOPSECRET");
  }
});

test("the page opened without the token shows how to get in, and nothing else", async ({ browser, serve }) => {
  const served = await serve({ "a.md": "# Private\n" });
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto(served.url.split("?")[0]);
  await expect(page.locator(".locked")).toContainText("mdwizard url");
  await expect(page.locator("body")).not.toContainText("Private");
  await context.close();
});

test("an empty directory waits for its first file", async ({ page, serve }) => {
  const served = await serve({});
  await page.goto(served.url);
  await expect(page.locator(".tree")).toContainText("No markdown files here yet.");
  served.write("first.md", "# The first file\n");
  await expect(doc(page).locator("h1")).toHaveText("The first file");
  await expect(files(page)).toHaveText(["first.md"]);
});
