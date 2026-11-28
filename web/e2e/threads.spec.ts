import { comment, cursorAfter, doc, expect, expectFile, open, selectText, test } from "./harness";

const TEXT = "# Plan\n\nThe launch is planned for the third quarter of next year.\n\nBudget is two million.\n";
const mark = (page: import("@playwright/test").Page) => doc(page).locator(".thread-mark");

test("a highlight stays on its text through edits from both sides", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await comment(page, "third quarter", "Which month?");

  const user: [string, string, string, string][] = [
    ["typing before it", "The launch", " really", "third quarter"],
    ["typing after it", "next year", " or so", "third quarter"],
    ["typing inside it", "third", " calendar", "third calendar quarter"],
  ];
  for (const [name, after, text, want] of user) {
    await cursorAfter(page, after);
    await page.keyboard.type(text);
    await expect(mark(page), name).toHaveText(want);
  }
  await expect(page.locator(".status")).toHaveText("Saved");

  const agent: [string, (now: string) => string, string][] = [
    ["agent inserts before it", (now) => now.replace("# Plan", "# Plan\n\nAn opening paragraph."), "third calendar quarter"],
    ["agent edits after it", (now) => now.replace("two million", "three million"), "third calendar quarter"],
    ["agent edits inside it", (now) => now.replace("calendar ", ""), "third quarter"],
    ["agent deletes before it", (now) => now.replace("An opening paragraph.\n\n", ""), "third quarter"],
    ["agent cuts off its start", (now) => now.replace("the third quarter", "the quarter"), "quarter"],
  ];
  for (const [name, change, want] of agent) {
    served.write("a.md", change(served.read("a.md")));
    await expect(mark(page), name).toHaveText(want);
    const [thread] = served.waiting();
    expect(thread.text, name).toBe(want);
    expect(thread.outdated, name).toBe(false);
    expect(served.read("a.md").split("\n")[thread.start_line - 1], name).toContain(want);
  }
});

test("a thread whose text is deleted becomes outdated and still works", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await comment(page, "third quarter", "Which month?");

  served.write("a.md", TEXT.replace(" for the third quarter of next year", ""));
  await expect(doc(page)).toContainText("The launch is planned.");
  await expect(mark(page)).toHaveCount(0);
  const card = page.locator(".thread.outdated");
  await expect(card).toBeVisible();
  await expect(card.locator(".quote")).toHaveText("third quarter");
  await expect(page.locator(".threads-rest h3").first()).toHaveText("Outdated (1)");

  const [thread] = served.waiting();
  expect(thread).toMatchObject({ outdated: true, quote: "third quarter", text: "", start_line: 0 });

  await card.locator("textarea").fill("Spring is fine.");
  await card.locator('[data-action="reply"]').click();
  await expect(card.locator(".message")).toHaveCount(2);
  expect(served.cli("resolve", String(thread.id), "Done").code).toBe(0);
  await expect(page.locator('[data-action="toggle-resolved"]')).toContainText("resolved (1)");
});

test("the user deleting commented text outdates the thread too", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await comment(page, "two million", "Sure?");
  await selectText(page, "two million");
  await page.keyboard.press("Backspace");
  await expect(page.locator(".thread.outdated")).toBeVisible();
  await expect(mark(page)).toHaveCount(0);
});

test("a re-wrap of the paragraph leaves the thread on the same words", async ({ page, serve }) => {
  const wrapped = "# Plan\n\nThe launch is planned for the\nthird quarter of next year.\n";
  const served = await serve({ "a.md": wrapped });
  await open(page, served);
  await comment(page, "planned for the third", "Reword");
  let [thread] = served.waiting();
  expect([thread.start_line, thread.end_line]).toEqual([3, 4]);

  served.write("a.md", "# Plan\n\nThe launch is\nplanned for\nthe third\nquarter of next year.\n");
  await expect.poll(() => served.waiting()[0].end_line).toBe(5);
  [thread] = served.waiting();
  expect(thread.text).toBe("planned for the third");
  expect([thread.start_line, thread.end_line]).toEqual([4, 5]);
  await expect(mark(page)).toHaveText("planned for the third");
  await expect(doc(page).locator(".remote-change")).toHaveCount(0);
});

test("threads sit beside their text and follow it", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT + "\n" + Array.from({ length: 12 }, (_, i) => `Filler paragraph ${i}.`).join("\n\n") + "\n\nThe very last line.\n" });
  await open(page, served);
  await comment(page, "third quarter", "First");
  await comment(page, "very last", "Second");

  const top = async (sel: string) => (await page.locator(sel).first().boundingBox())!.y;
  const cards = page.locator(".thread.anchored");
  await expect(cards).toHaveCount(2);
  expect(Math.abs((await top('.thread:has-text("First")')) - (await top('.thread-mark:has-text("third quarter")')))).toBeLessThan(30);
  expect(Math.abs((await top('.thread:has-text("Second")')) - (await top('.thread-mark:has-text("very last")')))).toBeLessThan(30);

  const before = await top('.thread:has-text("Second")');
  served.write("a.md", served.read("a.md").replace("Filler paragraph 3.", "Filler paragraph 3.\n\nAdded one.\n\nAdded two.\n\nAdded three."));
  await expect(doc(page)).toContainText("Added three.");
  await expect.poll(() => top('.thread:has-text("Second")')).toBeGreaterThan(before + 50);

  // Clicking in commented text selects its thread.
  await cursorAfter(page, "third");
  await expect(page.locator('.thread:has-text("First")')).toHaveClass(/active/);
  await expect(mark(page).first()).toHaveClass(/active/);
});

test("two threads on overlapping text both keep their place", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await comment(page, "third quarter of next year", "Outer");
  await comment(page, "quarter", "Inner");
  const threads = served.waiting();
  expect(threads.map((t) => t.text).sort()).toEqual(["quarter", "third quarter of next year"]);
  served.write("a.md", served.read("a.md").replace("quarter", "fiscal quarter"));
  await expect.poll(() => served.waiting().map((t) => t.text).sort()).toEqual(["quarter", "third fiscal quarter of next year"]);
  await expectFile(served, "a.md", /third fiscal quarter/);
});

test("a comment on text with markup anchors to the text", async ({ page, serve }) => {
  const served = await serve({ "a.md": "Some **bold words** and a [link text](http://x) and `code here`.\n" });
  await open(page, served);
  await comment(page, "bold words", "one");
  await comment(page, "link text", "two");
  await comment(page, "code here", "three");
  expect(served.waiting().map((t) => t.text)).toEqual(["bold words", "link text", "code here"]);
  await expect(mark(page)).toHaveText(["bold words", "link text", "code here"]);
  expect(served.read("a.md"), "commenting changes nothing in the file").toBe("Some **bold words** and a [link text](http://x) and `code here`.\n");
});

test("a thread follows text the agent wrote in place of what it was on", async ({ page, serve }) => {
  const served = await serve({ "a.md": TEXT });
  await open(page, served);
  await comment(page, "third quarter", "Which month?");
  served.write("a.md", TEXT.replace("the third quarter of", "September of"));
  // The highlight may be drawn in pieces while the new text is still marked.
  await expect.poll(async () => (await mark(page).allTextContents()).join("")).toBe("September");
  const [thread] = served.waiting();
  expect(thread).toMatchObject({ text: "September", quote: "third quarter", outdated: false });
});
