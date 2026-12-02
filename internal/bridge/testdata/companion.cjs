// Optional real-browser leg of TestDaemonControlAndTransfer.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
(async () => {
  const browser = await chromium.launch({
    headless: true,
    executablePath: process.env.LANBRIDGE_CHROMIUM || undefined,
    args: ["--no-proxy-server"],
  });
  try {
    const page = await browser.newPage({
      viewport: { width: 390, height: 844 },
      isMobile: true,
      hasTouch: true,
    });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(process.env.LANBRIDGE_TEST_INVITE);
    await page.getByText("Live", { exact: true }).waitFor();
    await page.waitForFunction(
      () => document.querySelector("textarea").value === "test-snippet",
    );
    assert.equal(new URL(page.url()).pathname, "/");
    await page.getByRole("combobox").selectOption("pair");
    await page.getByRole("dialog").waitFor();
    await page.getByRole("button", { name: "Cancel" }).click();
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    const downloadPromise = page.waitForEvent("download");
    await page.getByRole("link", { name: "Download" }).first().click();
    assert.equal((await downloadPromise).suggestedFilename(), "folder.zip");
    await page.getByRole("textbox").fill("phone to desktop");
    await page.getByRole("button", { name: "Send to desktop" }).click();
    await page.getByText("Sent to desktop", { exact: true }).waitFor();
    await page.locator("#drop").evaluate((drop) => {
      const dt = new DataTransfer();
      for (const name of ["one.txt", "two.txt"])
        dt.items.add(new File([name], name));
      drop.dispatchEvent(
        new DragEvent("drop", { bubbles: true, dataTransfer: dt }),
      );
    });
    for (const name of ["one.txt", "two.txt"])
      await page.locator("#recent").getByText(name, { exact: true }).waitFor();
    await page.emulateMedia({ colorScheme: "dark" });
    await page.reload();
    await page.getByText("Live", { exact: true }).waitFor();
    await page.waitForFunction(
      () => document.querySelector("textarea").value === "phone to desktop",
    );
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(
    String(e.stack || e).replace(/([?&]t=)[a-f0-9]{64}/g, "$1[redacted]"),
  );
  process.exitCode = 1;
});
