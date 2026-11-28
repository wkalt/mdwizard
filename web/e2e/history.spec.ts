import { cursorAfter, doc, expect, expectFile, open, test } from "./harness";

const versions = (page: import("@playwright/test").Page) => page.locator(".versions .version");

test("history lists versions by author and coalesces a burst of typing", async ({ page, serve }) => {
  const served = await serve({ "a.md": "One two three.\n" });
  await open(page, served);
  await cursorAfter(page, "two");
  await page.keyboard.type(" and a half, typed one key at a time", { delay: 20 });
  await expectFile(served, "a.md", "One two and a half, typed one key at a time three.\n");
  served.write("a.md", "One two and a half, typed one key at a time three. Four.\n");
  await expect(doc(page)).toContainText("Four.");

  await page.locator('[data-action="history"]').click();
  await expect(versions(page)).toHaveCount(3);
  await expect(versions(page).locator(".author")).toHaveText(["Agent", "You", "Agent"]);
});

test("any two versions can be compared, and re-wrapping is not a change", async ({ page, serve }) => {
  const served = await serve({ "a.md": "Alpha beta gamma delta.\n" });
  await open(page, served);
  served.write("a.md", "Alpha beta\ngamma delta.\n");
  await page.waitForTimeout(300);
  served.write("a.md", "Alpha beta\ngamma delta epsilon.\n");
  await expect(doc(page)).toContainText("epsilon");
  await cursorAfter(page, "Alpha");
  await page.keyboard.type(" one");
  await expectFile(served, "a.md", /Alpha one beta/);

  await page.locator('[data-action="history"]').click();
  await expect(versions(page), "the re-wrap alone made no version").toHaveCount(3);
  const view = page.locator(".version-view");

  // The newest version against the one before it.
  await expect(view.locator(".diff ins")).toHaveText("one ");
  await expect(view.locator(".diff del")).toHaveCount(0);

  // The middle version: only the added word, though its lines also moved.
  await versions(page).nth(1).click();
  await expect(view.locator(".diff ins")).toHaveText(" epsilon");
  await expect(view.locator(".diff del")).toHaveCount(0);

  // The newest against the first, chosen by hand.
  await versions(page).nth(0).click();
  await view.locator("select").selectOption({ index: 1 });
  await expect(view.locator(".diff ins")).toHaveText(["one ", " epsilon"]);

  await versions(page).nth(2).click();
  await expect(view).toContainText("first version");
});

test("restoring a version brings back its exact bytes and keeps all history", async ({ page, serve }) => {
  const original = "# Title\n\nThe first version of\nthis text, wrapped\nnarrowly.\n";
  const served = await serve({ "a.md": original });
  await open(page, served);
  await cursorAfter(page, "first");
  await page.keyboard.type(" and best");
  await expectFile(served, "a.md", /first and best version/);
  const edited = served.read("a.md");
  served.write("a.md", "# Title\n\nThe agent replaced everything.\n");
  await expect(doc(page)).toContainText("agent replaced");

  await page.locator('[data-action="history"]').click();
  await expect(versions(page)).toHaveCount(3);
  await versions(page).nth(2).click();
  await page.locator('[data-action="restore"]').click();

  await expectFile(served, "a.md", original);
  await expect(versions(page)).toHaveCount(4);
  await expect(versions(page).locator(".author")).toHaveText(["You", "Agent", "You", "Agent"]);
  await page.locator('[data-action="close-history"]').click();
  await expect(doc(page)).toContainText("The first version of this text, wrapped narrowly.");

  // Nothing was deleted: the states in between can still be restored.
  await page.locator('[data-action="history"]').click();
  await versions(page).nth(2).click();
  await page.locator('[data-action="restore"]').click();
  await expectFile(served, "a.md", edited);
  await expect(versions(page)).toHaveCount(5);
});
