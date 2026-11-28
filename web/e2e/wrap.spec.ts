import { cursorAfter, doc, expect, expectFile, open, test } from "./harness";

const WRAPPED = [
  "# Wrapped at eighty",
  "",
  "This paragraph is wrapped at eighty columns, the way a lot of hand-written",
  "markdown is. It runs on for a few lines so that there is no doubt about the",
  "width it was wrapped at, and it ends on a short line.",
  "",
  "A second paragraph that the test leaves alone, but which was wrapped by hand in",
  "a slightly",
  "odd way.",
  "",
].join("\n");

const UNWRAPPED = "# Not wrapped\n\nThis paragraph is a single long line, the way editors that soft-wrap produce it. It keeps going well past any width that anyone would hard-wrap at, so the document is plainly not wrapped.\n\nShort.\n";

const ADDED = " Here the user types a whole new sentence into the middle of it, long enough that the lines have to move.";

const longest = (text: string) => Math.max(...text.split("\n").map((l) => l.length));

test("an edited paragraph is re-wrapped at the document's own width", async ({ page, serve }) => {
  const served = await serve({ "a.md": WRAPPED });
  await open(page, served);
  await expect(doc(page).locator("p").first()).toHaveText(/^This paragraph is wrapped at eighty columns, the way a lot of hand-written markdown is\./);
  await cursorAfter(page, "markdown is.");
  await page.keyboard.type(ADDED);
  await expect.poll(() => served.read("a.md").replace(/\n/g, " ")).toContain("lines have to move. It runs on");
  const after = served.read("a.md");
  expect(longest(after)).toBeLessThanOrEqual(80);
  expect(after.split("\n\n")[1].split("\n").length, "the paragraph was reflowed, not left ragged").toBe(5);
  expect(after, "the paragraph nobody touched keeps its odd line breaks").toContain("was wrapped by hand in\na slightly\nodd way.\n");
});

test("a document that is not wrapped is never wrapped", async ({ page, serve }) => {
  const served = await serve({ "a.md": UNWRAPPED });
  await open(page, served);
  await cursorAfter(page, "soft-wrap produce it.");
  await page.keyboard.type(ADDED);
  await expectFile(served, "a.md", UNWRAPPED.replace("produce it.", "produce it." + ADDED));
});

test("--wrap off overrides a wrapped document", async ({ page, serve }) => {
  const served = await serve({ "a.md": WRAPPED }, "--wrap", "off");
  await open(page, served);
  await cursorAfter(page, "markdown is.");
  await page.keyboard.type(ADDED);
  await expect.poll(() => longest(served.read("a.md"))).toBeGreaterThan(250);
  expect(served.read("a.md")).toContain("was wrapped by hand in\na slightly\nodd way.\n");
});

test("--wrap <columns> overrides an unwrapped document, and applies to a new one", async ({ page, serve }) => {
  const served = await serve({ "a.md": UNWRAPPED, "new.md": "" }, "--wrap", "40");
  await open(page, served, "a.md");
  await cursorAfter(page, "soft-wrap produce it.");
  await page.keyboard.type(" Added.");
  await expect.poll(() => longest(served.read("a.md").split("\n\n")[1])).toBeLessThanOrEqual(40);
  expect(served.read("a.md")).toContain("# Not wrapped\n\nThis paragraph is a single long line,\n");

  await open(page, served, "new.md");
  await doc(page).click();
  await page.keyboard.type("A brand new document gets the width from the flag as soon as its first paragraph is long enough.");
  await expect.poll(() => served.read("new.md").split("\n").length).toBeGreaterThan(3);
  expect(longest(served.read("new.md"))).toBeLessThanOrEqual(40);
});

test("the wrapped file reads back as the same document", async ({ page, serve }) => {
  const served = await serve({ "a.md": "- item\n\n> quote\n" }, "--wrap", "30");
  await open(page, served);
  await cursorAfter(page, "item");
  await page.keyboard.type(" with enough words after it to wrap onto more lines - and a dash, 1. a number, # a hash");
  await cursorAfter(page, "quote");
  await page.keyboard.type(" that also goes on for long enough to need wrapping more than once");
  await expect(page.locator(".status")).toHaveText("Saved");
  await expect.poll(() => served.read("a.md").split("\n").length).toBeGreaterThan(8);
  const disk = served.read("a.md");
  expect(longest(disk)).toBeLessThanOrEqual(30);
  for (const line of disk.split("\n\n")[0].split("\n").slice(1)) expect(line).toMatch(/^ {2}\S/);
  for (const line of disk.split("\n\n")[1].trimEnd().split("\n")) expect(line).toMatch(/^> \S/);
  const shown = await doc(page).innerHTML();
  await page.reload();
  await expect(page.locator(".status")).toHaveText("Saved");
  expect(await doc(page).innerHTML()).toBe(shown);
  expect(await doc(page).locator("li").count()).toBe(1);
});
