const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
(async () => {
  const server = spawn(
    "python3",
    [
      "-c",
      `from test_real import fixture
import tempfile,serve,pathlib
from corpus import save
with tempfile.TemporaryDirectory() as t:
 serve.ROOT=pathlib.Path(t)
 q,k=fixture()
 q["items"][2]["image"]="AAAA"*102400
 save(serve.ROOT/"queue.json",q)
 serve.serve("fixture",30,18765)`,
    ],
    { cwd: "evaluation/real", stdio: ["ignore", "pipe", "inherit"] },
  );
  let browser;
  try {
    const url = await new Promise((resolve) =>
      server.stdout.once("data", (b) => resolve(String(b).split("\n")[0])),
    );
    browser = await chromium.launch({
      executablePath: process.env.BROWSER_BIN,
      args: ["--disable-background-networking", "--disable-sync"],
    });
    const p = await browser.newPage();
    p.setDefaultTimeout(4000);
    p.on("pageerror", (e) => console.log(e.message));
    p.on("dialog", (d) => d.accept());
    await p.goto(url);
    await p.waitForSelector("#preview");
    assert.equal(await p.locator("article").count(), 0);
    assert((await p.locator("#preview").innerText()).length >= 9500);
    await p.click("#larger");
    await p.fill("#note", "Sûreté 東京");
    await p.click("#actions button");
    assert.equal(await p.locator("article").count(), 3);
    await p.keyboard.press("1");
    await p.keyboard.press("2");
    await p.keyboard.press("3");
    await p.locator("article").first().getByText("Preferred").click();
    await p.waitForFunction(() =>
      document.querySelector("#status").textContent.startsWith("Saved"),
    );
    await p.reload();
    await p.waitForSelector("article");
    assert.equal(await p.inputValue("#note"), "Sûreté 東京");
    assert.equal(await p.locator("button[aria-pressed=true]").count(), 4);
    await p.locator("select").first().selectOption("5");
    await p.waitForFunction(() =>
      document.querySelector("#status").textContent.startsWith("Saved"),
    );
    await p.reload();
    await p.waitForSelector("article");
    assert.equal(await p.locator("select").first().inputValue(), "5");
    assert.equal(await p.locator("button[aria-pressed=true]").count(), 2);
    await p.click("#next");
    await p.waitForSelector("text=No readable preview available.");
    await p.click("#skip");
    await p.waitForSelector("#photo");
    await p.click("#back");
    await p.getByText("Further inspection", { exact: true }).click();
    await p.click("#next");
    await p.getByText("Unidentifiable", { exact: true }).click();
    await p.click("#finish");
    await p.waitForFunction(() =>
      document.querySelector("#status").textContent.includes("exported"),
    );
    await p.reload();
    await p.waitForSelector("text=Review finalized");
    console.log("Browser smoke passed");
  } finally {
    if (browser) await browser.close();
    server.kill();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
