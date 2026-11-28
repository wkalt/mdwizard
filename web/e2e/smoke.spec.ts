import { doc, expect, open, test } from "./harness";

test("the app loads and shows a document", async ({ page, serve }) => {
  const errors: string[] = [];
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(String(e)));
  const served = await serve({
    "README.md": "# Hello\n\nA paragraph with **bold**, *emphasis* and `code`.\n\n- one\n- two\n  - nested\n- [ ] task\n- [x] done\n\n> quote\n\n```go\nfunc main() {}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<div>raw</div>\n",
    "docs/guide.md": "# Guide\n\nSee the [readme](../README.md).\n",
  });
  await open(page, served);
  await expect(doc(page).locator("h1")).toHaveText("Hello");
  await expect(page.locator(".tree .file")).toHaveCount(2);
  await page.screenshot({ path: "test-results/smoke.png" });
  expect(errors).toEqual([]);
});
