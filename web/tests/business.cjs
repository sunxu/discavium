// 有限第二阶段真实浏览器回归；只使用临时管理目录及独立编码的合成 FLAC。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { createHash } = require("node:crypto");
const { execFileSync, spawn } = require("node:child_process");
const { chromium } = require("playwright");

const binary = path.resolve(process.argv[2]);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "discavium-browser-"));
const root = path.join(tmp, "original");
const data = path.join(tmp, "data");
fs.mkdirSync(root);
fs.mkdirSync(data);
let server, browser, origin;
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

function cli(...args) {
  return execFileSync(binary, ["-data-dir", data, ...args], { encoding: "utf8" });
}
function fixture(name, tags, phase, picture) {
  // 使用标准 WAV 输入和独立 flac 命令，不使用伪造压缩帧。
  const frames = 4410;
  const wave = Buffer.alloc(44 + frames * 4);
  wave.write("RIFF", 0); wave.writeUInt32LE(wave.length - 8, 4);
  wave.write("WAVEfmt ", 8); wave.writeUInt32LE(16, 16);
  wave.writeUInt16LE(1, 20); wave.writeUInt16LE(2, 22);
  wave.writeUInt32LE(44100, 24); wave.writeUInt32LE(176400, 28);
  wave.writeUInt16LE(4, 32); wave.writeUInt16LE(16, 34);
  wave.write("data", 36); wave.writeUInt32LE(frames * 4, 40);
  for (let i = 0; i < frames; i++) {
    const value = Math.round(2000 * Math.sin((i + phase) / 13));
    wave.writeInt16LE(value, 44 + i * 4);
    wave.writeInt16LE(-value, 46 + i * 4);
  }
  const wav = path.join(tmp, name + ".wav");
  fs.writeFileSync(wav, wave);
  execFileSync("flac", ["--silent", ...(picture ? ["--picture=" + picture] : []), ...tags.flatMap(tag => ["-T", tag]), "-o", path.join(root, name + ".flac"), wav]);
}
function snapshot() {
  return fs.readdirSync(root).sort().map(name => {
    const file = path.join(root, name);
    return [name, fs.statSync(file).size, createHash("sha256").update(fs.readFileSync(file)).digest("hex")];
  });
}
async function api(url) {
  const response = await fetch(origin + "/api" + url, { signal: AbortSignal.timeout(3000) });
  assert.equal(response.status, 200, url);
  return response.json();
}
async function eventually(action, description) {
  let last;
  for (let i = 0; i < 80; i++) {
    try { const result = await action(); if (result) return result; } catch (error) { last = error; }
    await sleep(150);
  }
  throw new Error("未达到验收条件：" + description, { cause: last });
}
async function start() {
  const port = await new Promise((resolve, reject) => {
    const listener = net.createServer();
    listener.once("error", reject);
    listener.listen(0, "127.0.0.1", () => {
      const value = listener.address().port;
      listener.close(() => resolve(value));
    });
  });
  origin = "http://127.0.0.1:" + port;
  server = spawn(binary, ["-data-dir", data, "-port", String(port)], { stdio: ["ignore", "ignore", "inherit"] });
  await eventually(async () => (await api("/health")).status === "ok", "管理服务启动");
}
async function stop() {
  if (!server) return;
  const child = server;
  server = undefined;
  if (child.exitCode !== null || child.signalCode !== null) return;
  const exited = new Promise(resolve => child.once("exit", resolve));
  child.kill("SIGINT");
  await Promise.race([exited, sleep(5000)]);
  if (child.exitCode === null && child.signalCode === null) {
    child.kill("SIGKILL");
    await exited;
  }
}
function card(page, title) {
  return page.getByRole("heading", { name: title, exact: true }).locator("..");
}
function button(scope, name) {
  return scope.getByRole("button", { name, exact: true });
}

