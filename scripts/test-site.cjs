const { chromium } = require("playwright");
const assert = require("node:assert/strict");
async function run() {
  const url = process.argv[2];
  const server = url
    ? null
    : await (
        await import("vite")
      ).preview({
        build: { outDir: "work/site" },
        preview: { host: "127.0.0.1", port: 18927, strictPort: true },
      });
  const b = await chromium.launch({
    channel: process.platform === "win32" ? "chrome" : undefined,
  });
  try {
    const p = await b.newPage({ viewport: { width: 1440, height: 1000 } });
    p.setDefaultTimeout(15000);
    p.on("pageerror", console.error);
    await p.goto(url || "http://127.0.0.1:18927/");
    await p.getByText("1 duplicate · 1 dead-lettered").waitFor();
    assert.equal(await p.locator("button.row").count(), 6);
    await p.getByText("Open S3 finding").click();
    await p.getByText("Review plan", { exact: true }).click();
    await p.getByText("Approve correction").click();
    await p.getByText("Correction verified").waitFor();
    assert.equal(await p.locator("li").count(), 6);
    await p.keyboard.press("Escape");
    await p.getByText("Reset demo").click();
    await p.getByText("1 duplicate · 1 dead-lettered").waitFor();
    await p.getByText("Open S3 finding").click();
    await p.getByText("Review plan", { exact: true }).waitFor();
    console.log(
      "Verified seed, review, approval, verification, six audit records and reset",
      p.url(),
    );
  } finally {
    await b.close();
    await server?.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
