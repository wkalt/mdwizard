import { cursorAfter, doc, expect, open, test } from "./harness";

test.describe.configure({ mode: "serial" });

/** A document of roughly the given size, made of the usual kinds of block. */
function bigDocument(bytes: number): string {
  const parts: string[] = ["# A large document\n"];
  let size = 0;
  for (let i = 0; size < bytes; i++) {
    const block =
      i % 10 === 0
        ? `## Section ${i / 10}\n`
        : i % 7 === 0
          ? `- item one of block ${i}\n- item two with **bold** text\n  - nested item with \`code\`\n`
          : i % 13 === 0
            ? "```js\nfunction f() {\n  return 42;\n}\n```\n"
            : `Paragraph ${i} has a fair number of words in it, with *emphasis*, a [link](https://example.com/${i}) and some \`inline code\`, so that it is about as long as a real paragraph tends to be in a design document.\n`;
    parts.push(block);
    size += block.length + 1;
  }
  parts.push("The final paragraph marker.\n");
  return parts.join("\n");
}

test("typing in a 500 KB document stays under 50 ms from key to paint", async ({ page, serve }) => {
  test.setTimeout(90_000);
  const text = bigDocument(500_000);
  expect(text.length).toBeGreaterThan(500_000);
  const served = await serve({ "big.md": text });
  await page.goto(served.url);
  await expect(doc(page)).toBeVisible({ timeout: 30_000 });
  await expect(page.locator(".status")).toHaveText("Saved");

  await page.evaluate(() => {
    const w = window as unknown as { latencies: number[] };
    w.latencies = [];
    let pressed = 0;
    document.addEventListener("keydown", () => (pressed = performance.now()), true);
    document.addEventListener(
      "input",
      () => {
        const from = pressed;
        // The frame after the input is the one that shows it; a task
        // queued from its animation callback runs once it is painted.
        requestAnimationFrame(() => {
          const done = new MessageChannel();
          done.port1.onmessage = () => w.latencies.push(performance.now() - from);
          done.port2.postMessage(0);
        });
      },
      true,
    );
  });

  // Type at the start, the middle and the end of the document.
  const numbers = [...text.matchAll(/^Paragraph (\d+) has/gm)].map((m) => m[1]);
  const middle = `Paragraph ${numbers[numbers.length >> 1]} has`;
  for (const where of ["Paragraph 1 has", middle, "The final paragraph"]) {
    await cursorAfter(page, where);
    await page.keyboard.type(" typed words here", { delay: 40 });
  }
  const latencies = await page.evaluate(() => (window as unknown as { latencies: number[] }).latencies);
  latencies.sort((a, b) => a - b);
  const p95 = latencies[Math.floor(latencies.length * 0.95)];
  console.log(`typing latency over ${latencies.length} keys: median ${latencies[latencies.length >> 1].toFixed(1)} ms, p95 ${p95.toFixed(1)} ms, max ${latencies.at(-1)!.toFixed(1)} ms`);
  expect(latencies.length).toBeGreaterThan(45);
  expect(p95).toBeLessThan(50);

  // Booleans, so a failure does not print half a megabyte.
  const onDisk = (s: string) => () => served.read("big.md").includes(s);
  await expect.poll(onDisk("Paragraph 1 has typed words here a fair number")).toBe(true);
  await expect.poll(onDisk("The final paragraph typed words here marker.")).toBe(true);
  await expect(page.locator(".status")).toHaveText("Saved");
});

test("an agent edit to a 500 KB document shows within half a second", async ({ page, serve }) => {
  test.setTimeout(90_000);
  const text = bigDocument(500_000);
  const served = await serve({ "big.md": text });
  await page.goto(served.url);
  await expect(doc(page)).toBeVisible({ timeout: 30_000 });
  await expect(page.locator(".status")).toHaveText("Saved");
  const wrote = Date.now();
  served.write("big.md", text.replace("Paragraph 2 has", "Paragraph 2, edited by the agent, has"));
  await expect(doc(page)).toContainText("Paragraph 2, edited by the agent, has", { timeout: 5000 });
  const took = Date.now() - wrote;
  console.log(`agent edit visible after ${took} ms`);
  expect(took).toBeLessThan(500);
});

test("a directory of 1,000 files starts serving within two seconds", async ({ page, serve }) => {
  const files: Record<string, string> = {};
  for (let i = 0; i < 1000; i++) {
    files[`dir${i % 20}/sub${i % 7}/file${i}.md`] = `# File ${i}\n\nSome text in file ${i}, wrapped\nover two lines.\n\n- a\n- b\n`;
  }
  const started = Date.now();
  const served = await serve(files);
  const cold = Date.now() - started;
  await open(page, served);
  await expect(page.locator(".tree .file")).toHaveCount(1000);

  await served.stop();
  const again = Date.now();
  await served.start();
  const warm = Date.now() - again;
  console.log(`1,000 files: first start ${cold} ms, restart ${warm} ms`);
  expect(cold).toBeLessThan(2000);
  expect(warm).toBeLessThan(2000);
  expect(JSON.parse(served.cli("threads").stdout).threads).toEqual([]);
});
