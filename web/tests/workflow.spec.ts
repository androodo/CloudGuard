import { test, expect } from "@playwright/test";
test("event to approved, verified correction and dead letter", async ({
  page,
  request,
}) => {
  const headers = { Authorization: "Bearer demo-reviewer" };
  const errors: string[] = [];
  page.on("pageerror", (err) => errors.push(err.message));
  await page.goto("/");
  await expect(page.getByText(/No matching/)).toBeVisible();
  for (const role of ["demo-reviewer", "demo-west"]) {
    expect(
      (
        await request.post("/api/seed", {
          headers: { Authorization: "Bearer " + role },
        })
      ).status(),
    ).toBe(202);
  }
  const findings = page.locator("button.row");
  await expect(findings).toHaveCount(6);
  await expect(page.getByText("1 duplicate · 1 dead-lettered")).toBeVisible();
  await page.screenshot({ path: "work/overview.png", fullPage: true });
  await page.getByLabel("Severity").selectOption("CRITICAL");
  await expect(findings).toHaveCount(2);
  await page.getByLabel("Account").selectOption("west");
  await expect(findings).toHaveCount(2);
  await expect(page.getByText("stream-archive-222222222222")).toBeVisible();
  await page.getByLabel("Demo identity").selectOption("viewer");
  await page.getByLabel("Search resources").fill("stream-archive");
  await expect(findings).toHaveCount(1);
  await findings.first().click();
  await expect(page.getByText(/Read-only identity/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Review plan" })).toHaveCount(
    0,
  );
  await page.getByLabel("Close").click();
  await page.getByLabel("Demo identity").selectOption("reviewer");
  const s3 = page.getByRole("button", {
    name: /Public access protection disabled/,
  });
  await s3.click();
  await page.getByRole("button", { name: "Review plan" }).click();
  await expect(page.getByText("Approve correction")).toBeVisible();
  const f = (
    await (
      await request.get("/api/findings?resource=stream-archive", { headers })
    ).json()
  ).items[0];
  const path = "/api/findings/" + f.ID;
  expect(
    (
      await request.post(path + "/approve", {
        headers: { Authorization: "Bearer demo-viewer" },
        data: { digest: f.Plan.Digest },
      })
    ).status(),
  ).toBe(403);
  await page.getByRole("button", { name: "Approve correction" }).click();
  await expect(page.getByText("Correction verified")).toBeVisible();
  await expect(page.locator("dd").last()).toHaveText("pass");
  await expect(page.locator("li")).toHaveCount(6);
  await expect(page.getByText("Applied synthetic correction")).toHaveCount(1);
  await page.screenshot({ path: "work/closed.png" });
  await page.keyboard.press("Escape");
  await expect(s3).toContainText("Resolved");
  await page.getByRole("button", { name: "Event processing" }).click();
  await expect(
    page.locator(".metric").filter({ hasText: "Retry attempts" }),
  ).toContainText("2");
  await expect(
    page.locator(".metric").filter({ hasText: "Dead letters" }),
  ).toContainText("1");
  await page.getByRole("button", { name: "Policies" }).click();
  await expect(page.locator(".catalog article")).toHaveCount(6);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Overview" }).click();
  await expect(findings).toHaveCount(6);
  await page.screenshot({ path: "work/mobile.png", fullPage: true });
  expect(
    await page.evaluate(() => document.body.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.getByRole("button", { name: /Security owner missing/ }).click();
  await page.getByRole("button", { name: "Review plan" }).click();
  await page.getByRole("button", { name: "Reject", exact: true }).click();
  await expect(page.getByText("Reviewer declined plan")).toBeVisible();
  await page.getByRole("button", { name: "Reopen finding" }).click();
  await expect(page.getByText("Reopened after inspection")).toBeVisible();
  expect(errors).toEqual([]);
});
