import { readdirSync, readFileSync } from "node:fs";
import { cursorAfter, doc, expect, expectFile, open, selectText, test } from "./harness";

const corpusDir = new URL("../../testdata/corpus/", import.meta.url);
const corpus = Object.fromEntries(readdirSync(corpusDir).map((name) => [name, readFileSync(new URL(name, corpusDir), "utf8")]));

test("opening documents and changing nothing never changes a file", async ({ page, serve }) => {
  const served = await serve(corpus);
  for (const name of Object.keys(corpus)) {
    await open(page, served, name);
    await doc(page).click();
    await page.keyboard.press("ArrowDown");
  }
  await page.waitForTimeout(1200);
  for (const [name, content] of Object.entries(corpus)) expect(served.read(name), name).toBe(content);
});

test("an edit reaches the file within a second, with no save", async ({ page, serve }) => {
  const served = await serve({ "a.md": "# Title\n\nSome text here.\n" });
  await open(page, served);
  await cursorAfter(page, "Some");
  await page.keyboard.type(" more");
  const typed = Date.now();
  await expectFile(served, "a.md", "# Title\n\nSome more text here.\n");
  expect(Date.now() - typed).toBeLessThan(1000);
  await expect(page.locator(".status")).toHaveText("Saved");
});

test("an edit in one block leaves every other byte of the file alone", async ({ page, serve }) => {
  for (const [name, edit] of [
    ["wrapped.md", "Short"],
    ["lists.md", "Second"],
    ["quotes.md", "lazy"],
    ["tables.md", "straight"],
    ["html.md", "footnote"],
    ["frontmatter.md", "Body"],
    ["crlf.md", "item"],
    ["no-trailing-newline.md", "trailing"],
  ] as const) {
    const served = await serve({ [name]: corpus[name] });
    await open(page, served, name);
    await cursorAfter(page, edit);
    await page.keyboard.type("EDIT");
    await expect.poll(() => served.read(name), { message: name }).toContain("EDIT");
    const before = corpus[name];
    const after = served.read(name);
    let a = 0;
    while (a < before.length && before[a] === after[a]) a++;
    let z = 0;
    while (z < before.length - a && before[before.length - 1 - z] === after[after.length - 1 - z]) z++;
    // Everything that differs lies inside the block that was edited, which
    // is bounded by blank lines.
    const changed = before.slice(a, before.length - z);
    expect(changed, `${name}: the change stays inside one block`).not.toMatch(/\r?\n[ \t>]*\r?\n/);
    expect(after.slice(a, after.length - z).replace(/\s+/g, " "), name).toContain("EDIT");
    if (name === "crlf.md") expect(after.replace(/\r\n/g, ""), "line endings stay CRLF").not.toContain("\n");
  }
});

test("content the editor does not interpret survives edits elsewhere", async ({ page, serve }) => {
  const served = await serve({ "html.md": corpus["html.md"], "frontmatter.md": corpus["frontmatter.md"] });
  await open(page, served, "html.md");
  await cursorAfter(page, "A paragraph with");
  await page.keyboard.type(" some");
  await expect.poll(() => served.read("html.md")).toContain("A paragraph with some");
  const html = served.read("html.md");
  for (const raw of [
    '<div align="center">\n  <img src="logo.png" alt="logo">\n  text inside html\n  on two lines\n</div>',
    '<span class="x">inline',
    "<!-- a comment\n     over two lines -->",
    "[^1]: The footnote text,\n    wrapped.",
    '[ref]: https://example.com\n  "A title on its own line"',
    "<https://example.com/some/long/path>",
    "reference.[^1]",
  ]) {
    expect(html).toContain(raw);
  }
  await open(page, served, "frontmatter.md");
  await cursorAfter(page, "Body");
  await page.keyboard.type("!");
  await expect.poll(() => served.read("frontmatter.md")).toContain("# Body!");
  expect(served.read("frontmatter.md")).toContain(corpus["frontmatter.md"].split("# Body")[0]);
});

