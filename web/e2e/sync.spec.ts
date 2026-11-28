import { closeSync, openSync, renameSync, writeFileSync, writeSync } from "node:fs";
import { join } from "node:path";
import { cursorAfter, doc, expect, expectFile, open, test } from "./harness";

const TEXT = "# Notes\n\nThe quick brown fox jumps over the lazy dog.\n\nSecond paragraph stays here.\n";

test("an agent write shows in the open page within half a second", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  const wrote = Date.now();
  served.write("a.md", TEXT.replace("lazy", "sleepy"));
  await expect(doc(page)).toContainText("the sleepy dog", { timeout: 2000 });
  expect(Date.now() - wrote).toBeLessThan(500);
  await expect(doc(page).locator(".remote-change")).toHaveText("sleep");
});

test("user and agent edit different words of one paragraph at once", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await cursorAfter(page, "quick");
  // Both changes are made against the same text: the agent's file is
  // written before the user's keystrokes have reached the disk.
  await page.keyboard.type("est");
  served.write("a.md", TEXT.replace("lazy", "sleepy"));
  await expectFile(served, "a.md", "# Notes\n\nThe quickest brown fox jumps over the sleepy dog.\n\nSecond paragraph stays here.\n");
  await expect(doc(page)).toContainText("The quickest brown fox jumps over the sleepy dog.");
});

test("typing is never lost while agent writes are landing", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await cursorAfter(page, "Second paragraph");
  const typed = " has words typed into it one key at a time and";
  let writes = 0;
  // An agent that keeps rewriting the first paragraph from whatever is on
  // disk, as fast as it can, for as long as the user types.
  const agent = setInterval(() => {
    const now = served.read("a.md");
    served.write("a.md", now.replace(/fox( \d+)?/, `fox ${++writes}`));
  }, 40);
  await page.keyboard.type(typed, { delay: 15 });
  clearInterval(agent);
  expect(writes).toBeGreaterThan(5);
  await expect(page.locator(".status")).toHaveText("Saved");
  await expect.poll(() => served.read("a.md")).toContain(`Second paragraph${typed} stays here.`);
  await expect(doc(page)).toContainText(`Second paragraph${typed} stays here.`);
  expect(served.read("a.md")).toMatch(/brown fox \d+ jumps/);
});

test("typing in the paragraph the agent is rewriting loses nothing", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await cursorAfter(page, "lazy dog");
  const typed = " and then walks slowly home again";
  let writes = 0;
  const agent = setInterval(() => {
    served.write("a.md", served.read("a.md").replace(/The( \d+)? quick/, `The ${++writes} quick`));
  }, 50);
  await page.keyboard.type(typed, { delay: 20 });
  clearInterval(agent);
  await expect(page.locator(".status")).toHaveText("Saved");
  await expect.poll(() => served.read("a.md").replace(/\s+/g, " ")).toContain(`over the lazy dog${typed}.`);
  await expect(doc(page)).toContainText(`lazy dog${typed}.`);
  // The page and the file end up saying the same thing.
  const shown = async () => (await doc(page).innerText()).replace(/\s+/g, " ").replace(/^Notes/, "# Notes").trim();
  await expect.poll(async () => served.read("a.md").replace(/\s+/g, " ").trim() === (await shown())).toBe(true);
});

test("a remote change does not move the cursor", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await cursorAfter(page, "brown");
  // Each change is made to the file as it is, the way an agent edits.
  const changes: [string, (now: string) => string, string][] = [
    ["above the cursor's block", (now) => now.replace("# Notes", "# Notes, retitled at length"), "retitled at length"],
    ["before the cursor, in its paragraph", (now) => now.replace("The quick", "The very quick"), "The very quick"],
    ["on both sides of the cursor at once", (now) => now.replace("The very", "A").replace("lazy dog", "lazy dog and more"), "dog and more"],
    ["a block inserted above", (now) => "New first paragraph.\n\n" + now, "New first paragraph."],
    ["a block removed above", (now) => now.replace("New first paragraph.\n\n", ""), "A quick"],
  ];
  for (const [name, change, shows] of changes) {
    served.write("a.md", change(served.read("a.md")));
    await expect(doc(page), name).toContainText(shows);
    await page.keyboard.type("!");
    await expect(doc(page), name).toContainText("brown! fox");
    await page.keyboard.press("Backspace");
    await expect(page.locator(".status")).toHaveText("Saved");
    await expect.poll(() => served.read("a.md"), name).toContain("brown fox");
  }
});

