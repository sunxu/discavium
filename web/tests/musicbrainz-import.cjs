// 真实 Chromium + 嵌入前端 + Go 测试专用来源/真实 Store；不访问公网。
const assert = require("node:assert/strict");
const { chromium } = require("playwright");
const origin = process.argv[2];
const id = "11111111-1111-4111-8111-111111111111";
function card(page, name) { return page.getByRole("heading", { name, exact: true }).locator(".."); }
function button(scope, name) { return scope.getByRole("button", { name, exact: true }); }
async function run() {
  const browser = await chromium.launch({ headless: true });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(15000);
    const errors = [];
    page.on("pageerror", error => errors.push(String(error)));
    let external = 0;
    await page.route("**/*", route => {
      if (new URL(route.request().url()).origin !== origin) { external++; return route.abort(); }
      return route.continue();
    });
    async function get(path) {
      const res = await page.request.get(origin + "/api" + path);
      assert.equal(res.status(), 200, path);
      return res.json();
    }
    await page.goto(origin);
    await button(page, "发行版").click();
    const mb = card(page, "MusicBrainz 外部文字查询");
    await mb.getByText(/当前：已禁用/).waitFor();
    await mb.getByLabel("应用公开联系 HTTPS 地址").fill("https://example.org/contact");
    page.once("dialog", dialog => dialog.accept());
    await button(mb, "明确启用本次会话").click();
    await mb.getByText(/当前：已启用/).waitFor();
    await mb.getByLabel("外部专辑标题").fill("Browser External Fixture");
    await button(mb, "搜索 MusicBrainz").click();
    await button(mb, "查看外部详情 " + id).click();
    await mb.getByText("外部发行详情：Browser External Fixture", { exact: true }).waitFor();
    await button(mb, "预览新发行资料导入").click();
    await mb.getByRole("heading", { name: "待审核的新发行资料", exact: true }).waitFor();
    assert.equal((await get("/releases")).length, 0);
    page.once("dialog", dialog => dialog.dismiss());
    await button(mb, "确认导入新发行版").click();
    assert.equal((await get("/releases")).length, 0);
    let payload, receipt;
    await page.route("**/api/musicbrainz/import-confirm", async route => {
      payload = route.request().postDataJSON();
      const response = await route.fetch();
      assert.equal(response.status(), 200);
      receipt = await response.json();
      await route.abort();
    }, { times: 1 });
    page.once("dialog", dialog => dialog.accept());
    await button(mb, "确认导入新发行版").click();
    await mb.getByRole("alert").waitFor();
    assert.ok(receipt);
    assert.deepEqual(Object.keys(payload).sort(), ["evidence_key", "release_mbid", "request_key"]);
    assert.equal((await get("/releases")).length, 1);
    const disable = await page.request.post(origin + "/api/musicbrainz/disable", { headers: { "X-Discavium-Write": "1" }, data: {} });
    assert.equal(disable.status(), 200);
    await page.reload();
    await button(page, "发行版").click();
    await mb.getByText(/当前：已禁用/).waitFor();
    const retry = page.waitForRequest(req => req.url().endsWith("/musicbrainz/import-confirm") && req.method() === "POST");
    await button(mb, "重试同一导入请求").click();
    assert.deepEqual((await retry).postDataJSON(), payload);
    await mb.getByRole("status").filter({ hasText: /已导入发行版/ }).waitFor();
    assert.equal((await get("/releases")).length, 1);
    assert.deepEqual(await get("/releases/" + receipt.release.id + "/musicbrainz-import"), receipt);
    assert.deepEqual(await get("/releases/" + receipt.release.id + "/archive-links"), []);
    assert.deepEqual(await get("/release-tracks/" + receipt.discs[0].tracks[0].id + "/asset-links"), []);
    const history = card(page, "MusicBrainz 导入凭据");
    await button(history, "查看导入时证据").click();
    await history.getByText(/历史来源 musicbrainz/).waitFor();
    assert.equal(await page.evaluate(() => sessionStorage.getItem("discavium:musicbrainz-import")), null);
    // 已确认同一发行身份，先通过真实接口建立人工值，再明确选择外部标题。
    const localPath = "/releases/" + receipt.release.id;
    const headers = { "X-Discavium-Write": "1" };
    async function editTitle(title, label) {
      const current = await get(localPath);
      const result = await page.request.put(origin + "/api" + localPath, { headers, data: { title, label, group_id: current.group_id, edition: current.edition, release_date: current.release_date, catalog_number: current.catalog_number } });
      assert.equal(result.status(), 204);
    }
    await editTitle("Manually revised title", "Manual label");
    await mb.getByLabel("应用公开联系 HTTPS 地址").fill("https://example.org/contact");
    page.once("dialog", dialog => dialog.accept());
    await button(mb, "明确启用本次会话").click();
    await mb.getByText(/当前：已启用/).waitFor();
    await button(history, "查询并比较外部字段").click();
    const titleChoice = history.getByRole("checkbox", { name: "采用外部标题", exact: true });
    await titleChoice.waitFor();
    assert.equal(await titleChoice.isChecked(), false);
    assert.equal(await history.getByRole("checkbox", { name: "采用外部厂牌", exact: true }).isDisabled(), true);
    assert.equal(await button(history, "确认采用所选外部字段").isDisabled(), true);
    await titleChoice.check();
    page.once("dialog", dialog => dialog.dismiss());
    await button(history, "确认采用所选外部字段").click();
    assert.equal((await get(localPath)).title, "Manually revised title");
    let fieldPayload, fieldReceipt;
    await page.route("**/api/musicbrainz/field-confirm", async route => {
      fieldPayload = route.request().postDataJSON();
      const response = await route.fetch();
      assert.equal(response.status(), 200);
      fieldReceipt = await response.json();
      await route.abort();
    }, { times: 1 });
    page.once("dialog", dialog => dialog.accept());
    await button(history, "确认采用所选外部字段").click();
    await history.getByRole("alert").waitFor();
    assert.ok(fieldReceipt);
    assert.deepEqual(fieldPayload.fields, ["title"]);
    assert.equal((await get(localPath)).title, "Browser External Fixture");
    assert.equal((await get(localPath)).label, "Manual label");
    assert.equal((await page.request.post(origin + "/api/musicbrainz/disable", { headers, data: {} })).status(), 200);
    await editTitle("Later manual title", "Manual label");
    await page.reload();
    await button(page, "发行版").click();
    await button(page, "Later manual title").click();
    await button(history, "查看导入时证据").click();
    const fieldRetry = page.waitForRequest(req => req.url().endsWith("/musicbrainz/field-confirm") && req.method() === "POST");
    await button(history, "重试同一字段采用请求").click();
    assert.deepEqual((await fieldRetry).postDataJSON(), fieldPayload);
    await history.getByText("已确认采用 1 项外部字段", { exact: true }).waitFor();
    assert.equal((await get(localPath)).title, "Later manual title");
    assert.equal((await get(localPath)).label, "Manual label");
    assert.deepEqual(await get(localPath + "/musicbrainz-fields/" + fieldPayload.request_key), fieldReceipt);
    const restore = await page.request.post(origin + "/api" + localPath + "/metadata/restore", { headers, data: { history_id: fieldReceipt.adopted[0].value_history_id, side: "value" } });
    assert.equal(restore.status(), 204);
    assert.equal((await get(localPath)).title, "Browser External Fixture");
    const effective = await get(localPath + "/metadata/effective");
    assert.ok(effective.fields.some(v => v.origin === "musicbrainz" && v.musicbrainz_request_key === fieldPayload.request_key));
    const sources = await get(localPath + "/metadata/sources");
    assert.ok(sources.some(v => v.field === "title" && v.musicbrainz_request_key === fieldPayload.request_key));
    const meta = card(page, "发行版元数据");
    await button(meta, "展开发行版元数据").click();
    const currentSource = meta.getByRole("heading", { name: "当前字段来源", exact: true }).locator("..");
    await button(currentSource, "查看字段采用凭据").click();
    await currentSource.getByText(/历史来源 MusicBrainz/).waitFor();
    assert.equal(await page.evaluate(key => sessionStorage.getItem(key), "discavium:musicbrainz-fields:" + receipt.release.id), null);
    console.log("N03_FIELD_BROWSER_PASS explicit_fields=true default_unselected=true cancel_no_write=true unselected_protected=true lost_ack_replay=true disabled_replay=true manual_protected=true provenance_restored=true history_visible=true no_network=true");
    assert.equal(external, 0);
    assert.deepEqual(errors, []);
    console.log("N03_POSITIVE_IMPORT_BROWSER_PASS explicit_confirmation=true read_only_preview=true lost_ack_replay=true disabled_replay=true one_release=true history=true unauthorized_links=0 no_network=true");
  } finally { await browser.close(); }
}
run().catch(e => { console.error(e); process.exitCode = 1; });
