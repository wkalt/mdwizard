import { comment, cursorAfter, doc, expect, expectFile, open, test } from "./harness";

const HOSTILE = [
  "# Hostile <script>window.pwned = 1</script>",
  "",
  "<script>window.pwned = 2</script>",
  "",
  '<img src="x" onerror="window.pwned = 3">',
  "",
  'Inline <img src=x onerror="window.pwned = 4"> and <svg onload="window.pwned = 5"></svg> and <a href="javascript:window.pwned = 6">raw link</a>.',
  "",
  "[js link](javascript:window.pwned=7) and [data link](data:text/html,<script>window.pwned=8</script>) and [vb](vbscript:x)",
  "",
  "![js image](javascript:window.pwned=9) ![evil svg](evil.svg)",
  "",
  '<iframe src="javascript:window.pwned = 10"></iframe>',
  "",
  "<style>.document { display: none }</style>",
  "",
  "Plain end.",
  "",
].join("\n");

test("markdown content cannot run script", async ({ page, serve }) => {
  const dialogs: string[] = [];
  page.on("dialog", (d) => {
    dialogs.push(d.message());
    void d.dismiss();
  });
  const served = await serve({
    "a.md": HOSTILE,
    "evil.svg": '<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script></svg>',
    '<img src=x onerror="window.pwned=11">.md': "# Named to be parsed as HTML\n",
  });
  await open(page, served, "a.md");
  await expect(doc(page)).toContainText("Plain end.");
  await expect(doc(page)).toBeVisible();

  // Raw HTML is shown as its source, never built into elements.
  await expect(doc(page).locator("script, iframe, style, svg, [onerror], [onload]")).toHaveCount(0);
  await expect(doc(page).locator(".raw-block").first()).toContainText("<script>window.pwned = 2</script>");
  expect(await doc(page).locator("a").evaluateAll((links) => links.map((a) => a.getAttribute("href")))).toEqual(["#", "#", "#"]);
  expect(await doc(page).locator("img[src]").evaluateAll((imgs) => imgs.map((i) => i.getAttribute("src")))).toEqual(["/files/evil.svg"]);

  // Following the links does nothing either.
  for (const text of ["js link", "data link", "vb"]) await doc(page).getByText(text).click({ modifiers: ["ControlOrMeta"] });
  await expect(page.locator(".tree")).toContainText('<img src=x onerror="window.pwned=11">.md');
  await expect(page.locator(".tree img")).toHaveCount(0);

  // Comment text is text.
  await comment(page, "Plain end", '<img src=x onerror="window.pwned = 12"><b>bold?</b>');
  await expect(page.locator(".thread .body")).toHaveText('<img src=x onerror="window.pwned = 12"><b>bold?</b>');
  await expect(page.locator(".thread img, .thread b")).toHaveCount(0);
  expect(served.cli("reply", "1", "<script>window.pwned = 13</script>").code).toBe(0);
  await expect(page.locator(".thread .message.agent .body")).toHaveText("<script>window.pwned = 13</script>");

  // Pasted HTML goes through the same schema.
  await cursorAfter(page, "Plain end");
  await page.evaluate(() => {
    const data = new DataTransfer();
    data.setData("text/html", '<p>pasted <b onclick="window.pwned = 14">bold</b><script>window.pwned = 15</script><img src=x onerror="window.pwned = 16"></p>');
    document.querySelector(".document")!.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  });
  await expect(doc(page)).toContainText("pasted bold");
  await expect(doc(page).locator("[onclick], script")).toHaveCount(0);

  await page.waitForTimeout(300);
  expect(await page.evaluate(() => (window as unknown as { pwned?: number }).pwned)).toBeUndefined();
  expect(dialogs).toEqual([]);
  await expectFile(served, "a.md", /<script>window\.pwned = 2<\/script>/);
});

test("an svg opened directly is sandboxed", async ({ page, serve }) => {
  const dialogs: string[] = [];
  page.on("dialog", (d) => {
    dialogs.push(d.message());
    void d.dismiss();
  });
  const served = await serve({ "a.md": "x\n", "evil.svg": '<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script></svg>' });
  await open(page, served);
  await page.goto(new URL("/files/evil.svg", page.url()).href);
  await page.waitForTimeout(300);
  expect(dialogs).toEqual([]);
});

test("the page talks to no other host", async ({ page, serve }) => {
  const hosts = new Set<string>();
  page.on("request", (r) => hosts.add(new URL(r.url()).host || r.url().split(":")[0]));
  page.on("websocket", (ws) => hosts.add(new URL(ws.url()).host));
  const served = await serve({
    "a.md": "# Doc\n\n![remote](https://example.com/pixel.png)\n\n<img src=\"https://example.com/raw.png\">\n\n[link](https://example.com)\n\n```js\nfetch('https://example.com')\n```\n",
  });
  await open(page, served);
  await cursorAfter(page, "Doc");
  await page.keyboard.type(" edited");
  await expectFile(served, "a.md", /# Doc edited/);
  await page.locator('[data-action="history"]').click();
  await expect(page.locator(".versions .version")).toHaveCount(2);
  const own = new URL(served.url).host;
  expect([...hosts].filter((h) => h !== own && h !== "data")).toEqual([]);
});
