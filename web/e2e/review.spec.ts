import { comment, cursorAfter, doc, expect, expectFile, open, test } from "./harness";

const PLAN = "# Plan\n\nThe launch is planned for the\nthird quarter of next year.\n\nBudget is two million.\n";

test("the review loop: comment, agent edits, resolve, see what changed", async ({ page, serve }) => {
  const served = await serve({ "notes/plan.md": PLAN });
  await open(page, served, "notes/plan.md");

  await comment(page, "third quarter", "Which month?");
  await expect(doc(page).locator(".thread-mark")).toHaveText("third quarter");
  await expect(page.locator(".tree .count")).toHaveText("1");

  const [thread] = served.waiting();
  expect(thread.file).toBe("notes/plan.md");
  expect(thread.text).toBe("third quarter");
  expect([thread.start_line, thread.end_line]).toEqual([4, 4]);
  expect(served.read("notes/plan.md").split("\n")[thread.start_line - 1]).toContain("third quarter");
  expect(thread.messages).toMatchObject([{ author: "user", body: "Which month?" }]);

  // The agent edits the file with its own tools; the page updates by itself.
  served.write("notes/plan.md", PLAN.replace("third quarter", "month of September"));
  await expect(doc(page)).toContainText("planned for the month of September of next year");

  const resolved = served.cli("resolve", String(thread.id), "Changed it to September.");
  expect(resolved.code, resolved.stderr).toBe(0);
  await expect(doc(page).locator(".thread-mark")).toHaveCount(0);
  await expect(page.locator(".tree .count")).toHaveCount(0);

  await page.locator('[data-action="toggle-resolved"]').click();
  const card = page.locator('.thread[data-status="resolved"]');
  await expect(card).toContainText("Changed it to September.");
  await card.locator('[data-action="changes"]').click();
  await expect(card.locator(".diff del")).toHaveText("third quarter");
  await expect(card.locator(".diff ins")).toHaveText("month of September");
});

test("the agent asks a question, the user answers, the agent is called back", async ({ page, serve }) => {
  const served = await serve({ "plan.md": PLAN });
  await open(page, served);
  await comment(page, "two million", "Is that right?");

  const [thread] = served.waiting();
  expect(served.cli("reply", String(thread.id), "In which currency?").code).toBe(0);

  const card = page.locator(".thread");
  await expect(card.locator(".message.agent .body")).toHaveText("In which currency?");
  await expect(card.locator(".hint")).toHaveText("Waiting for your answer");
  expect(served.cli("wait", "--timeout", "300ms").code, "not handed back until the user answers").toBe(2);

  await card.locator("textarea").fill("Dollars.");
  await card.locator('[data-action="reply"]').click();
  await expect(card.locator(".message")).toHaveCount(3);

  const [again] = served.waiting();
  expect(again.id).toBe(thread.id);
  expect(again.messages.map((m) => m.body)).toEqual(["Is that right?", "In which currency?", "Dollars."]);
});

test("thread actions from the browser reach the agent, and back", async ({ page, serve }) => {
  const served = await serve({ "plan.md": PLAN });
  await open(page, served);
  await comment(page, "Budget", "Check this");
  const card = page.locator(".thread");

  await card.locator('[data-action="resolve"]').click();
  await expect(page.locator('[data-action="toggle-resolved"]')).toContainText("resolved (1)");
  expect(JSON.parse(served.cli("threads", "--all").stdout).threads[0].status).toBe("resolved");
  expect(served.cli("wait", "--timeout", "300ms").code).toBe(2);

  await page.locator('[data-action="toggle-resolved"]').click();
  await page.locator('[data-action="reopen"]').click();
  await expect(doc(page).locator(".thread-mark")).toHaveText("Budget");
  await page.locator(".thread textarea").fill("Still wrong");
  await page.locator('.thread [data-action="reply"]').click();
  const [reopened] = served.waiting();
  expect(reopened.status).toBe("open");
  expect(reopened.messages.at(-1)!.body).toBe("Still wrong");
});

test("the line numbers the agent gets are true of the file as the user types", async ({ page, serve }) => {
  const served = await serve({ "plan.md": PLAN });
  await open(page, served);
  await comment(page, "two million", "Sure?");
  await cursorAfter(page, "Plan");
  await page.keyboard.press("Enter");
  await page.keyboard.type("An introduction that the user has just typed in above everything else.");

  const [thread] = served.waiting();
  const lines = served.read("plan.md").split("\n");
  expect(lines[thread.start_line - 1]).toContain("two million");
  expect(thread.start_line).toBe(8);
  await expectFile(served, "plan.md", /^# Plan\n\nAn introduction that the user has just typed in above everything else\.\n\nThe launch/);
});