async function run() {
  const originalPNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAIAAAASFvFNAAAAFUlEQVR4nGM8IWfDwMDAwMDAxAADABUsASY0+3CFAAAAAElFTkSuQmCC", "base64");
  const localPNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAIAAAASFvFNAAAAFUlEQVR4nGPksjnBwMDAwMDAxAADABJ6ARJzpwwxAAAAAElFTkSuQmCC", "base64");
  const picture = path.join(root, "cover.png");
  fs.writeFileSync(picture, originalPNG);
  fixture("01", ["ALBUM=Fixture A", "ALBUMARTIST=Fixture Artist", "ARTIST=Fixture Artist", "TITLE=Track One", "DISCNUMBER=1/2", "TRACKNUMBER=01/1", "DATE=2021-03", "LABEL=Fixture Label", "CATALOGNUMBER=F001", "GENRE=Folk", "GENRE=Rock", "COMPOSER=Composer One", "COMMENT=Original Note", "CUSTOM=001"], 0, picture);
  fixture("02", ["ALBUM=Fixture B", "ALBUMARTIST=Fixture Artist", "ARTIST=Fixture Artist", "TITLE=Track Two", "DISCNUMBER=2/2", "TRACKNUMBER=A1"], 17);
  const before = snapshot();
  // 用同一独立编码 fixture 验证 Owner 本机验收入口，不读取用户文件。
  execFileSync("go", ["test", "-mod=readonly", "-count=1", "-v", "./internal/archive", "-run", "^TestLocalVirtualTrackAcceptance$"], { env: { ...process.env, DISCAVIUM_ACCEPT_ROOT: root }, stdio: "inherit" });
  cli("-scan", root);
  const group = JSON.parse(cli("-create-archive", "Browser Fixture"));
  await start();
  const allFiles = await api("/files?limit=50");
  const files = allFiles.filter(v => v.format === "flac");
  const coverFile = allFiles.find(v => v.relative_path === "cover.png");
  assert.equal(allFiles.length, 3);
  assert.equal(files.length, 2);
  assert.ok(coverFile);
  await stop();
  cli("-archive-id", String(group.id), "-add-files", allFiles.map(f => f.original_file_id).join(","));
  await start();
  const members = await api("/archives/" + group.id + "/members");
  assert.equal(members.length, 3);
  assert.equal((await api("/releases")).length, 0);

  browser = await chromium.launch({ headless: true });
  const page = await browser.newPage();
  page.setDefaultTimeout(15000);
  const pageErrors = [];
  page.on("pageerror", e => pageErrors.push(String(e)));
  await page.goto(origin);
  await page.getByText("服务状态：ok", { exact: true }).waitFor();
  await button(page, "发行版").click();
  await button(page, "艺术家、发行组、录音管理").click();
  const artists = card(page, "艺术家");
  await artists.getByLabel("新建名称").fill("Fixture Artist");
  await button(artists, "新建独立身份").click();
  const artist = await eventually(async () => (await api("/artists")).find(v => v.name === "Fixture Artist"), "创建艺术家");

  await button(page, "原始档案").click();
  await button(page, "Browser Fixture").click();
  const memberCard = card(page, "档案成员 #" + group.id);
  const sourceCard = card(page, "选择登记文件版本");
  for (const file of files) {
    const member = members.find(v => v.original_file_id === file.original_file_id);
    assert.ok(member);
    // 行中存在多个数字字段，以明确按钮和路径共同定位。
    const memberRow = memberCard.locator("tbody tr").filter({ has: page.locator("td:first-child").getByText(String(member.id), { exact: true }) });
    await button(memberRow, "选择成员").click();
    const fileRow = sourceCard.getByRole("row").filter({ hasText: file.relative_path });
    await button(fileRow, "选择版本").click();
  }
  await button(page, "预览原始标签").click();
  const review = card(page, "发行资料审核");
  await review.getByText('"Fixture A"', { exact: true }).waitFor();
  await review.getByText('"Fixture B"', { exact: true }).waitFor();
  assert.equal(await review.getByLabel("发行版标题").inputValue(), "");
  assert.equal((await api("/releases")).length, 0);
  await review.getByLabel("发行版标题").fill("Fixture Reviewed");
  await button(review, "采用署名：Fixture Artist").click();
  await review.getByLabel("艺术家 ID").fill(String(artist.id));

  const confirmURL = "**/api/archives/*/tag-confirm";
  let firstKey, firstID;
  // 后端实际执行事务，仅模拟响应丢失，不伪造业务成功。
  await page.route(confirmURL, async route => {
    firstKey = route.request().postDataJSON().request_key;
    const response = await route.fetch();
    assert.equal(response.status(), 200);
    firstID = (await response.json()).release_id;
    await route.abort("failed");
  }, { times: 1 });
  await page.getByLabel("我已审核标题、署名、碟轨、未知值及来源；只创建独立发行资料，不自动确认档案或音频归属。").check();
  await button(page, "确认录入独立发行版").click();
  const frozen = card(page, "已冻结录入请求");
  await frozen.getByRole("alert").waitFor();
  assert.ok(firstKey && firstID);
  const firstRelease = await api("/releases");
  assert.equal(firstRelease.length, 1);
  assert.equal(firstRelease[0].id, firstID);
  const persisted = await page.evaluate(id => JSON.parse(sessionStorage.getItem("discavium:tag-confirm:" + id)), group.id);
  assert.equal(persisted.request_key, firstKey);
  await page.reload();
  await button(page, "原始档案").click();
  await button(page, "Browser Fixture").click();
  await button(page, "重试同一请求").click();
  await page.getByText("已创建独立发行版 #" + firstID + "，未自动建立归属。", { exact: true }).waitFor();
  assert.equal((await api("/releases")).length, 1);
  const receipt = await api("/releases/" + firstID + "/tag-import");
  assert.equal(receipt.request_key, firstKey);
  assert.equal(receipt.sources.length, 2);
  assert.equal((await api("/releases/" + firstID + "/credits"))[0].artist_id, artist.id);
  assert.equal((await api("/releases/" + firstID + "/archive-links")).length, 0);
  const discs = await api("/releases/" + firstID + "/discs");
  assert.deepEqual(discs.map(d => d.number), [1, 2]);
  const tracks = await Promise.all(discs.map(d => api("/discs/" + d.id + "/tracks")));
  assert.equal(tracks[0][0].number, 1);
  assert.equal(tracks[1][0].number, null);
  assert.equal(tracks[1][0].raw_number, "A1");
  const track = tracks[0][0];
  const source = receipt.sources.find(v => v.track_id === track.id);
  assert.ok(source);
  await button(page, "查看已创建发行版").click();
  // C01：复用实际录入凭据、同一双碟 fixture 及现有浏览器，不创建测试专用 API。
  const releaseMetadata = card(page, "发行版元数据");
  await button(releaseMetadata, "展开发行版元数据").click();
  await releaseMetadata.getByLabel("声明碟片总数").fill("2");
  await button(releaseMetadata, "添加流派").click();
  await releaseMetadata.getByLabel("流派 1", { exact: true }).fill("Manual Genre");
  await button(releaseMetadata, "保存基础元数据").click();
  const releaseMetaPath = "/releases/" + firstID + "/metadata";
  await eventually(async () => (await api(releaseMetaPath)).declared_total === 2 && (await api(releaseMetaPath)).genres?.[0] === "Manual Genre", "人工编辑基础元数据");
  await releaseMetadata.getByText('"Manual Genre"', { exact: false }).first().waitFor();
  await button(releaseMetadata, "查看来源 #" + track.id).click();
  await releaseMetadata.getByText("CUSTOM=001", { exact: true }).waitFor();
  await releaseMetadata.getByLabel("采用目标字段").selectOption("genres");
  await releaseMetadata.getByRole("checkbox", { name: /选择原始标签 .*GENRE=Rock$/ }).check();
  await releaseMetadata.getByRole("checkbox", { name: /选择原始标签 .*GENRE=Folk$/ }).check();
  await releaseMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
  await button(releaseMetadata, "确认采用原始标签").click();
  await eventually(async () => JSON.stringify((await api(releaseMetaPath)).genres) === '["Rock","Folk"]', "按选择顺序采用原始多值");
  const genreSource = await eventually(async () => (await api(releaseMetaPath + "/sources")).find(v => v.field === "genres" && v.source), "字段来源保存");
  assert.equal(genreSource.source.content_version_id, source.content_version_id);
  assert.deepEqual(genreSource.source.selections.map(v => v.comment), ["GENRE=Rock", "GENRE=Folk"]);
  await releaseMetadata.getByRole("heading", { name: "当前字段来源" }).waitFor();
  await releaseMetadata.getByText(/版本 #/).first().waitFor();
  await button(releaseMetadata, "查看来源 #" + track.id).click();
  await releaseMetadata.getByLabel("采用目标字段").selectOption("credit");
  await releaseMetadata.getByRole("checkbox", { name: /选择原始标签 .*ALBUMARTIST=Fixture Artist$/ }).check();
  await releaseMetadata.getByLabel("署名采用艺术家 ID").fill(String(artist.id));
  await releaseMetadata.getByLabel("署名采用位置（从 1 开始）").fill("1");
  await releaseMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
  await button(releaseMetadata, "确认采用原始标签").click();
  const activeCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.source), "明确署名来源");
  assert.equal(activeCredit.artist_id, artist.id);
  assert.equal(activeCredit.source.selections[0].comment, "ALBUMARTIST=Fixture Artist");
  await button(releaseMetadata, "展开发行版元数据").waitFor();
  await button(releaseMetadata, "展开发行版元数据").click();
  await releaseMetadata.getByRole("heading", { name: "署名来源及历史" }).waitFor();
  await releaseMetadata.getByText(/\[\d+\] ALBUMARTIST=Fixture Artist/).first().waitFor();
  const priorCredit = (await api(releaseMetaPath + "/credit-history")).find(v => v.ended_at && !v.source);
  assert.ok(priorCredit, "既有人工署名历史");
  await button(releaseMetadata, "选择署名 #" + priorCredit.id).click();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseMetadata, "确认恢复完整署名列表").click();
  const manualCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.restored_from_id === priorCredit.id), "恢复人工署名历史");
  assert.equal(manualCredit.source, null);
  await button(releaseMetadata, "展开发行版元数据").click();
  await button(releaseMetadata, "选择署名 #" + activeCredit.id).click();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseMetadata, "确认恢复完整署名列表").click();
  const restoredCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.restored_from_id === activeCredit.id), "恢复原始署名来源");
  assert.deepEqual(restoredCredit.source, activeCredit.source);
  await button(releaseMetadata, "展开发行版元数据").click();
  await releaseMetadata.getByText("恢复署名历史 #" + activeCredit.id, { exact: true }).waitFor();
  await button(releaseMetadata, "收起发行版元数据").click();
  const releaseCoverPath = "/releases/" + firstID + "/cover";
  const releaseCover = card(page, "发行版封面");
  await button(releaseCover, "展开发行版封面").click();
  await button(releaseCover, "采用凭据曲目 #" + track.id).click();
  const audioFile = files.find(v => v.version_id === source.content_version_id);
  assert.ok(audioFile);
  await releaseCover.getByLabel("封面文件位置 ID").fill(String(audioFile.location_id));
  await button(releaseCover, "读取内嵌图片描述").click();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "采用内嵌封面 #0").click();
  const embeddedCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.source_kind === "embedded" && v.current; }, "内嵌封面采用");
  assert.equal(embeddedCover.source.content_version_id, source.content_version_id);
  await releaseCover.getByRole("img", { name: "生效正面封面" }).waitFor();
  await eventually(async () => releaseCover.getByRole("img", { name: "生效正面封面" }).evaluate(img => img.complete && img.naturalWidth === 3), "原图实际显示");
  await releaseCover.getByLabel("封面来源类型").selectOption("directory");
  await releaseCover.getByLabel("封面档案成员 ID").fill(String(members.find(v => v.original_file_id === coverFile.original_file_id).id));
  await releaseCover.getByLabel("封面文件位置 ID").fill(String(coverFile.location_id));
  await releaseCover.getByLabel("封面内容版本 ID").fill(String(coverFile.version_id));
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "采用登记目录图片").click();
  const directoryCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.source_kind === "directory" && v.current; }, "目录图片采用");
  assert.equal(directoryCover.image.id, embeddedCover.image.id, "相同图片内容共享");
  await button(releaseCover, "恢复封面 #" + embeddedCover.id).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "恢复封面 #" + embeddedCover.id).click();
  const restoredCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.restored_from_id === embeddedCover.id && v.current; }, "发行版封面历史恢复");
  assert.deepEqual(restoredCover.source, embeddedCover.source);
  await releaseCover.getByText("恢复封面历史 #" + embeddedCover.id, { exact: true }).first().waitFor();
  await button(releaseCover, "收起发行版封面").click();
  const archiveLinks = card(page, "档案归属（人工确认）");
  await archiveLinks.getByLabel("目标档案 ID（原始档案页可查）").fill(String(group.id));
  await archiveLinks.getByLabel("人工声明覆盖范围").selectOption("partial");
  await button(archiveLinks, "确认档案归属").click();
  const link = await eventually(async () => (await api("/releases/" + firstID + "/archive-links")).find(v => !v.ended_at), "档案归属确认");
  await archiveLinks.getByText("partial", { exact: true }).waitFor();

  async function openTrack() {
    await button(page, "碟片详情").first().click();
    await button(page, "Track One").click();
  }
  await openTrack();
  const trackCoverPath = "/release-tracks/" + track.id + "/cover";
  const trackCover = card(page, "曲目封面");
  await button(trackCover, "展开曲目封面").click();
  await trackCover.getByRole("img", { name: "生效正面封面" }).waitFor();
  assert.equal((await api(trackCoverPath)).effective.image.id, embeddedCover.image.id);
  assert.equal((await api(trackCoverPath)).inherited, true);
  page.once("dialog", dialog => dialog.accept());
  await button(trackCover, "明确清除封面").click();
  await trackCover.getByText("无生效封面", { exact: true }).waitFor();
  assert.equal((await api(trackCoverPath)).current.mode, "cleared");
  await trackCover.getByLabel("本地封面文件").setInputFiles({ name: "local.png", mimeType: "image/png", buffer: localPNG });
  page.once("dialog", dialog => dialog.accept());
  await button(trackCover, "上传并选择封面").click();
  const uploadedCover = await eventually(async () => { const v = await api(trackCoverPath); return v.current.source_kind === "upload" && v.current; }, "曲目上传独立封面");
  assert.notEqual(uploadedCover.image.id, embeddedCover.image.id);
  await trackCover.getByRole("img", { name: "生效正面封面" }).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(trackCover, "恢复默认封面").click();
  await eventually(async () => (await api(trackCoverPath)).inherited, "曲目恢复继承");
  await trackCover.getByText(/继承发行版 #/).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(trackCover, "恢复封面 #" + uploadedCover.id).click();
  const restoredTrackCover = await eventually(async () => { const v = await api(trackCoverPath); return v.current.restored_from_id === uploadedCover.id && v.current; }, "曲目历史恢复");
  assert.equal(restoredTrackCover.image.id, uploadedCover.image.id);
  await trackCover.getByText("恢复封面历史 #" + uploadedCover.id, { exact: true }).first().waitFor();
  assert.equal((await api(releaseCoverPath)).current.id, restoredCover.id);
  await button(trackCover, "收起曲目封面").click();
  const discMetadata = card(page, "碟片元数据");
  await button(discMetadata, "展开碟片元数据").click();
  await button(discMetadata, "查看来源 #" + track.id).click();
  await discMetadata.getByLabel("采用目标字段").selectOption("declared_total");
  await discMetadata.getByRole("checkbox", { name: /选择原始标签 .*TRACKNUMBER=01\/1$/ }).check();
  await discMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
  await button(discMetadata, "确认采用原始标签").click();
  const discMetaPath = "/discs/" + discs[0].id + "/metadata";
  await eventually(async () => (await api(discMetaPath)).declared_total === 1, "碟片声明总数采用");
  await discMetadata.getByText(/版本 #/).first().waitFor();
  await button(discMetadata, "收起碟片元数据").click();
  const trackMetadata = card(page, "曲目元数据");
  await button(trackMetadata, "展开曲目元数据").click();
  await trackMetadata.getByRole("heading", { name: "生效元数据预览" }).waitFor();
  const effectivePath = "/release-tracks/" + track.id + "/metadata/effective";
  const effectiveGenre = (await api(effectivePath)).fields.find(v => v.field === "genres");
  assert.deepEqual(effectiveGenre.value, ["Rock", "Folk"]);
  assert.equal(effectiveGenre.inherited, true);
  assert.equal(effectiveGenre.owner_id, firstID);
  assert.equal(effectiveGenre.source.content_version_id, source.content_version_id);
  await trackMetadata.getByText('["Rock","Folk"]', { exact: true }).first().waitFor();
  await trackMetadata.getByLabel("备注", { exact: true }).fill("Manual Note");
  const genreRow = trackMetadata.getByRole("row").filter({ has: page.locator("td:first-child").getByText("流派", { exact: true }) }).filter({ has: page.getByRole("button", { name: "明确清除", exact: true }) });
  page.once("dialog", dialog => dialog.accept());
  await button(genreRow, "明确清除").click();
  await eventually(async () => (await api(effectivePath)).fields.find(v => v.field === "genres").state === "cleared", "明确清除阻止父级回退");
  await genreRow.locator("p").filter({ hasText: /^明确清除$/ }).waitFor();
  await button(genreRow, "显式继承").waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(genreRow, "显式继承").click();
  await eventually(async () => (await api(effectivePath)).fields.find(v => v.field === "genres").mode === "inherit", "显式继承");
  await genreRow.locator("p").filter({ hasText: /^显式继承发行版$/ }).waitFor();
  await button(genreRow, "恢复默认规则").waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(genreRow, "恢复默认规则").click();
  await eventually(async () => (await api(effectivePath)).fields.find(v => v.field === "genres").mode === "default", "恢复默认规则");
  await genreRow.locator("p").filter({ hasText: /^默认规则 \/ 登记值$/ }).waitFor();
  assert.equal((await api("/release-tracks/" + track.id + "/metadata/mode-history")).length, 3);
  assert.equal(await trackMetadata.getByLabel("备注", { exact: true }).inputValue(), "Manual Note", "投影状态切换不得丢弃未保存的管理字段草稿");
  const trackMetaPath = "/release-tracks/" + track.id + "/metadata";
  const saved = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + trackMetaPath && response.request().method() === "PUT");
  await button(trackMetadata, "保存基础元数据").click();
  const savedResponse = await saved;
  assert.equal(savedResponse.request().postDataJSON().comment, "Manual Note", "保存请求必须包含保留的备注草稿");
  assert.equal(savedResponse.status(), 204, "曲目备注保存响应");
  await eventually(async () => (await api(trackMetaPath)).comment === "Manual Note", "曲目独立编辑");
  await trackMetadata.getByText('"Manual Note"', { exact: true }).first().waitFor();
  await button(trackMetadata, "查看来源 #" + track.id).click();
  await trackMetadata.getByLabel("采用目标字段").selectOption("comment");
  await trackMetadata.getByRole("checkbox", { name: /选择原始标签 .*COMMENT=Original Note$/ }).check();
  await trackMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
  await button(trackMetadata, "确认采用原始标签").click();
  await eventually(async () => (await api(trackMetaPath)).comment === "Original Note", "采用曲目备注");
  await trackMetadata.getByText(/版本 #/).first().waitFor();
  const commentHistory = (await api(trackMetaPath + "/history")).filter(v => v.field === "comment");
  const manualHistory = commentHistory.find(v => v.value === "Manual Note");
  const originalHistory = commentHistory.find(v => v.value === "Original Note");
  assert.ok(manualHistory && originalHistory);
  const historyRow = id => trackMetadata.getByRole("row").filter({ has: page.locator("td:first-child").getByText(String(id), { exact: true }) }).filter({ has: page.getByRole("button", { name: "恢复此值", exact: true }) });
  page.once("dialog", dialog => dialog.accept());
  await button(historyRow(manualHistory.id), "恢复此值").click();
  await eventually(async () => (await api(trackMetaPath)).comment === "Manual Note", "恢复指定历史值");
  await eventually(async () => (await api(trackMetaPath + "/sources")).find(v => v.field === "comment")?.restored_from_id === manualHistory.id, "恢复引用");
  page.once("dialog", dialog => dialog.accept());
  await button(historyRow(originalHistory.id), "恢复首次编辑前").click();
  await eventually(async () => (await api(trackMetaPath)).comment === null, "恢复首次编辑前未知值");
  page.once("dialog", dialog => dialog.accept());
  await button(historyRow(originalHistory.id), "恢复此值").click();
  await eventually(async () => (await api(trackMetaPath)).comment === "Original Note", "恢复原始采用值");
  await eventually(async () => (await api(trackMetaPath + "/sources")).find(v => v.field === "comment")?.source?.content_version_id === source.content_version_id, "恢复原始来源");
  await trackMetadata.getByText("恢复历史 #" + originalHistory.id + "（历史新值）", { exact: true }).first().waitFor();
  assert.equal((await api(releaseMetaPath)).comment, null);
  assert.equal((await api("/release-tracks/" + tracks[1][0].id + "/metadata")).comment, null);
  await button(trackMetadata, "收起曲目元数据").click();
  const assets = card(page, "音频资产关联（固定内容版本）");
  await assets.getByLabel("档案关联 ID").fill(String(link.id));
  await assets.getByLabel("档案成员 ID").fill(String(source.archive_member_id));
  await assets.getByLabel("内容版本 ID").fill(String(source.content_version_id));
  await button(assets, "确认音频来源").click();
  await assets.getByText("observed_unverified", { exact: true }).waitFor();
  const asset = (await api("/release-tracks/" + track.id + "/asset-links"))[0];
  assert.equal(asset.content_version_id, source.content_version_id);
  assert.equal(asset.start_frame, 0);
  assert.equal(asset.end_frame, 4410);

  page.once("dialog", dialog => dialog.accept());
  await button(archiveLinks, "解除").click();
  await eventually(async () => (await api("/releases/" + firstID + "/archive-links"))[0].ended_at, "档案关系解除");
  await archiveLinks.getByText("历史", { exact: true }).waitFor();
  await openTrack();
  await assets.getByText("archive_link_ended", { exact: true }).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(assets, "解除").click();
  await eventually(async () => (await api("/release-tracks/" + track.id + "/asset-links"))[0].ended_at, "音频关系解除");
  // C04：同一浏览器、同一双碟真实编码 fixture，验证实际批量确认与恢复。
  const batchPanel = card(page, "批量编辑及影响预览");
  await button(batchPanel, "展开批量编辑").click();
  await button(batchPanel, "选择碟片 #" + discs[0].id).click();
  await batchPanel.getByRole("checkbox", { name: "选择批次曲目 #" + track.id, exact: true }).check();
  await batchPanel.getByLabel("批次字段").selectOption("number");
  await batchPanel.getByLabel("批次新值（空为未知）").fill("2");
  await button(batchPanel, "预览批次影响").click();
  await batchPanel.getByRole("alert").filter({ hasText: "超过声明总数" }).waitFor();
  assert.equal(await button(batchPanel, "确认批次").isDisabled(), true);
  await button(batchPanel, "选择碟片 #" + discs[1].id).click();
  const secondID = tracks[1][0].id;
  await batchPanel.getByRole("checkbox", { name: "选择批次曲目 #" + secondID, exact: true }).check();
  await batchPanel.getByLabel("批次字段").selectOption("comment");
  await batchPanel.getByLabel("批次新值（空为未知）").fill("Batch Note");
  await button(batchPanel, "预览批次影响").click();
  await batchPanel.getByRole("heading", { name: "批次影响预览（2 个对象）" }).waitFor();
  assert.equal((await api(releaseMetaPath + "/batches")).length, 0);
  assert.equal((await api(trackMetaPath)).comment, "Original Note");
  let batchKey, batchID;
  await page.route("**/api/releases/*/metadata/batch-confirm", async route => {
    batchKey = route.request().postDataJSON().request_key;
    const response = await route.fetch();
    assert.equal(response.status(), 200);
    batchID = (await response.json()).id;
    await route.abort("failed");
  }, { times: 1 });
  page.once("dialog", dialog => dialog.accept());
  await button(batchPanel, "确认批次").click();
  await button(batchPanel, "重试同一批次请求").waitFor();
  await batchPanel.getByRole("alert").waitFor();
  assert.ok(batchID && batchKey);
  assert.equal((await api(trackMetaPath)).comment, "Batch Note");
  const frozenBatch = await page.evaluate(id => JSON.parse(sessionStorage.getItem("discavium:batch-confirm:" + id)), firstID);
  assert.equal(frozenBatch.payload.request_key, batchKey);
  await page.reload();
  await button(page, "发行版").click();
  await button(page, "Fixture Reviewed").click();
  await button(batchPanel, "重试同一批次请求").click();
  await batchPanel.getByRole("heading", { name: "批次凭据 #" + batchID, exact: true }).waitFor();
  assert.equal((await api(releaseMetaPath + "/batches")).length, 1);
  const savedBatch = await api(releaseMetaPath + "/batches/" + batchID);
  assert.deepEqual(savedBatch.items.map(v => v.track_id), [track.id, secondID].sort((a, b) => a - b));
  assert.equal((await api("/release-tracks/" + secondID + "/metadata")).comment, "Batch Note");
  page.once("dialog", dialog => dialog.accept());
  await button(batchPanel, "恢复批次 #" + batchID).click();
  await eventually(async () => (await api(releaseMetaPath + "/batches/" + batchID)).restored_at, "批次恢复");
  assert.equal((await api(trackMetaPath)).comment, "Original Note");
  assert.equal((await api("/release-tracks/" + secondID + "/metadata")).comment, null);
  await batchPanel.getByText(/备注 · 设置管理值 · 已恢复/).waitFor();
  await batchPanel.getByLabel("批次目标").selectOption("release");
  await batchPanel.getByLabel("批次字段").selectOption("genres");
  await button(batchPanel, "添加批次流派").click();
  await batchPanel.getByLabel("批次流派 1", { exact: true }).fill("Batch Genre");
  await button(batchPanel, "预览批次影响").click();
  await batchPanel.getByRole("heading", { name: "批次影响预览（5 个对象）" }).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(batchPanel, "确认批次").click();
  const parentBatch = await eventually(async () => (await api(releaseMetaPath + "/batches")).find(v => v.kind === "parent"), "父级确认");
  await batchPanel.getByRole("heading", { name: "批次凭据 #" + parentBatch.id, exact: true }).waitFor();
  assert.deepEqual((await api(releaseMetaPath)).genres, ["Batch Genre"]);
  const parentReceipt = await api(releaseMetaPath + "/batches/" + parentBatch.id);
  assert.equal(parentReceipt.parent.impact.length, 5);
  page.once("dialog", dialog => dialog.accept());
  await button(batchPanel, "恢复批次 #" + parentBatch.id).click();
  await eventually(async () => (await api(releaseMetaPath + "/batches/" + parentBatch.id)).restored_at, "父级恢复");
  assert.deepEqual((await api(releaseMetaPath)).genres, ["Rock", "Folk"]);
  await batchPanel.getByText(/流派 · 设置管理值 · 已恢复/).waitFor();
  await button(batchPanel, "查看批次 #" + batchID).click();
  await batchPanel.getByRole("heading", { name: "批次凭据 #" + batchID, exact: true }).waitFor();
  await button(page, "虚拟曲库").click();
  const mountPanel = card(page, "虚拟曲库挂载");
  await mountPanel.getByText(/状态：未挂载/).waitFor();
  const selection = card(page, "明确选择挂载范围");
  await selection.getByRole("checkbox", { name: "选择挂载发行版 #" + firstID, exact: true }).check();
  await button(selection, "预览虚拟文件").click();
  const preview = card(page, "候选虚拟文件（未发布）");
  await preview.getByText(/可用 0；不可用 2/).waitFor();
  assert.equal(await button(selection, "确认只读挂载").isDisabled(), true);
  assert.equal((await api("/virtual-mount")).state, "idle");
  console.log("D03_BROWSER_PREVIEW_PASS explicit_release=true unavailable_reason=true no_publication=true");
  assert.deepEqual(pageErrors, []);
  await browser.close();
  browser = undefined;
  await stop();
  await start();
  assert.equal((await api("/releases")).length, 1);
  assert.equal((await api("/releases/" + firstID + "/tag-import")).request_key, firstKey);
  assert.ok((await api("/releases/" + firstID + "/archive-links"))[0].ended_at);
  assert.ok((await api("/release-tracks/" + track.id + "/asset-links"))[0].ended_at);
  assert.deepEqual((await api(releaseMetaPath)).genres, ["Rock", "Folk"]);
  assert.equal((await api(releaseMetaPath + "/sources")).find(v => v.field === "genres").source.content_version_id, source.content_version_id);
  assert.equal((await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at).id, restoredCredit.id);
  assert.equal((await api(discMetaPath)).declared_total, 1);
  assert.equal((await api(trackMetaPath)).comment, "Original Note");
  assert.equal((await api(trackMetaPath + "/sources")).find(v => v.field === "comment").source.content_version_id, source.content_version_id);
  assert.equal((await api(releaseCoverPath)).current.id, restoredCover.id);
  assert.equal((await api(trackCoverPath)).current.id, restoredTrackCover.id);
  assert.deepEqual(Buffer.from(await (await fetch(origin + "/api/cover-images/" + embeddedCover.image.id)).arrayBuffer()), originalPNG);
  assert.deepEqual(Buffer.from(await (await fetch(origin + "/api/cover-images/" + uploadedCover.image.id)).arrayBuffer()), localPNG);
  const batchHistory = await api(releaseMetaPath + "/batches");
  assert.equal(batchHistory.length, 2);
  assert.ok(batchHistory.every(v => v.restored_at));
  assert.equal((await api(releaseMetaPath + "/batches/" + batchID)).request_key, batchKey);
  assert.equal((await api(releaseMetaPath + "/batches/" + parentBatch.id)).parent.impact.length, 5);
  assert.deepEqual(snapshot(), before);
  console.log("C04_BROWSER_ACCEPTANCE_PASS multi_disc=true conflict_preview=true lost_ack_replay=true track_restore=true parent_impact=true parent_restore=true history=true restart=true source_sha256_unchanged=true");
  console.log("C03_BROWSER_ACCEPTANCE_PASS embedded=true directory=true upload=true dedup=true inheritance=true suppression=true restore=true provenance=true restart=true image_bytes_unchanged=true source_sha256_unchanged=true");
  console.log("C02_BROWSER_ACCEPTANCE_PASS effective=true suppression=true inheritance=true draft_preserved=true field_restore=true credit_restore=true provenance=true restart=true source_sha256_unchanged=true");
  console.log("C01_BROWSER_ACCEPTANCE_PASS release_fields=true disc_total=true track_fields=true raw_unknown=true ordered_values=true provenance=true credit_provenance=true history=true restart=true source_sha256_unchanged=true");
  console.log("B04_BROWSER_ACCEPTANCE_PASS files=3 flac=2 releases=1 discs=2 tracks=2 lost_ack_replay=true restart=true history=true source_sha256_unchanged=true");
}
run().catch(error => { console.error(error); process.exitCode = 1; }).finally(async () => {
  if (browser) await browser.close();
  await stop();
  fs.rmSync(tmp, { recursive: true, force: true });
});