test("two tabs on one document converge", async ({ page, context, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  const other = await context.newPage();
  await open(other, served);

  await cursorAfter(page, "quick");
  await cursorAfter(other, "lazy");
  await Promise.all([page.keyboard.type("AAA", { delay: 10 }), other.keyboard.type("BBB", { delay: 10 })]);
  const want = "The quickAAA brown fox jumps over the lazyBBB dog.";
  await expect(doc(page)).toContainText(want);
  await expect(doc(other)).toContainText(want);
  await expectFile(served, "a.md", TEXT.replace("quick", "quickAAA").replace("lazy", "lazyBBB"));
  // The mark on freshly arrived text fades; after that the two are identical.
  await expect(page.locator(".remote-change")).toHaveCount(0);
  await expect(other.locator(".remote-change")).toHaveCount(0);
  expect(await doc(page).innerHTML()).toBe(await doc(other).innerHTML());
});

test("edits made offline are kept and merged on reconnect", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await served.stop();
  await expect(page.locator(".status")).toContainText("Offline");

  await cursorAfter(page, "quick");
  await page.keyboard.type(" and offline");
  await expect(doc(page)).toContainText("quick and offline brown");
  served.write("a.md", TEXT.replace("Second", "Meanwhile the second"));

  await served.start();
  await expect(page.locator(".status")).toHaveText("Saved", { timeout: 10_000 });
  await expect(doc(page)).toContainText("Meanwhile the second paragraph");
  await expectFile(served, "a.md", TEXT.replace("quick", "quick and offline").replace("Second", "Meanwhile the second"));
});

test("a tab converges across a server that was killed", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await cursorAfter(page, "quick");
  await page.keyboard.type(" before");
  await expect(page.locator(".status")).toHaveText("Saved");
  await served.kill();
  await expect(page.locator(".status")).toContainText("Offline");
  await page.keyboard.type(" after");

  await served.start();
  await expect(page.locator(".status")).toHaveText("Saved", { timeout: 10_000 });
  await expectFile(served, "a.md", TEXT.replace("quick", "quick before after"));
  await expect(doc(page)).toContainText("quick before after brown");
});

test("the file is never seen half-written", async ({ page, serve }) => {
  const long = "# Big\n\n" + Array.from({ length: 400 }, (_, i) => `Paragraph ${i} with enough words in it to take some room.`).join("\n\n") + "\n\nThe end.\n";
  const served = await serve({ "a.md": long });
  await open(page, served);
  await cursorAfter(page, "Paragraph 0");
  let reads = 0;
  const bad: string[] = [];
  const reader = setInterval(() => {
    const now = served.read("a.md");
    reads++;
    if (!now.startsWith("# Big\n\nParagraph 0") || !now.endsWith("The end.\n")) bad.push(now.slice(0, 40) + "…" + now.slice(-20));
  }, 1);
  await page.keyboard.type(" keeps changing while something else is reading the file over and over", { delay: 12 });
  await expect(page.locator(".status")).toHaveText("Saved");
  await page.waitForTimeout(400);
  clearInterval(reader);
  expect(reads).toBeGreaterThan(100);
  expect(bad).toEqual([]);
});

// The ways a program replaces a file. However the agent's tool does it, a
// write based on a stale read has to merge the same way.
const writers: [string, (path: string, content: string) => Promise<void>][] = [
  [
    "a temporary file renamed over it",
    async (path, content) => {
      writeFileSync(path + ".tmp", content);
      renameSync(path + ".tmp", path);
    },
  ],
  [
    "truncating and rewriting in place, slowly",
    async (path, content) => {
      const fd = openSync(path, "w");
      await new Promise((r) => setTimeout(r, 150));
      writeSync(fd, content.slice(0, 20));
      await new Promise((r) => setTimeout(r, 150));
      writeSync(fd, content.slice(20));
      closeSync(fd);
    },
  ],
];

for (const [how, write] of writers) {
  test(`a stale whole-file write keeps the user's edits: ${how}`, async ({ page, serve }) => {
    const served = await serve({ "a.md": TEXT });
    await open(page, served);
    const readByAgent = served.read("a.md");
    await cursorAfter(page, "Second paragraph");
    await page.keyboard.type(", edited by the user,");
    await expectFile(served, "a.md", TEXT.replace("Second paragraph", "Second paragraph, edited by the user,"));

    await write(join(served.dir, "a.md"), readByAgent.replace("lazy", "sleepy"));
    const want = TEXT.replace("lazy", "sleepy").replace("Second paragraph", "Second paragraph, edited by the user,");
    await expectFile(served, "a.md", want);
    await expect(doc(page)).toContainText("the sleepy dog");
    await expect(doc(page)).toContainText("Second paragraph, edited by the user, stays here.");
    // And the user is still where they were.
    await page.keyboard.type(" still");
    await expectFile(served, "a.md", want.replace("by the user,", "by the user, still"));
  });
}