// Each construct is made the way a user makes it, and must land in the file
// as markdown that says the same thing.
const constructs: [string, (page: import("@playwright/test").Page) => Promise<void>, string][] = [
  ["heading by typing #", async (p) => p.keyboard.type("## Section"), "## Section\n"],
  ["bold and italic by typing", async (p) => p.keyboard.type("some **bold** and *italic* text"), "some **bold** and *italic* text\n"],
  ["strikethrough and code by typing", async (p) => p.keyboard.type("~~gone~~ and `code` here"), "~~gone~~ and `code` here\n"],
  ["bold by shortcut", async (p) => {
    await p.keyboard.type("plain ");
    await p.keyboard.press("ControlOrMeta+b");
    await p.keyboard.type("bold");
    await p.keyboard.press("ControlOrMeta+b");
    await p.keyboard.type(" plain");
  }, "plain **bold** plain\n"],
  ["bullet list", async (p) => {
    await p.keyboard.type("- one");
    await p.keyboard.press("Enter");
    await p.keyboard.type("two");
  }, "- one\n- two\n"],
  ["nested list by Tab", async (p) => {
    await p.keyboard.type("- one");
    await p.keyboard.press("Enter");
    await p.keyboard.press("Tab");
    await p.keyboard.type("inner");
  }, "- one\n  - inner\n"],
  ["ordered list", async (p) => {
    await p.keyboard.type("1. first");
    await p.keyboard.press("Enter");
    await p.keyboard.type("second");
  }, "1. first\n2. second\n"],
  ["task list", async (p) => {
    await p.keyboard.type("- [ ] todo");
    await p.keyboard.press("Enter");
    await p.keyboard.type("next");
  }, "- [ ] todo\n- [ ] next\n"],
  ["quote", async (p) => p.keyboard.type("> quoted words"), "> quoted words\n"],
  ["code block by fence", async (p) => {
    await p.keyboard.type("```go");
    await p.keyboard.press("Enter");
    await p.keyboard.type("x := 1");
    await p.keyboard.press("Enter");
    await p.keyboard.type("y := 2");
  }, "```go\nx := 1\ny := 2\n```\n"],
  ["rule", async (p) => {
    await p.keyboard.type("above");
    await p.keyboard.press("Enter");
    await p.keyboard.type("---");
    await p.keyboard.type("below");
  }, "above\n\n---\n\nbelow\n"],
  ["hard break", async (p) => {
    await p.keyboard.type("one");
    await p.keyboard.press("Shift+Enter");
    await p.keyboard.type("two");
  }, "one\\\ntwo\n"],
  ["two paragraphs", async (p) => {
    await p.keyboard.type("first");
    await p.keyboard.press("Enter");
    await p.keyboard.type("second");
  }, "first\n\nsecond\n"],
  ["text that looks like markdown stays text", async (p) => p.keyboard.type("2 * 3 * 4 and a_b_c and [x] <y>"), "2 \\* 3 \\* 4 and a_b_c and \\[x] \\<y>\n"],
  ["link by typing", async (p) => p.keyboard.type("see [the docs](https://example.com/docs) now"), "see [the docs](https://example.com/docs) now\n"],
  ["image by typing", async (p) => p.keyboard.type("a ![small logo](img/logo.png) here"), "a ![small logo](img/logo.png) here\n"],
  ["table from the toolbar", async (p) => {
    await p.locator('[data-cmd="table"]').click();
    await p.keyboard.press("Tab");
    await p.keyboard.press("Tab");
    await p.keyboard.type("x");
    await p.keyboard.press("Tab");
    await p.keyboard.type("y");
    await p.locator('[data-cmd="row"]').click();
  }, "| Column | Column |\n| - | - |\n| x | y |\n| | |\n"],
  ["link from the toolbar", async (p) => {
    await p.keyboard.type("see docs now");
    await selectText(p, "docs");
    p.once("dialog", (d) => void d.accept("https://example.com/docs"));
    await p.locator('[data-cmd="link"]').click();
  }, "see [docs](https://example.com/docs) now\n"],
  ["heading from the toolbar", async (p) => {
    await p.keyboard.type("Title");
    await p.locator('[data-cmd="h1"]').click();
  }, "# Title\n"],
  ["task list from the toolbar, then ticked", async (p) => {
    await p.keyboard.type("do it");
    await p.locator('[data-cmd="task"]').click();
    await doc(p).locator("li.task input").click();
  }, "- [x] do it\n"],
  ["quote from the toolbar", async (p) => {
    await p.keyboard.type("said");
    await p.locator('[data-cmd="quote"]').click();
  }, "> said\n"],
  ["strike from the toolbar", async (p) => {
    await p.keyboard.type("old new");
    await selectText(p, "old");
    await p.locator('[data-cmd="strike"]').click();
  }, "~~old~~ new\n"],
];

for (const [name, make, want] of constructs) {
  test(`create: ${name}`, async ({ page, serve }) => {
    const served = await serve({ "a.md": "" });
    await open(page, served);
    await doc(page).click();
    await make(page);
    await expectFile(served, "a.md", want);
    // The same file opened fresh shows the same thing.
    const shown = await doc(page).innerHTML();
    await page.reload();
    await expect(page.locator(".status")).toHaveText("Saved");
    expect(await doc(page).innerHTML()).toBe(shown);
    expect(served.read("a.md")).toBe(want);
  });
}

test("every construct can be edited in place", async ({ page, serve }) => {
  const src = "# Head\n\nPara with **bold** and [link](http://x).\n\n- item\n- [ ] task\n\n1. num\n\n> quote\n\n```js\ncode\n```\n\n| a | b |\n| - | - |\n| cell | d |\n";
  const served = await serve({ "a.md": src });
  await open(page, served);
  // "lin", not "link": text typed at the very end of a link is not part of it.
  for (const word of ["Head", "bol", "lin", "item", "task", "num", "quote", "code", "cell"]) {
    await cursorAfter(page, word);
    await page.keyboard.type("X");
  }
  await expectFile(
    served,
    "a.md",
    "# HeadX\n\nPara with **bolXd** and [linXk](http://x).\n\n- itemX\n- [ ] taskX\n\n1. numX\n\n> quoteX\n\n```js\ncodeX\n```\n\n| a | b |\n| - | - |\n| cellX | d |\n",
  );
});

test("undo takes back the user's edits and no one else's", async ({ page, serve }) => {
  const served = await serve({ "a.md": "first line\n\nsecond line\n" });
  await open(page, served);
  await cursorAfter(page, "first");
  await page.keyboard.type(" USER");
  await expectFile(served, "a.md", "first USER line\n\nsecond line\n");
  served.write("a.md", "first USER line\n\nsecond AGENT line\n");
  await expect(doc(page)).toContainText("second AGENT line");
  await page.keyboard.press("ControlOrMeta+z");
  await expect(doc(page)).not.toContainText("USER");
  await expect(doc(page)).toContainText("second AGENT line");
  await expectFile(served, "a.md", "first line\n\nsecond AGENT line\n");
});

test("a typed address becomes a link", async ({ page, serve }) => {
  const served = await serve({ "a.md": "" });
  await open(page, served);
  await doc(page).click();
  await page.keyboard.type("see https://example.com/page, or http://x.test/a?b=1 for more");
  await expect(doc(page).locator("a")).toHaveText(["https://example.com/page", "http://x.test/a?b=1"]);
  await expectFile(served, "a.md", "see <https://example.com/page>, or <http://x.test/a?b=1> for more\n");
  const shown = await doc(page).innerHTML();
  await page.reload();
  await expect(page.locator(".status")).toHaveText("Saved");
  expect(await doc(page).innerHTML()).toBe(shown);
});

test("a bare address already in a file shows as a link and is left as written", async ({ page, serve }) => {
  const served = await serve({ "a.md": "Go to https://example.com/page today.\n" });
  await open(page, served);
  await expect(doc(page).locator("a")).toHaveText("https://example.com/page");
  await cursorAfter(page, "today");
  await page.keyboard.type(" please");
  await expectFile(served, "a.md", "Go to https://example.com/page today please.\n");
});

test("fenced code is highlighted", async ({ page, serve }) => {
  const served = await serve({ "a.md": "```js\nconst answer = 42; // a comment\n```\n\n```\nplain\n```\n" });
  await open(page, served);
  const code = doc(page).locator("pre").first();
  await expect(code.locator(".hljs-keyword")).toHaveText("const");
  await expect(code.locator(".hljs-number")).toHaveText("42");
  await expect(code.locator(".hljs-comment")).toHaveText("// a comment");
  await expect(doc(page).locator("pre").nth(1).locator("[class^=hljs]")).toHaveCount(0);
  await cursorAfter(page, "answer");
  await page.keyboard.type("s");
  await expectFile(served, "a.md", "```js\nconst answers = 42; // a comment\n```\n\n```\nplain\n```\n");
  await expect(code.locator(".hljs-keyword")).toHaveText("const");
});

test("pasted markdown text becomes what it says", async ({ page, serve }) => {
  const served = await serve({ "a.md": "Before.\n" });
  await open(page, served);
  await cursorAfter(page, "Before.");
  await page.keyboard.press("Enter");
  const pasted = "## Pasted\n\n- one\n- two with **bold**\n\n| a | b |\n| - | - |\n| 1 | 2 |";
  await page.evaluate((text) => {
    const data = new DataTransfer();
    data.setData("text/plain", text);
    document.querySelector(".document")!.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  }, pasted);
  await expect(doc(page).locator("h2")).toHaveText("Pasted");
  await expect(doc(page).locator("li")).toHaveCount(2);
  await expect(doc(page).locator("table")).toBeVisible();
  await expectFile(served, "a.md", "Before.\n\n" + pasted + "\n");
});
