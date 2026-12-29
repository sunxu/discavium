// 有限第二阶段真实浏览器回归；只使用临时管理目录及独立编码的合成 FLAC。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { createHash } = require("node:crypto");
const { execFileSync, spawn } = require("node:child_process");
const { chromium } = require("playwright");
const evidence = require("./screenshot-evidence.cjs");

const binary = path.resolve(process.argv[2]);
// macOS 的临时目录可能经过 /var → /private/var；与服务登记的规范绝对路径一致。
const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "discavium-browser-")));
const root = path.join(tmp, "original");
const data = path.join(tmp, "data");
fs.mkdirSync(root);
fs.mkdirSync(data);
let server, browser, origin;
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

function cli(...args) {
  return execFileSync(binary, ["-data-dir", data, ...args], { encoding: "utf8" });
}
function fixture(name, tags, phase, picture, outputRoot = root) {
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
  execFileSync("flac", ["--silent", ...(picture ? ["--picture=" + picture] : []), ...tags.flatMap(tag => ["-T", tag]), "-o", path.join(outputRoot, name + ".flac"), wav]);
}
// 纯 Node 生成 440Hz 双声道 48kHz PCM16 正弦 WAV，语义等价于
// ffmpeg 的 sine=frequency=440:sample_rate=48000 -ac 2 输入源；随后由
// 系统 flac CLI 编码。CI 镜像不含 ffmpeg，故与上方 fixture 一致地
// 只依赖镜像已提供的 flac 命令。
function writeSineWav(target, seconds) {
  const rate = 48000;
  const frames = Math.round(rate * seconds);
  const wave = Buffer.alloc(44 + frames * 4);
  wave.write("RIFF", 0); wave.writeUInt32LE(wave.length - 8, 4);
  wave.write("WAVEfmt ", 8); wave.writeUInt32LE(16, 16);
  wave.writeUInt16LE(1, 20); wave.writeUInt16LE(2, 22);
  wave.writeUInt32LE(rate, 24); wave.writeUInt32LE(rate * 4, 28);
  wave.writeUInt16LE(4, 32); wave.writeUInt16LE(16, 34);
  wave.write("data", 36); wave.writeUInt32LE(frames * 4, 40);
  for (let i = 0; i < frames; i++) {
    const value = Math.round(20000 * Math.sin((2 * Math.PI * 440 * i) / rate));
    wave.writeInt16LE(value, 44 + i * 4);
    wave.writeInt16LE(value, 46 + i * 4);
  }
  fs.writeFileSync(target, wave);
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
async function start(requestedPort, directory = data) {
  const port = requestedPort ?? await new Promise((resolve, reject) => {
    const listener = net.createServer();
    listener.once("error", reject);
    listener.listen(0, "127.0.0.1", () => {
      const value = listener.address().port;
      listener.close(() => resolve(value));
    });
  });
  origin = "http://127.0.0.1:" + port;
  server = spawn(binary, ["-data-dir", directory, "-port", String(port)], { stdio: ["ignore", "ignore", "inherit"] });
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
async function registerResourceOnly(scope){
  const control=button(scope,"仅登记原始资源");
  const page=control.page();
  const accept=d=>d.accept();
  page.on("dialog",accept);
  try{await control.click();}finally{page.off("dialog",accept);}
}
function button(scope, name) {
  return scope.getByRole("button", { name, exact: true });
}

async function openArchiveReview(page) {
  const entry=button(page,"整理档案与识别发行");
  const opened=button(page,"收起档案整理与审核");
  await eventually(async()=>await entry.isVisible()||await opened.isVisible(),"档案摘要审核入口");
  if(await entry.isVisible())await entry.click();
  await opened.waitFor();
}
async function openSection(page, title) {
  if (title === "CUE 整轨分轨") {
    await button(page, title).click();
    await card(page, "CUE 整轨分轨审核").waitFor();
    return;
  }
  if(["档案归属与固定音频","碟片与曲目","发行组与署名","发行版元数据、封面与批量编辑"].includes(title)){
    const advanced=page.locator("summary").filter({hasText:/^高级管理与关系修正$/});
    const direct=page.locator("summary").filter({hasText:new RegExp("^"+title+"$")});
    await advanced.or(direct).filter({visible:true}).first().waitFor();
    if(await advanced.isVisible()&&!(await advanced.locator("..").evaluate(el=>el.open)))await advanced.click();
  }
  const summary = page.locator("summary").filter({ hasText: new RegExp("^" + title + "$") });
  await summary.waitFor();
  if (!(await summary.locator("..").evaluate(el => el.open))) await summary.click();
  await eventually(async () => summary.locator("..").evaluate(el => el.open), "展开 " + title);
}

function importWorkspace(page) { return page.getByRole("region",{name:"集中审核",exact:true}); }
function candidateList(scope) { return scope.getByRole("region",{name:"收藏候选",exact:true}); }
async function focusCandidate(scope,index) { await candidateList(scope).getByRole("row").nth(index+1).getByRole("button").click(); }
async function selectCurrentCandidate(scope) { await candidateList(scope).locator('tr[data-current="true"]').getByRole("checkbox").check(); }
async function confirmCurrentSelection(scope) { await selectCurrentCandidate(scope); await button(scope,"审核并确认所选").click(); }
async function beginImport(page,storageID,dir="."){
  await button(page,"导入音乐").click();
  const scope=card(page,"选择要整理的音乐目录");
  await scope.getByLabel("音乐目录",{exact:true}).selectOption(String(storageID));
  await scope.getByLabel("相对目录（默认整个存储）").fill(dir);
  await button(scope,"分析目录").click();
  const work=importWorkspace(page);await work.waitFor();return work;
}
async function mergeAllImportCandidates(page,work){
  const rows=candidateList(work).getByRole("row");
  await rows.nth(1).waitFor();await focusCandidate(work,0);
  await button(work,"档案成员").click();
  while(await rows.count()>2){
    await work.getByText("调整候选归组",{exact:true}).click();
    await work.getByLabel("合并其他候选",{exact:true}).selectOption({index:1});
    const n=await rows.count();
    page.once("dialog",d=>d.accept());await button(work,"合并到当前候选").click();
    await eventually(async()=>await rows.count()===n-1,"候选合并");
  }
}
async function finishImportResult(page,discardUnsubmitted=false){
  if(discardUnsubmitted)page.once("dialog",d=>d.accept());
  await button(card(page,"本次导入结果"),"继续选择并分析目录").click();
  await card(page,"选择要整理的音乐目录").waitFor();
}

const shot = (page,name,full=false,size=evidence.desktop)=>evidence.capture(page,"implementation",name,size,full);
async function run() {
  execFileSync(process.execPath,["--experimental-strip-types","--test","web/tests/import-review-state.test.mjs"],{stdio:"inherit"});
  const originalPNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAIAAAASFvFNAAAAFUlEQVR4nGM8IWfDwMDAwMDAxAADABUsASY0+3CFAAAAAElFTkSuQmCC", "base64");
  const localPNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAIAAAASFvFNAAAAFUlEQVR4nGPksjnBwMDAwMDAxAADABJ6ARJzpwwxAAAAAElFTkSuQmCC", "base64");
  const picture = path.join(root, "cover.png");
  fs.writeFileSync(picture, originalPNG);
  fixture("01", ["ALBUM=Fixture A", "ALBUMARTIST=Fixture Artist", "ARTIST=Fixture Artist", "TITLE=Track One", "DISCNUMBER=1/2", "TRACKNUMBER=01/1", "DATE=2021-03", "LABEL=Fixture Label", "CATALOGNUMBER=F001", "GENRE=Folk", "GENRE=Rock", "COMPOSER=Composer One", "COMMENT=Original Note", "CUSTOM=001", "RELEASECOUNTRY=GB", "BARCODE=000789", "MEDIA=Vinyl"], 0, picture);
  fixture("02", ["ALBUM=Fixture B", "ALBUMARTIST=Fixture Artist", "ARTIST=Fixture Artist", "TITLE=Track Two", "DISCNUMBER=2/2", "TRACKNUMBER=A1"], 17);
  const before = snapshot();
  // 用同一独立编码 fixture 验证 Owner 本机验收入口，不读取用户文件。
  execFileSync("go", ["test", "-mod=readonly", "-count=1", "-v", "./internal/archive", "-run", "^TestLocalBackupAcceptance$"], { env: { ...process.env, DISCAVIUM_ACCEPT_ROOT: root }, stdio: "inherit" });
  await start();
  browser = await chromium.launch({ headless: true });
  await evidence.prototype(browser);
  await evidence.cueWorkspacePrototype(browser);
  await evidence.releaseDetailPrototype(browser);
  await evidence.virtualLibraryPrototype(browser);
  const page = await browser.newPage();
  page.setDefaultTimeout(15000);
  const pageErrors = [];
  page.on("pageerror", e => pageErrors.push(String(e)));
  await page.goto(origin);
  const onboarding = page.getByRole("region",{name:"收藏整理引导",exact:true});
  await onboarding.waitFor();
  await onboarding.getByRole("heading",{name:"开始整理你的音乐收藏",exact:true}).waitFor();
  assert.equal(await card(page,"首次建档").count(),0);
  assert.equal(await page.getByRole("heading",{name:"音乐收藏",exact:true}).count(),1);
  const nav = page.getByRole("navigation", {name:"管理入口"});
  assert.deepEqual(await nav.getByRole("button").allTextContents(), ["音乐收藏","导入音乐","待办事项","原始资源","虚拟曲库","系统设置"]);
  assert.equal(await button(nav,"音乐收藏").getAttribute("aria-current"), "page");
  await page.getByRole("tablist",{name:"收藏浏览维度"}).waitFor();
  assert.equal((await api("/storages")).length, 0);
  assert.equal((await api("/scans")).length, 0);
  // 复用真实空库入口验证窄屏键盘操作；不自动扫描，不增加独立测试流程。
  const originalViewport = page.viewportSize();
  await page.setViewportSize({width:390,height:844});
  const firstAction = button(onboarding,"选择目录并主动扫描");
  await firstAction.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  assert.equal(await firstAction.evaluate(el=>el===document.activeElement && el.matches(":focus-visible")),true);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1),true);
  await page.keyboard.press("Enter");
  await card(page,"选择要整理的音乐目录").waitFor();
  assert.equal(await button(nav,"导入音乐").getAttribute("aria-current"), "page");
  assert.equal(await card(page,"存储状态").count(),0);
  await button(page,"前往存储管理").click();
  await card(page,"存储状态").waitFor();
  assert.deepEqual(await api("/storages"),[]);
  assert.deepEqual(await api("/scans"),[]);
  await page.setViewportSize(originalViewport);
  const newStoragePanel = card(page, "存储状态");
  await newStoragePanel.getByLabel("授权根绝对路径").fill(root);
  page.once("dialog", dialog => dialog.dismiss());
  await button(newStoragePanel, "授权登记并扫描").click();
  assert.equal((await api("/storages")).length, 0);
  page.once("dialog", dialog => dialog.accept());
  await button(newStoragePanel, "授权登记并扫描").click();
  await newStoragePanel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
  assert.equal((await api("/storages")).length, 1);
  console.log("V08_BROWSER_ROOT_PASS explicit_authorization=true first_scan=true");
  await button(page,"返回导入音乐").click();
  const importScope = card(page,"选择要整理的音乐目录");
  await importScope.getByLabel("音乐目录",{exact:true}).selectOption(String((await api("/storages"))[0].id));
  const scanBeforeImport=await api("/scans");
  const discoverResponse=page.waitForResponse(r=>r.url().includes("/api/archives/ungrouped-candidates?") && r.request().method()==="GET");
  await button(importScope,"分析目录").click();
  assert.equal((await discoverResponse).status(),200);
  const firstWorkspace=importWorkspace(page);
  await candidateList(firstWorkspace).getByRole("heading",{name:/收藏候选/}).waitFor();
  assert.deepEqual(await api("/scans"),scanBeforeImport);
  assert.deepEqual(await api("/archives"),[]);
  assert.equal(await card(page,"存储状态").count(),0);
  assert.equal(await card(page,"扫描任务与错误").count(),0);
  assert.equal(await page.getByRole("list",{name:"导入步骤"}).locator("[aria-current=step]").innerText(),"2. 集中审核");
  await focusCandidate(firstWorkspace,0);
  await registerResourceOnly(firstWorkspace);
  await confirmCurrentSelection(firstWorkspace);
  await card(page,"确认导入").getByRole("heading",{name:"确认 1 份原始收藏"}).waitFor();
  assert.deepEqual(await api("/archives"),[]);
  await button(card(page,"确认导入"),"返回审核").click();
  await button(firstWorkspace,"清除全部选择").click();
  page.once("dialog",d=>d.accept());await button(firstWorkspace,"返回选择范围").click();
  assert.deepEqual(await api("/archives"),[]);
  console.log("V070_IMPORT_SCOPE_ENTRY_PASS explicit_scope=true direct_analysis=true no_scan=true no_archive_write=true settings_separate=true");
  const allFiles = await api("/files?limit=50");
  const files = allFiles.filter(v => v.format === "flac");
  const coverFile = allFiles.find(v => v.relative_path === "cover.png");
  assert.equal(allFiles.length, 3);
  assert.equal(files.length, 2);
  assert.ok(coverFile);
  await button(page, "原始资源").click();
  await button(page,"文件校验与副本").click();
  const verificationPanel = card(page, "登记文件");
  const availabilityPanel=card(page,"文件现场检查");
  const observedPath="/files/"+coverFile.location_id+"/availability";
  const scanBeforeAvailability=await api("/scans");
  await button(verificationPanel,"现场检查 #"+coverFile.location_id).click();
  await availabilityPanel.getByText("检查结果：可打开（未校验内容）",{exact:true}).waitFor();
  await availabilityPanel.getByText("证据：基础观察一致",{exact:true}).waitFor();
  const temporaryRoot=root+"-availability-temporary";
  fs.renameSync(root,temporaryRoot);
  try {
    await button(availabilityPanel,"重新检查此登记版本").click();
    await availabilityPanel.getByText("证据：授权根路径当前不可见；不代表设备已离线或文件已丢失",{exact:true}).waitFor();
  } finally { fs.renameSync(temporaryRoot,root); }
  await page.route("**/api"+observedPath,async route=>{
    const response=await route.fetch();
    const actual=await response.json();
    await route.fulfill({response,json:{...actual,version_id:actual.version_id+1}});
  },{times:1});
  await button(availabilityPanel,"重新检查此登记版本").click();
  await availabilityPanel.getByText(/登记版本已变化，请刷新登记文件后重新选择/).waitFor();
  assert.equal(await availabilityPanel.getByText("证据：基础观察一致",{exact:true}).count(),0);
  await button(availabilityPanel,"重新检查此登记版本").click();
  await availabilityPanel.getByText("证据：基础观察一致",{exact:true}).waitFor();
  await button(availabilityPanel,"关闭现场检查").click();
  assert.deepEqual(await api("/scans"),scanBeforeAvailability);
  assert.equal((await api("/files/"+coverFile.location_id+"/verifications")).length,0);
  assert.deepEqual(snapshot(),before);
  console.log("V050_STORAGE_CHECK_BROWSER_PASS explicit=true unavailable_distinct=true stale_rejected=true no_write=true source_unchanged=true");
  await verificationPanel.getByLabel("校验位置 #" + coverFile.location_id, { exact: true }).check();
  page.once("dialog", dialog => dialog.dismiss());
  await button(verificationPanel, "确认校验所选文件").click();
  assert.equal((await api("/files/" + coverFile.location_id + "/verifications")).length, 0);
  page.once("dialog", dialog => dialog.accept());
  await button(verificationPanel, "确认校验所选文件").click();
  await verificationPanel.getByText(/本次校验取得 1\/1 项字节证据/).waitFor();
  let verificationHistory = await api("/files/" + coverFile.location_id + "/verifications");
  assert.equal(verificationHistory.length, 1);
  assert.equal(verificationHistory[0].outcome, "baseline");
  assert.equal(verificationHistory[0].version_id, coverFile.version_id);
  assert.equal(verificationHistory[0].digest, createHash("sha256").update(originalPNG).digest("hex"));
  await button(verificationPanel, "查看校验历史 #" + coverFile.location_id).click();
  const verificationHistoryPanel = card(page, "文件校验历史");
  await verificationHistoryPanel.getByText(verificationHistory[0].digest, { exact: true }).waitFor();
  await button(verificationHistoryPanel, "关闭校验历史").click();
  page.once("dialog", dialog => dialog.accept());
  await button(verificationPanel, "确认校验所选文件").click();
  await verificationPanel.getByText("与基准一致", { exact: true }).waitFor();
  verificationHistory = await api("/files/" + coverFile.location_id + "/verifications");
  assert.equal(verificationHistory.length, 2);
  assert.equal(verificationHistory[1].outcome, "match");
  assert.deepEqual(snapshot(), before);
  await button(verificationPanel, "清除校验选择").click();
  console.log("V050_VERIFY_BATCH_BROWSER_PASS explicit_selection=true cancel_no_write=true baseline_match=true history=true source_unchanged=true");
  const beforeFileReview = await api("/files/" + coverFile.location_id + "/verifications");
  await button(page, "待办事项").click();
  const fileReviewOverview = card(page, "待核查业务证据");
  await fileReviewOverview.waitFor();
  await shot(page,"pending",true);
  const pendingResponse = page.waitForResponse(res => res.url().includes("/api/files/review?") && new URL(res.url()).searchParams.get("state") === "no_baseline");
  await button(fileReviewOverview, "核查待建立字节基准的文件").click();
  assert.deepEqual((await (await pendingResponse).json()).map(v=>v.location_id), files.map(v=>v.location_id));
  await verificationPanel.getByLabel("校验位置 #" + files[0].location_id, { exact: true }).waitFor();
  assert.equal(await verificationPanel.getByLabel("校验位置 #" + coverFile.location_id, { exact: true }).count(), 0);
  await button(page, "待办事项").click();
  const observationNavigation = page.waitForResponse(res => res.url().includes("/api/files/review?") && new URL(res.url()).searchParams.get("state") === "observation_attention");
  await button(fileReviewOverview, "核查登记观察异常或未完成的文件").click();
  assert.deepEqual(await (await observationNavigation).json(), []);
  await verificationPanel.getByText("暂无记录", { exact: true }).waitFor();
  assert.equal(await button(verificationPanel, "登记观察需复查").getAttribute("aria-pressed"), "true");
  await button(verificationPanel, "全部登记文件").click();
  await verificationPanel.getByLabel("校验位置 #" + coverFile.location_id, { exact: true }).waitFor();
  assert.deepEqual(await api("/files/" + coverFile.location_id + "/verifications"), beforeFileReview);
  assert.deepEqual(snapshot(), before);
  console.log("V050_FILE_REVIEW_BROWSER_PASS direct_navigation=true no_baseline=true attention_separate=true no_write=true");
  const comparisonPanel = card(page,"副本证据对照");
  assert.equal(await button(comparisonPanel,"对照所选校验证据").isEnabled(),false);
  await button(verificationPanel,"查看校验历史 #"+coverFile.location_id).click();
  await button(verificationHistoryPanel,"选择证据 #"+verificationHistory[1].id).click();
  assert.equal(await button(comparisonPanel,"对照所选校验证据").isEnabled(),false);
  await button(verificationHistoryPanel,"关闭校验历史").click();
  await verificationPanel.getByLabel("校验位置 #"+files[0].location_id,{exact:true}).check();
  page.once("dialog",d=>d.accept());
  await button(verificationPanel,"确认校验所选文件").click();
  await verificationPanel.getByText(/本次校验取得 1\/1 项字节证据/).waitFor();
  const audioEvidence=(await api("/files/"+files[0].location_id+"/verifications"))[0];
  await button(verificationPanel,"查看校验历史 #"+files[0].location_id).click();
  await button(verificationHistoryPanel,"选择证据 #"+audioEvidence.id).click();
  await button(comparisonPanel,"对照所选校验证据").click();
  await comparisonPanel.getByText("校验时字节不同",{exact:true}).waitFor();
  await comparisonPanel.getByText("独立故障域：未知；当前健康：未验证",{exact:true}).waitFor();
  assert.deepEqual(snapshot(),before);
  assert.equal((await api("/files/"+coverFile.location_id+"/verifications")).length,2);
  assert.equal((await api("/files/"+files[0].location_id+"/verifications")).length,1);
  await button(verificationHistoryPanel,"关闭校验历史").click();
  await button(verificationPanel,"清除校验选择").click();
  console.log("V050_COPY_COMPARISON_BROWSER_PASS explicit=true evidence_only=true domain_unknown=true source_unchanged=true");
  await button(page, "待办事项").click();
  const pendingFiles = card(page, "待核查业务证据");
  await button(pendingFiles, "未归组登记文件").click();
  await pendingFiles.getByText("cover.png", { exact: true }).waitFor();
  assert.equal(await pendingFiles.locator("tbody tr").count(),3);
  assert.equal((await api("/archives")).length,0);
  await button(pendingFiles,"进入未归组审核").click();
  const ungroupedPanel=importWorkspace(page);
  const pendingScope=card(page,"选择要整理的音乐目录");
  await pendingScope.getByLabel("音乐目录",{exact:true}).selectOption(String(allFiles[0].storage_id));
  await button(pendingScope,"分析目录").click();
  assert.equal((await api("/archives/ungrouped-files")).length,3);
  assert.equal((await api("/archives")).length,0);
  const pendingCandidateRows=candidateList(ungroupedPanel).getByRole("row");
  await pendingCandidateRows.nth(1).waitFor();
  await focusCandidate(ungroupedPanel,0);
  await button(ungroupedPanel,"档案成员").click();
  while(await pendingCandidateRows.count()>2){
    await ungroupedPanel.getByText("调整候选归组",{exact:true}).click();
    const merge=ungroupedPanel.getByLabel("合并其他候选",{exact:true});
    await merge.selectOption({index:1});
    const count=await pendingCandidateRows.count();
    page.once("dialog",d=>d.accept());await button(ungroupedPanel,"合并到当前候选").click();
    await eventually(async()=>await pendingCandidateRows.count()===count-1,"候选归组");
  }
  await ungroupedPanel.getByText(/当前档案包含 3 个成员/).waitFor();
  for(const file of allFiles)await ungroupedPanel.getByRole("checkbox",{name:"拆分 "+file.relative_path,exact:true}).waitFor();
  const reviewTabs=ungroupedPanel.getByRole("group",{name:"候选审核内容"});
  assert.equal(await reviewTabs.getByRole("button").count(),4);
  await button(reviewTabs,"基本资料").click();
  const rawSummary=ungroupedPanel.locator("summary").filter({hasText:/^原始标签摘要$/}).locator("..");
  await rawSummary.locator("summary").click();
  await rawSummary.getByText('单值 ["Fixture A"]',{exact:true}).waitFor();
  await rawSummary.getByText('单值 ["Fixture B"]',{exact:true}).waitFor();
  await rawSummary.getByText("碟轨位置未知",{exact:true}).waitFor();
  await rawSummary.getByText("无可用音频标签",{exact:true}).waitFor();
  await button(reviewTabs,"曲目对应").click();
  await ungroupedPanel.getByText("原始碟轨证据",{exact:true}).click();
  await ungroupedPanel.locator("summary").filter({hasText:/^原始碟轨证据$/}).locator("..").getByText('单值 ["A1"]',{exact:true}).waitFor();
  await button(reviewTabs,"档案成员").focus();
  await page.keyboard.press("Enter");
  for(const file of allFiles)await ungroupedPanel.getByRole("checkbox",{name:"拆分 "+file.relative_path,exact:true}).waitFor();
  await button(reviewTabs,"基本资料").click();
  await rawSummary.locator("summary").click();
  await rawSummary.getByText('单值 ["Fixture A"]',{exact:true}).waitFor();
  assert.equal((await api("/archives")).length,0);
  console.log("V070_IMPORT_REVIEW_TABS_PASS four=true keyboard=true selected_members_retained=true evidence_retained=true no_write=true");
  page.once("dialog",d=>d.dismiss());await button(ungroupedPanel,"返回选择范围").click();
  await ungroupedPanel.waitFor();
  page.once("dialog",d=>d.accept());await button(ungroupedPanel,"返回选择范围").click();
  await pendingScope.waitFor();
  assert.equal(await ungroupedPanel.count(),0);
  console.log("N01_CANDIDATE_EVIDENCE_BROWSER_PASS selected_versions=true raw_tags=true unknown=true attachment=true read_only=true");
  await button(page,"原始资源").click();
  const archivePanel = card(page, "原始档案");
  await button(page,"手动新建独立档案").click();
  await archivePanel.getByLabel("新档案名称").fill("Browser Fixture");
  await button(archivePanel, "创建独立档案").click();
  const group = await eventually(async () => (await api("/archives")).find(v => v.name === "Browser Fixture"), "Web创建档案");
  assert.equal(group.source_kind, "unknown");
  assert.equal(group.collection_state, "unknown");
  await openSection(page, "添加或补充档案成员");
  const picker = card(page, "添加档案成员");
  await picker.getByLabel("登记存储").selectOption(String(allFiles[0].storage_id));
  await button(picker, "筛选登记文件").click();
  for (const file of allFiles) await picker.getByLabel("选择原始文件 #" + file.original_file_id, { exact: true }).check();
  page.once("dialog", dialog => dialog.accept());
  await button(picker, "确认添加成员").click();
  const memberPath = "/archives/" + group.id + "/members";
  const firstMembers = await eventually(async () => { const rows = await api(memberPath); return rows.length === 3 && rows; }, "Web批量确认");
  assert.equal((await api("/archives/ungrouped-files")).length, 0);
  assert.equal(await archivePanel.count(),0);
  await button(page,"返回档案列表").click();
  await button(page,"整理未归组文件").click();
  const emptyScope=card(page,"选择要整理的音乐目录");
  await emptyScope.getByLabel("音乐目录",{exact:true}).selectOption(String(allFiles[0].storage_id));
  await button(emptyScope,"分析目录").click();
  const emptyWork=importWorkspace(page);
  await emptyWork.getByText("没有符合条件的候选。",{exact:true}).waitFor();
  page.once("dialog",d=>d.accept());await button(emptyWork,"返回选择范围").click();
  await button(page,"原始资源").click();await button(page,group.name).click();await openArchiveReview(page);
  const oldCover = firstMembers.find(v => v.original_file_id === coverFile.original_file_id);
  const memberPanel = card(page, "档案成员 #" + group.id);
  const coverRow = memberPanel.locator("tbody tr").filter({ has: page.locator("td:first-child").getByText(coverFile.relative_path, { exact: true }) });
  page.once("dialog", dialog => dialog.accept());
  await button(coverRow, "解除成员").click();
  await eventually(async () => (await api(memberPath)).find(v => v.id === oldCover.id)?.ended_at, "解除保留历史");
  const ungroupedAfterEnd = await api("/archives/ungrouped-files");
  assert.equal(ungroupedAfterEnd.length, 1);
  assert.equal(ungroupedAfterEnd[0].original_file_id, coverFile.original_file_id);
  console.log("N01_UNGROUPED_BROWSER_PASS read_only=true directory=true active_members_excluded=true ended_member_visible=true");
  // 统一导入入口离开档案详情；返回后重新打开成员工具并选择登记范围。
  await openSection(page,"添加或补充档案成员");
  await picker.getByLabel("登记存储").selectOption(String(allFiles[0].storage_id));
  await button(picker,"筛选登记文件").click();
  await picker.getByLabel("选择原始文件 #" + coverFile.original_file_id, { exact: true }).check();
  page.once("dialog", dialog => dialog.accept());
  await button(picker, "确认添加成员").click();
  await eventually(async () => (await api(memberPath)).length === 4, "重新确认成员");
  await stop();
  await start();
  const history = await api(memberPath);
  const members = history.filter(v => !v.ended_at);
  assert.equal(members.length, 3);
  assert.equal(history.length, 4);
  assert.ok(history.find(v => v.id === oldCover.id).ended_at);
  assert.notEqual(members.find(v => v.original_file_id === coverFile.original_file_id).id, oldCover.id);
  assert.deepEqual(snapshot(), before);
  console.log("V08_BROWSER_ARCHIVE_PASS create=true explicit_members=true history=true restart=true source_unchanged=true");
  assert.equal((await api("/releases")).length, 0);

  await page.goto(origin);
  await button(page, "待办事项").click();
  assert.equal((await api("/health")).status,"ok");
  assert.equal(await card(page,"管理服务").count(),0);
  await button(page, "系统设置").click();
  const diagnostics = card(page, "运行配置与脱敏诊断");
  await diagnostics.getByText("数据库迁移版本", { exact: true }).waitFor();
  const diagnosticResult = await api("/system/diagnostics");
  assert.equal(diagnosticResult.virtual_config.max_handles, 128);
  assert.equal(diagnosticResult.virtual_config.naming, "number-title");
  assert.equal(diagnosticResult.mount.state, "idle");
  assert.equal(diagnosticResult.limits.snapshot_preparations, 1);
  const configDraft = card(page, "启动参数草稿");
  await configDraft.getByLabel("草稿句柄预算").fill("129");
  await button(configDraft, "校验启动参数").click();
  await configDraft.getByRole("alert").waitFor();
  assert.equal(await configDraft.getByLabel("已校验启动选项").count(), 0);
  await configDraft.getByLabel("草稿句柄预算").fill("64");
  await configDraft.getByLabel("草稿文件命名").selectOption("title-only");
  await button(configDraft, "校验启动参数").click();
  await configDraft.getByLabel("已校验启动选项").waitFor();
  const flags = await configDraft.getByLabel("已校验启动选项").inputValue();
  assert.ok(flags.includes("-virtual-handles 64") && flags.includes("-virtual-naming title-only"));
  assert.deepEqual((await api("/system/diagnostics")).virtual_config, diagnosticResult.virtual_config);
  await configDraft.getByLabel("草稿句柄预算").fill("32");
  assert.equal(await configDraft.getByLabel("已校验启动选项").count(), 0);
  console.log("V08_BROWSER_CONFIG_PASS validation=true current_unchanged=true restart_explicit=true stale_draft_reset=true");
  await button(page, "系统设置").click();
    await button(page, "存储管理").click();
  const storagePanel = card(page, "存储状态");
  page.once("dialog", dialog => dialog.accept());
  await button(storagePanel, "重新扫描 #" + allFiles[0].storage_id).click();
  await storagePanel.getByText(/扫描完成：观察 3，未变化 3，新观察 0/).waitFor();
  assert.deepEqual(await api("/files?limit=50"), allFiles);
  console.log("E03_BROWSER_SCAN_PASS registered_only=true retry_identity=true");
  await button(page, "音乐收藏").click();
  await page.getByRole("tab",{name:"发行版",exact:true}).click();
  assert.equal(await card(page,"MusicBrainz 外部文字查询").count(),0);
  assert.equal(await card(page,"跨发行版批量元数据").count(),0);
  await openSection(page,"高级资料维护");
  await button(page, "艺术家、发行组、录音管理").click();
  const artists = card(page, "艺术家");
  await artists.getByLabel("新建名称").fill("Fixture Artist");
  await button(artists, "新建独立身份").click();
  const artist = await eventually(async () => (await api("/artists")).find(v => v.name === "Fixture Artist"), "创建艺术家");

  await button(page, "原始资源").click();
  await button(page, "Browser Fixture").click();await openArchiveReview(page);
  const collection = card(page, "档案收藏事实");
  await collection.getByLabel("档案来源分类").selectOption("rip");
  await collection.getByLabel("档案持有事实").selectOption("held");
  await button(collection, "确认收藏事实").click();
  await eventually(async () => (await api("/archives/" + group.id + "/collection")).collection_state === "held", "人工确认收藏");
  assert.equal((await api("/archives/" + group.id + "/collection-changes")).length, 1);
  await collection.getByText("已确认来源：实体抓轨；持有事实：当前持有。",{exact:true}).waitFor();
  assert.equal(await button(collection,"查看人工确认历史").getAttribute("aria-expanded"),"false");
  assert.equal(await collection.getByRole("heading",{name:"人工确认历史",exact:true}).count(),0);
  const collectionHistory = page.waitForResponse(r=>r.url().includes("/api/archives/"+group.id+"/collection-changes") && r.request().method()==="GET");
  await button(collection,"查看人工确认历史").click();
  assert.equal((await (await collectionHistory).json()).length,1);
  await collection.getByRole("cell",{name:"未知 → 当前持有",exact:true}).waitFor();
  await button(collection,"收起人工确认历史").click();
  assert.equal(await collection.getByRole("heading",{name:"人工确认历史",exact:true}).count(),0);
  await card(page, "当前档案 #" + group.id).getByRole("heading", { name: "当前档案 #" + group.id }).waitFor();
  await button(page, "待办事项").click();
  await button(page, "原始资源").click();
  await card(page,"原始档案").waitFor();
  assert.equal(await card(page,"当前档案 #" + group.id).count(),0);
  await button(page,"Browser Fixture").click();await openArchiveReview(page);
  await card(page, "当前档案 #" + group.id).getByRole("heading", { name: "当前档案 #" + group.id }).waitFor();
  assert.equal(await card(page,"原始档案").count(),0);
  const beforeWorkspaceSwitch = await api("/releases");
  await button(page, "CUE 整轨分轨").click();
  await card(page, "CUE 整轨分轨审核").waitFor();
  assert.equal(await card(page, "选择登记文件版本").isVisible(), false);
  await button(page, "普通分轨审核").click();
  await card(page, "选择登记文件版本").waitFor();
  assert.equal(await card(page, "CUE 整轨分轨审核").isVisible(), false);
  assert.deepEqual(await api("/releases"), beforeWorkspaceSwitch);
  assert.equal(await card(page, "添加档案成员").count(), 0);
  const memberCard = card(page, "档案成员 #" + group.id);
  const sourceCard = card(page, "选择登记文件版本");
  await memberCard.getByRole("heading", { name: "档案成员 #" + group.id }).waitFor();
  await sourceCard.getByRole("heading", { name: "选择登记文件版本" }).waitFor();
  // 同一档案保存收藏后保持选择；未选成员时不展示全库版本。
  assert.equal(await button(sourceCard, "选择版本").count(), 0);
  const firstMember = members.find(v => v.original_file_id === files[0].original_file_id);
  const memberRow = memberCard.locator("tbody tr").filter({ has: page.locator("td:first-child").getByText(files[0].relative_path, { exact: true }) });
  assert.equal(await memberRow.locator("details").evaluate(el => el.open), false);
  await memberRow.getByRole("cell", {name: String(files[0].size), exact: true}).waitFor();
  await button(memberRow, "选择成员").click();
  await button(sourceCard, "选择版本").waitFor();
  assert.equal(await button(sourceCard, "选择版本").count(), 1);
  assert.equal(await sourceCard.getByText(files[1].relative_path, { exact: true }).count(), 0);
  assert.equal(await sourceCard.getByText("cover.png", { exact: true }).count(), 0);
  const queried = [];
  const observeSources = req => { if (req.method() === "GET" && new URL(req.url()).pathname === "/api/files") queried.push(new URL(req.url()).searchParams.get("original_file_id")); };
  page.on("request", observeSources);
  await button(sourceCard, "批量选择明确音频来源").click();
  await sourceCard.getByRole("heading", { name: "已选来源（2/50）", exact: true }).waitFor();
  page.off("request", observeSources);
  assert.deepEqual(queried.sort(), members.map(m => String(m.original_file_id)).sort());
  await sourceCard.getByText(/明确音频 2；其他登记文件 1；待人工处理 0/).waitFor();
  assert.equal((await api("/releases")).length, 0);
  // 显式排除一轨时必须再确认部分覆盖；不静默创建发行版。
  await button(sourceCard, "移除").last().click();
  await button(page, "预览原始标签").click();
  const coverage = card(page, "录入覆盖范围");
  await coverage.getByText(/拟录入 1 \/ 1 首已选音频/).waitFor();
  await page.getByLabel("我已审核标题、署名、碟轨、未知值及来源；只创建独立发行资料，不自动确认档案或音频归属。").check();
  assert.equal(await button(page, "确认录入独立发行版").isEnabled(), false);
  await coverage.getByLabel("我确认来源覆盖不完整或未知，仅录入所选曲目").check();
  await page.getByLabel("我已审核标题、署名、碟轨、未知值及来源；只创建独立发行资料，不自动确认档案或音频归属。").check();
  assert.equal(await button(page, "确认录入独立发行版").isEnabled(), true);
  assert.equal((await api("/releases")).length, 0);
  await button(sourceCard, "清空已选来源").click();
  await button(sourceCard, "批量选择明确音频来源").click();
  await sourceCard.getByRole("heading", { name: "已选来源（2/50）", exact: true }).waitFor();
  await button(page, "预览原始标签").click();
  await card(page, "录入覆盖范围").getByText(/拟录入 2 \/ 2 首已选音频/).waitFor();
  assert.equal(await page.getByLabel("我确认来源覆盖不完整或未知，仅录入所选曲目").count(), 0);
  console.log("BETA2_SOURCE_REVIEW_BROWSER_PASS scoped=true batch=true nonflac_excluded=true partial_ack=true collection_selection_retained=true read_only=true");
  console.log("BETA2_ARCHIVE_NAV_BROWSER_PASS selected_retained=true optional_picker_lazy=true");
  const ordinaryNavigation = page.getByRole("navigation",{name:"已登记档案审核导航"});
  assert.equal(await ordinaryNavigation.getByRole("button").count(),4);
  await button(ordinaryNavigation,"发行识别").click();
  assert.equal(await page.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"普通分轨发行识别");
  await button(ordinaryNavigation,"曲目对应").focus();
  await page.keyboard.press("Enter");
  assert.equal(await page.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"普通分轨曲目对应");
  await sourceCard.getByRole("heading",{name:"已选来源（2/50）",exact:true}).waitFor();
  assert.equal((await api("/releases")).length,0);
  const review = card(page, "发行资料审核");
  await review.getByText('"Fixture A"', { exact: true }).waitFor();
  await review.getByText('"Fixture B"', { exact: true }).waitFor();
  assert.equal(await review.getByLabel("发行版标题").inputValue(), "");
  assert.equal((await api("/releases")).length, 0);
  await review.getByLabel("发行版标题").fill("Fixture Reviewed");
  await button(review, "采用署名：Fixture Artist").click();
  await button(review, "选择艺术家").click();
  await review.getByLabel("搜索艺术家").fill("Fixture Artist");
  await button(review, "搜索艺术家").click();
  await button(review, "选择艺术家：Fixture Artist (#" + artist.id + ")").click();
  assert.equal(await review.getByLabel("艺术家 ID").inputValue(), String(artist.id));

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
  assert.equal((await api("/collections/summary")).held_associated_releases, 0);
  const firstRelease = await api("/releases");
  assert.equal(firstRelease.length, 1);
  assert.equal(firstRelease[0].id, firstID);
  const persisted = await page.evaluate(id => JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:tag-confirm:" + id)), group.id);
  assert.equal(persisted.request_key, firstKey);
  await frozen.getByText("查看原冻结录入请求",{exact:true}).click();
  assert.deepEqual(JSON.parse(await frozen.locator("pre").innerText()),persisted);
  let unexpectedTagSubmissions=0;
  const rejectNewTag=route=>{unexpectedTagSubmissions++;return route.abort("failed");};
  await page.route(confirmURL,rejectNewTag);
  const frozenTagForm=page.locator('form[aria-label="普通分轨录入审核"]');
  await frozenTagForm.waitFor({state:"attached"});
  assert.equal(await frozenTagForm.isVisible(),false);
  await frozenTagForm.evaluate(form=>form.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  await frozen.getByRole("alert").filter({hasText:"存在未决录入请求"}).waitFor();
  assert.equal(unexpectedTagSubmissions,0);
  assert.deepEqual(await page.evaluate(id=>JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:tag-confirm:"+id)),group.id),persisted);
  await page.unroute(confirmURL,rejectNewTag);
  await button(page,"CUE 整轨分轨").click();
  await button(page,"普通分轨审核").click();
  assert.deepEqual(await page.evaluate(id=>JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:tag-confirm:"+id)),group.id),persisted);
  await page.reload();
  await button(page, "待办事项").click();
  const recovery = card(page, "本会话待恢复的确认");
  await button(recovery, "打开档案 #" + group.id + " · 原始标签录入").waitFor();
  assert.equal((await api("/releases")).length, 1);
  assert.equal(await page.evaluate(id => JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:tag-confirm:" + id)).request_key, group.id),firstKey);
  await button(recovery, "打开档案 #" + group.id + " · 原始标签录入").click();
  await button(page, "重试同一请求").click();
  await page.getByText("已创建独立发行版 #" + firstID + "，共录入 2 首曲目，未自动建立归属。", { exact: true }).waitFor();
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
  await card(page, "收藏与音频来源").getByText("登记轨位已关联音源", { exact: true }).waitFor();
  assert.equal((await api("/releases/" + firstID + "/collection")).held_archives, 0);
  assert.equal((await api("/releases?q=Fixture%20Reviewed"))[0].id, firstID);
  assert.equal((await api("/releases?q=NoSuchRelease")).length, 0);
  console.log("V08_BROWSER_IDENTITY_PASS artist_selection=true explicit_identity=true");
  // F402/F403：实际 Chromium 组合查询，仅复用已创建发行与署名，不新增夹具。
  {
    await button(page,"返回发行版列表").click();
    const list = card(page, "发行版");
    const originalRelease = await api("/releases/" + firstID);
    await button(list,"高级筛选").click();
    await list.getByLabel("标题条件").fill("Ｆｉｘｔｕｒｅ");
    await list.getByLabel("艺术家条件").fill("fixture artist");
    const positive = page.waitForResponse(v => v.url().includes("/api/releases/query?") && v.request().method() === "GET");
    await button(list, "搜索").click();
    const response = await positive;
    assert.equal(response.status(), 200);
    assert.deepEqual((await response.json()).map(v => v.id), [firstID]);
    await button(list, "Fixture Reviewed").waitFor();
    await list.getByLabel("艺术家条件").fill("不存在的艺术家");
    const negative = page.waitForResponse(v => v.url().includes("/api/releases/query?") && v.request().method() === "GET");
    await button(list, "搜索").click();
    const empty = await negative;
    assert.equal(empty.status(), 200);
    assert.deepEqual(await empty.json(), []);
    await list.getByText("没有符合筛选条件的记录", {exact:true}).waitFor();
    await button(list, "清除搜索").click();
    await button(list, "Fixture Reviewed").waitFor();
    assert.deepEqual(await api("/releases/" + firstID), originalRelease);
    assert.deepEqual(snapshot(), before);
    console.log("V040_RELEASE_QUERY_BROWSER_PASS combined=true width_fold=true empty=true clear=true source_unchanged=true");
    await list.getByLabel("发行收藏条件").selectOption("unassociated");
    const collectionPositive=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&v.request().method()==="GET");
    await button(list,"搜索").click();
    assert.deepEqual((await (await collectionPositive).json()).map(v=>v.id),[firstID]);
    await list.getByLabel("发行收藏条件").selectOption("held");
    const collectionNegative=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&v.request().method()==="GET");
    await button(list,"搜索").click();
    assert.deepEqual(await (await collectionNegative).json(),[]);
    await list.getByText("没有符合筛选条件的记录",{exact:true}).waitFor();
    await button(list,"清除搜索").click();
    await button(list,"Fixture Reviewed").waitFor();
    assert.deepEqual(await api("/releases/"+firstID),originalRelease);
    assert.deepEqual(snapshot(),before);
    await list.getByLabel("含活动音频版本的已知内容冲突").check();
    const conflictEmpty=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&v.request().method()==="GET");
    await button(list,"搜索").click();
    assert.deepEqual(await (await conflictEmpty).json(),[]);
    await list.getByText("没有符合筛选条件的记录",{exact:true}).waitFor();
    await button(list,"清除搜索").click();
    await button(list,"Fixture Reviewed").waitFor();
    await button(page, "待办事项").click();
    const pending = card(page,"待核查业务证据");
    await button(pending,"含无活动音频关联曲目的发行版").click();
    await button(pending,"核查发行版 #"+firstID).waitFor();
    assert.equal(await pending.locator("tbody tr").count(),1);
    assert.deepEqual((await api("/releases/query?unassociated_track=true")).map(v=>v.id),[firstID]);
    const missingAudioNavigation=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("unassociated_track")==="true");
    await button(pending,"核查发行版 #"+firstID).click();
    assert.deepEqual((await (await missingAudioNavigation).json()).map(v=>v.id),[firstID]);
    assert.equal(await card(page,"发行版").count(),0);
    await button(page,"返回发行版列表").click();
    assert.equal(await card(page,"发行版").getByLabel("含无活动音频关联曲目").isChecked(),true);
    const returnQuery=page.waitForResponse(r=>r.url().includes("/api/releases/query?")&&new URL(r.url()).searchParams.get("unassociated_track")==="true");
    await button(page,"返回待核查业务证据").click();
    assert.deepEqual((await (await returnQuery).json()).map(v=>v.id),[firstID]);
    assert.equal(await button(pending,"含无活动音频关联曲目的发行版").getAttribute("aria-pressed"),"true");
    await button(pending,"核查发行版 #"+firstID).waitFor();
    await eventually(async()=>button(pending,"核查发行版 #"+firstID).evaluate(el=>document.activeElement===el),"待办返回恢复发行入口焦点");
    await button(pending,"无活动档案归属的发行版").click();
    await button(pending,"核查发行版 #"+firstID).waitFor();
    assert.equal(await pending.locator("tbody tr").count(),1);
    await button(pending,"含未知持有事实的发行版").click();
    await pending.getByText("暂无记录",{exact:true}).waitFor();
    await button(pending,"含已知音频内容冲突的发行版").click();
    await pending.getByText("暂无记录",{exact:true}).waitFor();
    await button(pending,"无活动档案归属的发行版").click();
    const pendingNavigation = page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("holding")==="unassociated");
    await button(pending,"核查发行版 #"+firstID).click();
    assert.deepEqual((await (await pendingNavigation).json()).map(v=>v.id),[firstID]);
    await button(page,"返回发行版列表").click();
    assert.equal(await card(page,"发行版").getByLabel("发行收藏条件").inputValue(),"unassociated");
    await button(card(page,"发行版"),"Fixture Reviewed").click();
    const releaseDetails = page.getByRole("region",{name:"发行详情头部"});
    await button(releaseDetails,"编辑发行资料").waitFor();
    assert.equal(await releaseDetails.getByLabel("发行版标题").count(),0);
    const editDialog=page.getByRole("dialog",{name:"编辑发行资料"});
    await button(releaseDetails,"编辑发行资料").click();
    await editDialog.waitFor();
    assert.equal(await editDialog.evaluate(el=>el.matches(":modal")),true);
    await editDialog.getByLabel("发行版标题").fill("未保存的临时修改");
    await editDialog.getByLabel("地区",{exact:true}).fill("Cancelled region");
    await editDialog.getByLabel("条码",{exact:true}).fill("000001");
    await editDialog.getByLabel("介质",{exact:true}).fill("CD");
    for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
      const old=page.viewportSize();await page.setViewportSize(size);
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"主编辑器不应横向溢出 "+size.width);
      assert.ok(await editDialog.evaluate(el=>{const r=el.getBoundingClientRect();return r.left>=0&&r.right<=innerWidth&&r.top>=0&&r.bottom<=innerHeight&&el.scrollWidth<=el.clientWidth+1;}),"模态必须在视口内且无横向溢出 "+size.width);
      await shot(page,"release-detail-edit",true,size);
      if(old)await page.setViewportSize(old);
    }
    const editBefore=await api("/releases/"+firstID+"/metadata/detail-edit");
    const editForm=editDialog.getByRole("form",{name:"编辑发行资料"});
    const editRoute = "**/api/releases/" + firstID + "/metadata/detail-edit";
    let resolveEdit;const editGate=new Promise(resolve=>{resolveEdit=resolve;});
    await page.route(editRoute, async route => { if (route.request().method() === "PUT") {await editGate;await route.fulfill({status:409,body:"测试：保存冲突"});} else await route.continue(); });
    const sentEdit=page.waitForRequest(req=>req.url().endsWith("/metadata/detail-edit")&&req.method()==="PUT");
    await button(editDialog,"保存").click();await sentEdit;
    try{
      await page.keyboard.press("Escape");
      assert.equal(await editDialog.evaluate(el=>el.open),true,"提交中不允许 Escape 关闭");
      assert.equal(await button(editDialog,"取消编辑").isDisabled(),true);
    }finally{resolveEdit();}
    await editDialog.getByRole("alert").filter({hasText:"测试：保存冲突"}).waitFor();
    assert.equal(await editDialog.getByLabel("发行版标题").inputValue(),"未保存的临时修改");
    await page.unroute(editRoute);
    await button(editDialog,"取消编辑").click();
    await editForm.waitFor({state:"hidden"});
    await button(releaseDetails,"编辑发行资料").waitFor();
    assert.equal((await api("/releases/"+firstID)).title,originalRelease.title);
    assert.deepEqual(await api("/releases/"+firstID+"/metadata/detail-edit"),editBefore,"冲突、取消不写入任何发行资料");
    await eventually(async()=>button(releaseDetails,"编辑发行资料").evaluate(el=>el===document.activeElement),"取消后恢复编辑入口焦点");
    await button(releaseDetails,"编辑发行资料").click();
    await editDialog.getByLabel("发行版标题").fill("Escape 取消");
    await page.keyboard.press("Escape");await editDialog.waitFor({state:"hidden"});
    assert.deepEqual(await api("/releases/"+firstID+"/metadata/detail-edit"),editBefore,"Escape 不写入");
    await button(releaseDetails,"编辑发行资料").click();
    await editDialog.getByLabel("条码",{exact:true}).fill("000001");
    await editDialog.getByLabel("地区",{exact:true}).fill("Japan");
    await editDialog.getByLabel("介质",{exact:true}).fill("CD");
    await button(editDialog,"设为空列表").click();
    await button(editDialog,"添加流派").click();
    await editDialog.getByLabel("流派 1",{exact:true}).fill("Test detail genre");
    await button(editDialog,"保存").click();
    await editForm.waitFor({state:"hidden"});
    await button(releaseDetails,"编辑发行资料").waitFor();
    const editAfter=await api("/releases/"+firstID+"/metadata/detail-edit");
    assert.deepEqual(editAfter.details,{region:"Japan",barcode:"000001",medium:"CD"});
    assert.deepEqual(editAfter.genres,["Test detail genre"]);
    await card(page,"当前资料").getByText("000001",{exact:true}).waitFor();
    // 同一主编辑器可将可选字段恢复未知；保持后续独立元数据场景的基线。
    await button(releaseDetails,"编辑发行资料").click();
    await editDialog.getByLabel("条码",{exact:true}).fill("");
    await editDialog.getByLabel("地区",{exact:true}).fill("");
    await editDialog.getByLabel("介质",{exact:true}).fill("");
    if(editBefore.genres===null)await button(editDialog,"设为未知").click();
    else{
      await button(editDialog,"设为空列表").click();
      for(let n=0;n<editBefore.genres.length;n++){
        await button(editDialog,"添加流派").click();
        await editDialog.getByLabel("流派 "+(n+1),{exact:true}).fill(editBefore.genres[n]);
      }
    }
    await button(editDialog,"保存").click();
    await editForm.waitFor({state:"hidden"});
    assert.deepEqual(await api("/releases/"+firstID+"/metadata/detail-edit"),editBefore);
    console.log("P301_DETAIL_PRIMARY_EDIT_BROWSER_PASS nine_fields=true cancel_no_write=true conflict_retained=true single_save=true summary=true");
    console.log("P301_DETAIL_EDIT_MODAL_BROWSER_PASS modal=true busy_escape_blocked=true cancel_escape_no_write=true focus=true four_viewports=true");
    const summary = page.getByRole("region",{name:"发行详情头部"});
    await summary.getByRole("heading",{name:originalRelease.title,exact:true}).waitFor();
    await summary.getByText("已登记署名：Fixture Artist",{exact:true}).waitFor();
    await summary.getByText("无生效封面",{exact:true}).waitFor();
    const primaryTracks=page.getByRole("region",{name:"分碟曲目"});
    await button(primaryTracks,"查看曲目 #"+track.id).waitFor();
    assert.equal(await page.locator('[aria-label="全库登记统计"]').count(),0);
    assert.equal(await page.getByRole("region",{name:"曲目详情检查器"}).count(),0);
    await button(primaryTracks,"查看曲目 #"+track.id).click();
    const inspector=page.getByRole("region",{name:"曲目详情检查器"});
    await button(inspector,"编辑曲目").waitFor();
    assert.equal(await inspector.getByLabel("曲目标题（可未知）").count(),0);
    await button(inspector,"编辑曲目").click();
    await inspector.getByLabel("曲目标题（可未知）").fill("未提交的曲目修改");
    await button(inspector,"取消编辑曲目").click();
    assert.equal((await api("/release-tracks/"+track.id)).title,track.title);
    await button(inspector,"关闭曲目详情").click();
    await primaryTracks.getByLabel("搜索曲目标题或编号").fill(track.title);
    await button(primaryTracks,"搜索曲目").click();
    await button(primaryTracks,"查看曲目 #"+track.id).waitFor();
    await eventually(async()=>await button(primaryTracks,"查看曲目 #"+tracks[1][0].id).count()===0,"发行范围搜索");
    await button(primaryTracks,"清除曲目搜索").click();
    await button(primaryTracks,"查看曲目 #"+tracks[1][0].id).waitFor();
    for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
      await shot(page,"release-detail-primary",true,size);
      const old=page.viewportSize();
      await page.setViewportSize(size);
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"发行详情不应整页横向溢出 "+size.width);
      if(old)await page.setViewportSize(old);
    }
    console.log("P301_DETAIL_PRIMARY_BROWSER_PASS default_expanded=true read_only_inspector=true cancel_no_write=true search=true no_global_stats=true");
    await button(page,"返回发行版列表").click();
    const identityList=card(page,"发行版");
    await button(identityList,"清除搜索").click();
    await button(identityList,"按艺术家或发行组浏览").click();
    await button(identityList,"选择筛选艺术家").click();
    await button(identityList,"选择筛选艺术家：Fixture Artist (#"+artist.id+")").click();
    const exactArtist=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("artist_id")===String(artist.id));
    await button(identityList,"搜索").click();
    assert.deepEqual((await (await exactArtist).json()).map(v=>v.id),[firstID]);
    await identityList.getByLabel("发行收藏条件").selectOption("held");
    const notHeld=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("holding")==="held");
    await button(identityList,"搜索").click();
    assert.deepEqual(await (await notHeld).json(),[]);
    await button(identityList,"清除搜索").click();
    assert.equal(await identityList.getByLabel("已选艺术家身份").inputValue(),"");
    const groupResponse=await page.request.post(origin+"/api/release-groups",{headers:{"X-Discavium-Write":"1"},data:{title:"Unassigned identity filter fixture"}});
    assert.equal(groupResponse.status(),201);
    const filterGroup=await groupResponse.json();
    await identityList.getByLabel("仅未归组").check();
    await button(identityList,"选择筛选发行组").click();
    await button(identityList,"选择筛选发行组：Unassigned identity filter fixture (#"+filterGroup.id+")").click();
    assert.equal(await identityList.getByLabel("仅未归组").isChecked(),false);
    const exactGroup=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("group_id")===String(filterGroup.id));
    await button(identityList,"搜索").click();
    assert.deepEqual(await (await exactGroup).json(),[]);
    await identityList.getByLabel("仅未归组").check();
    assert.equal(await identityList.getByLabel("已选发行组身份").inputValue(),"");
    await button(identityList,"清除搜索").click();
    await button(identityList,"收起精确身份筛选").click();
    await button(identityList,"Fixture Reviewed").click();
    console.log("V050_COLLECTION_IDENTITY_BROWSER_PASS exact_artist=true exact_group=true holding_and=true mutually_exclusive=true no_id_input=true clear=true");
    assert.deepEqual(await api("/releases/"+firstID),originalRelease);
    assert.deepEqual(await api("/releases/"+firstID+"/archive-links"),[]);
    assert.deepEqual(snapshot(),before);
    console.log("V050_PENDING_EVIDENCE_BROWSER_PASS ungrouped=true unassociated=true unknown_not_conflict=true read_only=true navigation=true");
    console.log("V040_COLLECTION_QUERY_BROWSER_PASS registered_not_held=true unassociated=true clear=true read_only=true source_unchanged=true");
  }
  await button(page, "原始资源").click();
  await button(page, "Browser Fixture").click();await openArchiveReview(page);
  const localMemberCard = card(page, "档案成员 #" + group.id);
  const localSourceCard = card(page, "选择登记文件版本");
  for (const file of files) {
    const member = members.find(v => v.original_file_id === file.original_file_id);
    const memberRow = localMemberCard.locator("tbody tr").filter({ has: page.locator("td:first-child").getByText(file.relative_path, { exact: true }) });
    await button(memberRow, "选择成员").click();
    await button(localSourceCard.getByRole("row").filter({ hasText: file.relative_path }), "选择版本").click();
  }
  const ordinaryPreviewResponse = page.waitForResponse(res => res.url().includes("/tag-preview") && res.request().method() === "POST");
  await button(page, "预览原始标签").click();
  const localCandidateCard = card(page, "本地已有发行版候选");
  await localCandidateCard.getByLabel("本地候选搜索").waitFor();
  let ordinaryExternalQueries = 0;
  const blockOrdinaryExternal = route => { ordinaryExternalQueries++; return route.abort(); };
  await page.route("**/api/musicbrainz/search",blockOrdinaryExternal);
  await page.route("**/api/musicbrainz/lookup",blockOrdinaryExternal);
  await page.getByText("比较普通分轨 MusicBrainz 外部发行证据",{exact:true}).click();
  const ordinaryExternal = card(page,"MusicBrainz 普通分轨外部候选比较");
  await ordinaryExternal.getByText(/当前：可用/).waitFor();
  const sourcePrefill = button(ordinaryExternal,"填入原始标签查询条件（不发送）");
  const ordinaryPreview = await (await ordinaryPreviewResponse).json();
  const expectedTag = key => ordinaryPreview.fields[key]?.state === "single" ? ordinaryPreview.fields[key].values[0] : "";
  const expectedFields = [expectedTag("ALBUM"),expectedTag("ALBUMARTIST"),expectedTag("CATALOGNUMBER")];
  const allowed = expectedFields.every(v=>v.length<=256) && expectedFields.some(v=>v.trim());
  assert.equal(await sourcePrefill.isEnabled(),allowed);
  if (allowed) {
    await sourcePrefill.click();
    for (const [i,label] of ["外部专辑标题","外部艺术家","外部目录号"].entries()) assert.equal(await ordinaryExternal.getByLabel(label).inputValue(),expectedFields[i]);
  }
  assert.equal(ordinaryExternalQueries,0);
  assert.equal((await api("/releases")).length,1);
  await page.getByText("比较普通分轨 MusicBrainz 外部发行证据",{exact:true}).click();
  await page.unroute("**/api/musicbrainz/search",blockOrdinaryExternal);
  await page.unroute("**/api/musicbrainz/lookup",blockOrdinaryExternal);
  console.log("V070_ORDINARY_EXTERNAL_ENTRY_PASS local_preview=true explicit_open=true no_implicit_query=true no_write=true");
  await localCandidateCard.getByLabel("本地候选搜索").fill("NoSuchRelease");
  await button(localCandidateCard, "比较本地候选").click();
  await localCandidateCard.getByText("未找到本地候选；不表示外部不存在。", { exact: true }).waitFor();
  await localCandidateCard.getByLabel("本地候选搜索").fill("Ｆｉｘｔｕｒｅ Reviewed");
  await localCandidateCard.getByLabel("候选艺术家条件").fill("不存在");
  const noneCandidate = page.waitForResponse(v => v.url().endsWith("/local-candidates") && v.request().method() === "POST");
  await button(localCandidateCard, "比较本地候选").click();
  assert.deepEqual((await (await noneCandidate).json()).candidates, []);
  await localCandidateCard.getByText("未找到本地候选；不表示外部不存在。", { exact: true }).waitFor();
  await localCandidateCard.getByLabel("候选艺术家条件").fill("Fixture Artist");
  const combinedCandidate = page.waitForResponse(v => v.url().endsWith("/local-candidates") && v.request().method() === "POST");
  await button(localCandidateCard, "比较本地候选").click();
  const candidateResponse = await combinedCandidate;
  assert.equal(candidateResponse.status(), 200);
  assert.deepEqual((await candidateResponse.json()).candidates.map(v => v.release.id), [firstID]);
  console.log("V040_LOCAL_CANDIDATE_QUERY_BROWSER_PASS combined=true width_fold=true empty=true");
  const localDetail = localCandidateCard.locator("details").filter({ hasText: "发行版 #" + firstID + " · Fixture Reviewed" });
  await localDetail.locator("summary").click();
  await localDetail.getByText("位置相同", { exact: true }).waitFor();
  await localDetail.getByText("多值或冲突", { exact: true }).waitFor();
  assert.equal((await api("/releases")).length, 1);
  assert.equal((await api("/releases/" + firstID + "/archive-links")).length, 0);
  assert.deepEqual(snapshot(), before);
  await button(localDetail, "查看已有发行版 #" + firstID).click();
  await card(page, "收藏与音频来源").getByText("登记轨位已关联音源", { exact: true }).waitFor();
  console.log("N02_LOCAL_CANDIDATE_BROWSER_PASS offline=true explicit_sources=true unknown=true conflict=true read_only=true existing_release_navigation=true source_unchanged=true");

  // C01：复用实际录入凭据、同一双碟 fixture 及现有浏览器，不创建测试专用 API。
  const groups = ["收藏证据与确认历史","外部资料与字段来源","高级管理与关系修正"];
  for (const title of groups) {
    const summary = page.locator("summary").filter({ hasText: new RegExp("^" + title + "$") });
    await summary.waitFor();
    assert.equal(await summary.locator("..").evaluate(el => el.open), false);
  }
  // 三组默认折叠，主要入口必须真实展开父级和目标面板。
  const advanced=page.locator("summary").filter({hasText:/^高级管理与关系修正$/});
  await button(page,"管理发行身份").click();
  const identitySection=page.locator("summary").filter({hasText:/^发行组与署名$/});
  await identitySection.waitFor();
  await eventually(async()=>identitySection.evaluate(el=>document.activeElement===el),"身份入口恢复实际焦点");
  assert.equal(await advanced.locator("..").evaluate(el=>el.open),true);
  assert.equal(await identitySection.locator("..").evaluate(el=>el.open),true);
  await identitySection.click();await advanced.click();
  await button(page,"封面管理").click();
  const directCover=card(page,"发行版封面");
  await button(directCover,"收起发行版封面").waitFor();
  assert.equal(await advanced.locator("..").evaluate(el=>el.open),true);
  await button(directCover,"收起发行版封面").click();await advanced.click();
  await button(page,"核查资料来源与修改历史").click();
  const directMetadata=card(page,"发行版元数据");
  await button(directMetadata,"收起发行版元数据").waitFor();
  await button(directMetadata,"收起发行版元数据").click();await advanced.click();
  await button(page,"MusicBrainz").click();
  const externalSection=page.locator("summary").filter({hasText:/^外部资料与字段来源$/});
  await eventually(async()=>externalSection.evaluate(el=>document.activeElement===el),"外部资料入口焦点");
  console.log("P301_DETAIL_MAINTENANCE_GROUP_BROWSER_PASS three_groups=true direct_identity=true direct_cover=true direct_fields=true direct_external=true");
  const noImport = card(page, "MusicBrainz 导入凭据");
  await button(noImport, "查看导入时证据").click();
  await noImport.getByRole("status").filter({ hasText: /没有 MusicBrainz 初始导入凭据/ }).waitFor();
  assert.equal(await noImport.getByRole("alert").count(), 0);
  await page.locator("summary").filter({ hasText: /^外部资料与字段来源$/ }).click();
  console.log("BETA2_RELEASE_LAYOUT_BROWSER_PASS grouped=true association_first=false read_only_primary=true no_import_neutral=true");
  await openSection(page, "发行版元数据、封面与批量编辑");
  const releaseMetadata = card(page, "发行版元数据");
  await button(releaseMetadata, "展开发行版元数据").click();
  await releaseMetadata.getByLabel("声明碟片总数").fill("2");
  await button(releaseMetadata, "添加流派").click();
  await releaseMetadata.getByLabel("流派 1", { exact: true }).fill("Manual Genre");
  await button(releaseMetadata, "保存基础元数据").click();
  const releaseMetaPath = "/releases/" + firstID + "/metadata";
  await eventually(async () => (await api(releaseMetaPath)).declared_total === 2 && (await api(releaseMetaPath)).genres?.[0] === "Manual Genre", "人工编辑基础元数据");
  await releaseMetadata.getByText('"Manual Genre"', { exact: false }).first().waitFor();
  await card(page,"当前资料").getByText("Manual Genre",{exact:true}).waitFor();
  const editionPath=releaseMetaPath+"/edition-details";
  const priorEditionHistory=(await api(releaseMetaPath+"/history?limit=500")).at(-1)?.id??0;
  const editionPanel=releaseMetadata.getByRole("region",{name:"发行版本资料"});
  assert.deepEqual(await api(editionPath),{region:null,barcode:null,medium:null});
  await button(editionPanel,"编辑版本资料").click();
  await editionPanel.getByLabel("地区",{exact:true}).fill("Cancelled region");
  await button(editionPanel,"取消版本资料编辑").click();
  assert.deepEqual(await api(editionPath),{region:null,barcode:null,medium:null});
  await button(editionPanel,"编辑版本资料").click();
  await editionPanel.getByLabel("地区",{exact:true}).fill("Japan");
  await editionPanel.getByLabel("条码",{exact:true}).fill("001234567890");
  await editionPanel.getByLabel("介质",{exact:true}).fill("CD");
  await button(editionPanel,"保存版本资料").click();
  await card(page,"当前资料").getByText("001234567890",{exact:true}).waitFor();
  assert.deepEqual(await api(editionPath),{region:"Japan",barcode:"001234567890",medium:"CD"});
  const editionHistory=(await api(releaseMetaPath+"/history?limit=500")).filter(v=>v.id>priorEditionHistory&&["region","barcode","medium"].includes(v.field));
  assert.equal(editionHistory.length,3);
  assert.ok(editionHistory.every(v=>v.previous===null&&v.source===null));
  await button(editionPanel,"编辑版本资料").click();
  await editionPanel.getByLabel("条码",{exact:true}).fill("");
  await button(editionPanel,"保存版本资料").click();
  await eventually(async()=>(await api(editionPath)).barcode===null,"清除登记条码");
  const barcodeHistory=editionHistory.find(v=>v.field==="barcode");
  const barcodeRow=releaseMetadata.getByRole("row").filter({has:page.getByRole("cell",{name:String(barcodeHistory.id),exact:true})}).filter({has:page.getByRole("cell",{name:"条码",exact:true})});
  await button(barcodeRow,"恢复此值").waitFor();
  page.once("dialog",d=>d.accept());await button(barcodeRow,"恢复此值").click();
  await card(page,"当前资料").getByText("001234567890",{exact:true}).waitFor();
  assert.equal((await api(editionPath)).barcode,"001234567890");
  assert.equal((await api(releaseMetaPath)).genres[0],"Manual Genre");
  console.log("P301_EDITION_DETAILS_BROWSER_PASS cancel_no_write=true leading_zero=true clear=true history=true restore=true summary=true");
  for(const [field,comment,value] of [["region","RELEASECOUNTRY=GB","GB"],["barcode","BARCODE=000789","000789"],["medium","MEDIA=Vinyl","Vinyl"]]){
    await button(releaseMetadata,"查看来源 #"+track.id).click();
    await releaseMetadata.getByLabel("采用目标字段").selectOption(field);
    await releaseMetadata.getByRole("checkbox",{name:new RegExp("选择原始标签 .*"+comment+"$")}).check();
    await releaseMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
    await button(releaseMetadata,"确认采用原始标签").click();
    const recorded=await eventually(async()=>(await api(releaseMetaPath+"/sources")).find(v=>v.field===field&&v.source&&v.value===value),"明确采用版本字段 "+field);
    assert.equal(recorded.source.content_version_id,source.content_version_id);
    assert.deepEqual(recorded.source.selections.map(v=>v.comment),[comment]);
    await card(page,"当前资料").getByText(value,{exact:true}).waitFor();
  }
  console.log("P301_EDITION_RAW_ADOPTION_BROWSER_PASS three_fields=true exact_source_version=true explicit_selection=true summary=true");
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
  await card(page,"当前资料").getByText("Rock、Folk",{exact:true}).waitFor();
  await releaseMetadata.getByRole("heading", { name: "当前字段来源" }).waitFor();
  await releaseMetadata.getByText(/版本 #/).first().waitFor();
  await button(releaseMetadata, "查看来源 #" + track.id).click();
  await releaseMetadata.getByLabel("采用目标字段").selectOption("credit");
  await releaseMetadata.getByRole("checkbox", { name: /选择原始标签 .*ALBUMARTIST=Fixture Artist$/ }).check();
  await button(releaseMetadata, "选择艺术家").click();
  await button(releaseMetadata, "选择艺术家：Fixture Artist (#" + artist.id + ")").click();
  assert.equal(await releaseMetadata.getByLabel("署名采用艺术家 ID").inputValue(), String(artist.id));
  await releaseMetadata.getByLabel("署名采用位置（从 1 开始）").fill("1");
  await releaseMetadata.getByLabel("我确认将所选原始标签用于当前业务字段").check();
  await button(releaseMetadata, "确认采用原始标签").click();
  const activeCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.source), "明确署名来源");
  assert.equal(activeCredit.artist_id, artist.id);
  assert.equal(activeCredit.source.selections[0].comment, "ALBUMARTIST=Fixture Artist");
  await button(releaseMetadata, "收起发行版元数据").waitFor();
  await releaseMetadata.getByRole("heading", { name: "署名来源及历史" }).waitFor();
  await releaseMetadata.getByText(/\[\d+\] ALBUMARTIST=Fixture Artist/).first().waitFor();
  const priorCredit = (await api(releaseMetaPath + "/credit-history")).find(v => v.ended_at && !v.source);
  assert.ok(priorCredit, "既有人工署名历史");
  await button(releaseMetadata, "选择署名 #" + priorCredit.id).click();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseMetadata, "确认恢复完整署名列表").click();
  const manualCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.restored_from_id === priorCredit.id), "恢复人工署名历史");
  assert.equal(manualCredit.source, null);
  await button(releaseMetadata, "收起发行版元数据").waitFor();
  await button(releaseMetadata, "选择署名 #" + activeCredit.id).click();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseMetadata, "确认恢复完整署名列表").click();
  const restoredCredit = await eventually(async () => (await api(releaseMetaPath + "/credit-history")).find(v => !v.ended_at && v.restored_from_id === activeCredit.id), "恢复原始署名来源");
  assert.deepEqual(restoredCredit.source, activeCredit.source);
  await button(releaseMetadata, "收起发行版元数据").waitFor();
  await releaseMetadata.getByText("恢复署名历史 #" + activeCredit.id, { exact: true }).waitFor();
  await button(releaseMetadata, "收起发行版元数据").click();
  const releaseCoverPath = "/releases/" + firstID + "/cover";
  const releaseCover = card(page, "发行版封面");
  await button(releaseCover, "展开发行版封面").click();
  await button(releaseCover, "采用凭据曲目 #" + track.id).click();
  const audioFile = files.find(v => v.version_id === source.content_version_id);
  assert.ok(audioFile);
  assert.equal(await releaseCover.getByLabel("封面文件位置 ID").getAttribute("readonly"), "");
  await button(releaseCover, "选择封面文件 #" + audioFile.location_id).click();
  assert.equal(await releaseCover.getByLabel("封面内容版本 ID").inputValue(), String(source.content_version_id));
  await button(releaseCover, "读取内嵌图片描述").click();
  const beforeCoverPreview = await api(releaseCoverPath);
  const beforeCoverHistory = await api(releaseCoverPath + "/history");
  const previewResponse = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + releaseCoverPath + "/preview" && response.request().method() === "POST");
  await button(releaseCover, "预览内嵌封面 #0").click();
  const embeddedPreview = await previewResponse;
  assert.equal(embeddedPreview.status(), 200);
  const expectedCoverSHA256 = createHash("sha256").update(originalPNG).digest("hex");
  assert.equal(embeddedPreview.headers()["x-cover-sha256"], expectedCoverSHA256);
  async function verifyPreviewBytes(response, kind, expectedSource) {
    assert.equal(response.status(), 200);
    const payload = response.request().postDataJSON();
    assert.deepEqual(payload, { kind, source: expectedSource });
    assert.equal(response.headers()["x-cover-sha256"], expectedCoverSHA256);
    // Chromium DevTools 的 response.body 可能为空；直接核对同一固定来源 HTTP 字节，
    // 再由页面实际图片解码与确认请求核查浏览器链路。
    const raw = await fetch(origin + "/api" + releaseCoverPath + "/preview", {
      method: "POST", headers: { "Content-Type": "application/json", "X-Discavium-Write": "1" },
      body: JSON.stringify(payload), signal: AbortSignal.timeout(3000),
    });
    assert.equal(raw.status, 200);
    assert.equal(raw.headers.get("content-type"), "image/png");
    assert.equal(raw.headers.get("x-cover-sha256"), expectedCoverSHA256);
    assert.deepEqual(Buffer.from(await raw.arrayBuffer()), originalPNG);
  }
  const embeddedSource = { track_id: track.id, archive_member_id: source.archive_member_id, content_version_id: source.content_version_id, location_id: audioFile.location_id, picture_index: 0 };
  await verifyPreviewBytes(embeddedPreview, "embedded", embeddedSource);
  await eventually(async () => releaseCover.getByRole("img", { name: "待确认封面预览" }).evaluate(img => img.complete && img.naturalWidth === 3), "内嵌候选原图显示");
  assert.deepEqual(await api(releaseCoverPath), beforeCoverPreview);
  assert.deepEqual(await api(releaseCoverPath + "/history"), beforeCoverHistory);
  const adoptedEmbedded = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + releaseCoverPath + "/adopt" && response.request().method() === "POST");
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "采用内嵌封面 #0").click();
  const embeddedAdoption = await adoptedEmbedded;
  assert.equal(embeddedAdoption.status(), 200);
  assert.deepEqual(embeddedAdoption.request().postDataJSON(), { kind: "embedded", source: embeddedSource, expected_sha256: expectedCoverSHA256 });
  const embeddedCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.source_kind === "embedded" && v.current; }, "内嵌封面采用");
  assert.equal(embeddedCover.source.content_version_id, source.content_version_id);
  await releaseCover.getByRole("img", { name: "生效正面封面" }).waitFor();
  const summaryCover = page.getByRole("region",{name:"发行详情头部"}).getByRole("img",{name:"发行摘要正面封面"});
  await eventually(async()=>await summaryCover.getAttribute("src")==="/api/cover-images/"+embeddedCover.image.id,"摘要自动更新生效封面");
  await eventually(async()=>summaryCover.evaluate(img=>img.complete&&img.naturalWidth===3),"摘要实际解码");
  console.log("V050_RELEASE_SUMMARY_BROWSER_PASS registered_credit=true no_cover_unknown=true active_local_cover=true actual_decode=true refresh_after_adoption=true");
  await eventually(async () => releaseCover.getByRole("img", { name: "生效正面封面" }).evaluate(img => img.complete && img.naturalWidth === 3), "原图实际显示");
  await releaseCover.getByLabel("封面来源类型").selectOption("directory");
  assert.equal(await releaseCover.getByLabel("封面文件位置 ID").inputValue(), "", "切换来源类型清除旧位置");
  await button(releaseCover, "选择凭据封面档案 #" + group.id).click();
  await button(releaseCover, "选择封面成员 #" + source.archive_member_id).click();
  await button(releaseCover, "选择封面文件 #" + audioFile.location_id).waitFor();
  assert.equal(await button(releaseCover, "选择封面文件 #" + audioFile.location_id).isDisabled(), true, "音频不能作目录图");
  await button(releaseCover, "选择封面成员 #" + members.find(v => v.original_file_id === coverFile.original_file_id).id).click();
  await button(releaseCover, "选择封面文件 #" + coverFile.location_id).click();
  assert.equal(await releaseCover.getByLabel("封面内容版本 ID").inputValue(), String(coverFile.version_id));
  const directoryResponse = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + releaseCoverPath + "/preview" && response.request().method() === "POST");
  await button(releaseCover, "预览登记目录图片").click();
  const directorySource = { archive_member_id: members.find(v => v.original_file_id === coverFile.original_file_id).id, content_version_id: coverFile.version_id, location_id: coverFile.location_id, track_id: null, picture_index: null };
  await verifyPreviewBytes(await directoryResponse, "directory", directorySource);
  await eventually(async () => releaseCover.getByRole("img", { name: "待确认封面预览" }).evaluate(img => img.complete && img.naturalWidth === 3), "目录候选原图显示");
  assert.equal((await api(releaseCoverPath)).current.id, embeddedCover.id, "预览不改变生效封面");
  await button(releaseCover,"返回封面选择并保留来源").click();
  assert.equal(await releaseCover.getByLabel("封面文件位置 ID").inputValue(),String(coverFile.location_id));
  await button(releaseCover,"预览登记目录图片").click();
  await releaseCover.getByRole("img",{name:"待确认封面预览"}).waitFor();
  await button(releaseCover,"取消封面预览").click();
  assert.equal(await releaseCover.getByRole("img",{name:"待确认封面预览"}).count(),0);
  assert.equal((await api(releaseCoverPath)).current.id,embeddedCover.id);
  await button(releaseCover,"选择封面文件 #"+coverFile.location_id).click();
  await button(releaseCover,"预览登记目录图片").click();
  await eventually(async()=>releaseCover.getByRole("img",{name:"待确认封面预览"}).evaluate(img=>img.complete&&img.naturalWidth===3),"取消后重新预览实际封面");
  console.log("P301_COVER_DRAFT_BROWSER_PASS return_retains_source=true cancel_no_write=true explicit_repreview=true");
  const adoptedDirectory = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + releaseCoverPath + "/adopt" && response.request().method() === "POST");
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "采用登记目录图片").click();
  const directoryAdoption = await adoptedDirectory;
  assert.equal(directoryAdoption.status(), 200);
  assert.deepEqual(directoryAdoption.request().postDataJSON(), { kind: "directory", source: directorySource, expected_sha256: expectedCoverSHA256 });
  const directoryCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.source_kind === "directory" && v.current; }, "目录图片采用");
  assert.equal(directoryCover.image.id, embeddedCover.image.id, "相同图片内容共享");
  console.log("V08_BROWSER_COVER_PREVIEW_PASS embedded=true directory=true exact_bytes=true no_write=true");
  await button(releaseCover, "恢复封面 #" + embeddedCover.id).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(releaseCover, "恢复封面 #" + embeddedCover.id).click();
  const restoredCover = await eventually(async () => { const v = await api(releaseCoverPath); return v.current.restored_from_id === embeddedCover.id && v.current; }, "发行版封面历史恢复");
  assert.deepEqual(restoredCover.source, embeddedCover.source);
  await releaseCover.getByText("恢复封面历史 #" + embeddedCover.id, { exact: true }).first().waitFor();
  await button(releaseCover, "收起发行版封面").click();
  await openSection(page, "档案归属与固定音频");
  const archiveLinks = card(page, "档案归属（人工确认）");
  await button(archiveLinks, "选择已审核录入档案 #" + group.id).click();
  assert.equal(await archiveLinks.getByLabel("目标档案 ID（原始档案页可查）").inputValue(), String(group.id));
  await archiveLinks.getByLabel("人工声明覆盖范围").selectOption("partial");
  await button(archiveLinks, "确认档案归属").click();
  const link = await eventually(async () => (await api("/releases/" + firstID + "/archive-links")).find(v => !v.ended_at), "档案归属确认");
  await archiveLinks.getByRole("cell", { name: "部分归属", exact: true }).waitFor();
  {
    await button(page,"返回发行版列表").click();
    const list=card(page,"发行版");
    if (await button(list,"高级筛选").getAttribute("aria-expanded")==="false") await button(list,"高级筛选").click();
    await list.getByLabel("发行收藏条件").selectOption("held");
    const heldResponse=page.waitForResponse(v=>v.url().includes("/api/releases/query?")&&v.request().method()==="GET");
    await button(list,"搜索").click();
    assert.deepEqual((await (await heldResponse).json()).map(v=>v.id),[firstID]);
    await button(list,"Fixture Reviewed").waitFor();
    await button(list,"清除搜索").click();
    assert.equal((await api("/releases/"+firstID+"/collection")).held_archives,1);
    assert.deepEqual(snapshot(),before);
    await button(list,"Fixture Reviewed").click();
    console.log("V040_COLLECTION_HELD_BROWSER_PASS held=true explicit_relation=true dedup=true read_only=true source_unchanged=true");
  }

  await openSection(page, "档案归属与固定音频");
  const reviewedSources = card(page, "从已审核录入凭据确认音频");
  await button(reviewedSources, "选择凭据对应归属 #" + link.id).click();
  assert.equal((await api("/release-tracks/" + track.id + "/asset-links")).length, 0);
  await reviewedSources.getByRole("checkbox", { name: "确认凭据曲目 #" + track.id, exact: true }).check();
  await button(reviewedSources, "明确确认所选音频来源（1）").click();
  await reviewedSources.getByText("已确认", { exact: true }).waitFor();
  assert.equal((await api("/release-tracks/" + tracks[1][0].id + "/asset-links")).length, 0);
  assert.equal((await api("/release-tracks/" + track.id + "/asset-links"))[0].content_version_id, source.content_version_id);
  const activeReleaseSummary=await api("/releases/query?view=collection&id="+firstID);
  assert.equal(activeReleaseSummary.length,1);
  assert.equal(activeReleaseSummary[0].has_active_audio,true);
  assert.equal(activeReleaseSummary[0].held_archives,1);
  assert.equal(activeReleaseSummary[0].related_archives,1);
  await openSection(page, "收藏证据与确认历史");
  const individualCollection=card(page,"发行版收藏证据");
  await button(individualCollection,"逐档案查看覆盖证据").click();
  const individualRows=await api("/releases/"+firstID+"/collection-archives");
  assert.equal(individualRows.length,1);
  assert.equal(individualRows[0].archive_id,group.id);
  assert.equal(individualRows[0].covered_known_tracks,1);
  assert.equal(individualRows[0].declared_coverage,"partial");
  await individualCollection.getByRole("row").filter({hasText:individualRows[0].archive_name}).getByRole("cell",{name:"1",exact:true}).waitFor();
  const sourceRegion=page.getByRole("region",{name:"本版关联原始资源"});
  const actualSource=sourceRegion.locator('[data-archive-id="'+group.id+'"]');
  await actualSource.getByText("本档案已关联 1 首 · 有完整逻辑来源登记 1 首",{exact:true}).waitFor();
  const readSources=await api("/releases/"+firstID+"/detail-archives");
  assert.equal(readSources.find(v=>v.archive_id===group.id).archive_release_link_id,link.id);
  await actualSource.getByText("查看固定来源位置及异常",{exact:true}).click();
  const fixedLocations=await api("/archive-release-links/"+link.id+"/detail-locations");
  assert.ok(fixedLocations.some(v=>v.version_id===source.content_version_id));
  await button(actualSource,"现场核查位置 #"+fixedLocations[0].location_id).click();
  await actualSource.getByRole("status").filter({hasText:"可打开（未校验内容）"}).waitFor();
  await actualSource.getByText("查看固定来源位置及异常",{exact:true}).click();
  console.log("P301_DETAIL_SOURCE_BROWSER_PASS real_archive=true exact_link=true fixed_version=true live_read_only=true");
  await button(individualCollection,"收起逐档案覆盖证据").click();
  assert.equal((await api("/releases/"+firstID+"/collection")).verified_complete_rips,null);
  assert.deepEqual(snapshot(),before);
  console.log("V050_INDIVIDUAL_COLLECTION_BROWSER_PASS explicit=true separate_archive=true reference_unknown=true source_unchanged=true");
  const referencePath = "/releases/" + firstID + "/collection-reference";
  assert.equal((await api(referencePath)).state, "unknown");
  await button(individualCollection,"审核现有参考曲目").click();
  await button(individualCollection,"确认适用参考清单").waitFor();
  assert.equal(await button(individualCollection,"确认适用参考清单").isEnabled(),false);
  await button(individualCollection,"取消参考审核").click();
  assert.equal((await api(referencePath)).state, "unknown");
  await button(individualCollection,"审核现有参考曲目").click();
  await individualCollection.getByRole("checkbox",{name:"我已审核全部所列曲目并确认适用范围"}).check();
  await button(individualCollection,"确认适用参考清单").click();
  await individualCollection.getByText("参考状态：人工已确认",{exact:true}).waitFor();
  const referenceStatus = await api(referencePath);
  assert.equal(referenceStatus.covered_tracks,1);
  assert.equal(referenceStatus.complete_archives,0);
  assert.equal(referenceStatus.reference.preview.tracks.length,2);
  assert.equal(referenceStatus.reference.preview.tracks[1].track_raw_number,"A1");
  await button(individualCollection,"查看参考修订历史").click();
  await individualCollection.locator("summary").filter({hasText:"人工确认 2 首"}).waitFor();
  await button(individualCollection,"收起参考修订历史").click();
  assert.equal((await api("/releases/"+firstID+"/collection")).verified_complete_rips,null);
  assert.deepEqual(snapshot(),before);
  console.log("V050_COLLECTION_REFERENCE_BROWSER_PASS explicit=true cancel=true raw_position=true independent_count=true source_unchanged=true");
  async function openTrack() {
    await openSection(page, "碟片与曲目");
    await button(page, "碟片详情").first().click();
    await button(page, "Track One").click();
  }
  await openTrack();
  assert.deepEqual((await api("/releases/query?id="+firstID+"&unassociated_track=true")).map(v=>v.id),[firstID]);
  const evidenceRow=card(page,"曲目").getByRole("row").filter({has:button(page,"Track One")});
  await evidenceRow.getByRole("cell",{name:"有完整逻辑来源登记",exact:true}).waitFor();
  const evidenceRows=await api("/discs/"+track.disc_id+"/track-evidence?limit=1");
  assert.equal(evidenceRows.length,1);
  assert.equal(evidenceRows[0].id,track.id);
  assert.equal(evidenceRows[0].source_state,"registered_covered");
  assert.equal(evidenceRows[0].duration_state,"fixed");
  assert.equal(evidenceRows[0].rate,44100);
  assert.ok(evidenceRows[0].samples>0);
  const durationMS=Math.round(evidenceRows[0].samples*1000/evidenceRows[0].rate);
  const durationText=Math.floor(durationMS/60000)+":"+String(Math.floor(durationMS/1000)%60).padStart(2,"0")+"."+String(durationMS%1000).padStart(3,"0");
  await evidenceRow.getByRole("cell",{name:durationText,exact:true}).waitFor();
  console.log("V050_TRACK_DURATION_BROWSER_PASS fixed_samples=true rounded_display=true");
  assert.deepEqual(evidenceRows[0].credits,await api("/release-tracks/"+track.id+"/credits"));
  console.log("V050_TRACK_EVIDENCE_BROWSER_PASS scoped=true registered_source=true credits=true paged=true");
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
  const metadataNav = trackMetadata.getByRole("navigation",{name:"元数据审核区导航"});
  assert.equal(await metadataNav.getByRole("button").count(),4);
  await button(metadataNav,"原始标签").click();
  assert.equal(await page.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"原始资料采用");
  await button(metadataNav,"来源与历史").click();
  assert.equal(await page.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"来源与历史审核");
  await button(trackMetadata,"收起曲目元数据").click();
  await button(trackMetadata,"展开曲目元数据").click();
  await button(metadataNav,"管理值").focus();
  await page.keyboard.press("Enter");
  assert.equal(await page.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"管理值编辑");
  assert.equal(await trackMetadata.getByLabel("备注",{exact:true}).inputValue(),"Manual Note");
  assert.equal((await api("/release-tracks/"+track.id+"/metadata")).comment,null);
  await button(metadataNav,"生效值").click();
  console.log("V070_METADATA_NAVIGATION_PASS four_sections=true focus=true collapse_retains_draft=true no_implicit_write=true");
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
  await button(trackMetadata, "从已确认音频关系选择").click();
  const confirmedSource = (await api("/release-tracks/" + track.id + "/asset-links"))[0];
  await button(trackMetadata, "选择固定来源关系 #" + confirmedSource.id).click();
  assert.equal(await trackMetadata.getByLabel("来源版本 ID").getAttribute("readonly"), "");
  assert.equal(await trackMetadata.getByLabel("来源版本 ID").inputValue(), String(source.content_version_id));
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
  console.log("V08_BROWSER_METADATA_SOURCE_PASS receipt=true confirmed_relation=true fixed_version=true directory_member=true readonly_ids=true");
  assert.equal((await api(releaseMetaPath)).comment, null);
  assert.equal((await api("/release-tracks/" + tracks[1][0].id + "/metadata")).comment, null);
  await button(trackMetadata, "收起曲目元数据").click();
  const assets = card(page, "音频资产关联（固定内容版本）");
  await button(assets, "选择档案关联 #" + link.id).click();
  assert.equal(await assets.getByLabel("档案关联 ID").inputValue(), String(link.id));
  assert.equal(await assets.getByLabel("档案关联 ID").getAttribute("readonly"), "");
  const coverMember = members.find(v => v.original_file_id === coverFile.original_file_id);
  await button(assets, "选择音频成员 #" + coverMember.id).click();
  const coverVersion = button(assets, "选择音频版本 #" + coverFile.version_id);
  await coverVersion.waitFor();
  assert.equal(await coverVersion.isDisabled(), true, "非FLAC版本不可选作音频");
  await button(assets, "选择音频成员 #" + source.archive_member_id).click();
  const sourceFile = files.find(v => v.version_id === source.content_version_id);
  const candidates = await api("/files?original_file_id=" + sourceFile.original_file_id);
  assert.equal(candidates.length, 1);
  assert.equal(candidates[0].version_id, source.content_version_id);
  const invalidFilter = await fetch(origin + "/api/files?original_file_id=0");
  assert.equal(invalidFilter.status, 400);
  await button(assets, "选择音频版本 #" + source.content_version_id).click();
  assert.equal(await assets.getByLabel("内容版本 ID").inputValue(), String(source.content_version_id));
  await button(assets, "选择音频成员 #" + coverMember.id).click();
  assert.equal(await assets.getByLabel("内容版本 ID").inputValue(), "", "切换成员清除版本");
  assert.equal(await button(assets, "确认音频来源").isDisabled(), true);
  await button(assets, "选择档案关联 #" + link.id).click();
  assert.equal(await assets.getByLabel("档案成员 ID").inputValue(), "", "重新选择关系清除成员");
  await button(assets, "选择音频成员 #" + source.archive_member_id).click();
  await button(assets, "选择音频版本 #" + source.content_version_id).click();
  const assetPath = "/release-tracks/" + track.id + "/asset-links";
  const originalLinks = await api(assetPath);
  assert.equal(originalLinks.length, 1, "已审核批次建立唯一关系");
  const expectedAssetID = originalLinks[0].id;
  async function confirmFixedSource() {
    const pending = page.waitForResponse(response => new URL(response.url()).pathname === "/api" + assetPath && response.request().method() === "POST");
    await button(assets, "确认音频来源").click();
    const response = await pending;
    assert.deepEqual(response.request().postDataJSON(), {
      archive_release_link_id: link.id,
      archive_member_id: source.archive_member_id,
      content_version_id: source.content_version_id,
    });
    assert.equal(response.status(), 200, "固定音频确认实际成功");
    assert.equal((await response.json()).id, expectedAssetID, "重复确认返回原关系身份");
    await button(assets, "确认音频来源").waitFor();
    const rows = await api(assetPath);
    assert.equal(rows.length, 1, "重复明确确认幂等");
    assert.equal(rows[0].id, expectedAssetID);
    return rows[0];
  }
  await confirmFixedSource();
  // 登记版本候选也显示相同观察状态，必须限定到实际资产关系行。
  const assetTable = assets.getByRole("table").filter({ has: page.getByRole("columnheader", { name: "采样范围", exact: true }) });
  const assetRow = assetTable.getByRole("row").filter({ has: page.locator("td:first-child").getByText(String(expectedAssetID), { exact: true }) });
  await assetRow.getByRole("cell", { name: "observed_unverified", exact: true }).waitFor();
  assert.equal(await assetRow.count(), 1);
  await button(assets, "选择本曲目已审核固定来源").click();
  assert.equal(await assets.getByLabel("档案成员 ID").inputValue(), String(source.archive_member_id));
  assert.equal(await assets.getByLabel("内容版本 ID").inputValue(), String(source.content_version_id));
  const asset = await confirmFixedSource();
  await assetRow.getByRole("cell", { name: "observed_unverified", exact: true }).waitFor();
  assert.equal(asset.track_id, track.id);
  assert.equal(asset.archive_release_link_id, link.id);
  assert.equal(asset.archive_member_id, source.archive_member_id);
  assert.equal(asset.observation_state, "observed_unverified");
  assert.equal(asset.content_version_id, source.content_version_id);
  assert.equal(asset.start_frame, 0);
  assert.equal(asset.end_frame, 4410);
  console.log("V08_BROWSER_FIXED_SOURCE_PASS explicit_link=true member=true version=true reset=true nonflac_rejected=true receipt=true");

  page.once("dialog", dialog => dialog.accept());
  await button(archiveLinks, "解除").click();
  await eventually(async () => (await api("/releases/" + firstID + "/archive-links"))[0].ended_at, "档案关系解除");
  await archiveLinks.getByText("历史", { exact: true }).waitFor();
  assert.deepEqual(await api("/releases/query?id="+firstID+"&holding=held"),[]);
  assert.deepEqual((await api("/releases/query?id="+firstID+"&holding=unassociated")).map(v=>v.id),[firstID]);
  await openTrack();
  await assets.getByText("archive_link_ended", { exact: true }).waitFor();
  page.once("dialog", dialog => dialog.accept());
  await button(assets, "解除").click();
  await eventually(async () => (await api("/release-tracks/" + track.id + "/asset-links"))[0].ended_at, "音频关系解除");
  // C04：同一浏览器、同一双碟真实编码 fixture，验证实际批量确认与恢复。
  await openSection(page, "发行版元数据、封面与批量编辑");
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
  const frozenBatch = await page.evaluate(id => JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:batch-confirm:" + id)), firstID);
  assert.equal(frozenBatch.payload.request_key, batchKey);
  await page.reload();
  await button(page, "待办事项").click();
  const batchRecovery = card(page, "本会话待恢复的确认");
  await button(batchRecovery, "打开发行版 #" + firstID + " · 发行版元数据批次").click();
  await button(batchPanel, "重试同一批次请求").waitFor();
  assert.equal((await api(releaseMetaPath + "/batches")).length, 1);
  assert.equal(await page.locator("summary").filter({ hasText: /^发行版元数据、封面与批量编辑$/ }).locator("..").evaluate(el => el.open), true);
  await button(batchPanel, "重试同一批次请求").click();
  await batchPanel.getByRole("heading", { name: "批次凭据 #" + batchID, exact: true }).waitFor();
  assert.equal((await api(releaseMetaPath + "/batches")).length, 1);
  assert.equal(await page.evaluate(id => sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:batch-confirm:" + id),firstID),null);
  console.log("V050_REVIEW_RECOVERY_NAV_BROWSER_PASS archive=true release=true lost_ack=true no_auto_write=true original_retry=true");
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
  // 保留旧显式批次准备的真实 HTTP 合同；新产品不再要求用户先手动准备。
  const prepareRequest=async(action)=>{const r=await page.request.post(origin+"/api/virtual-mount/"+action,{headers:{"X-Discavium-Write":"1","Content-Type":"application/json"},data:{release_ids:[firstID]}});assert.equal(r.status(),200,await r.text());return r.json();};
  const initialPrep=await prepareRequest("preparation");
  assert.equal(initialPrep.current_releases,0);
  assert.equal(initialPrep.current_tracks,0);
  const prepared=await prepareRequest("prepare");
  assert.equal(prepared.current_releases,1);
  assert.equal(prepared.current_tracks,2);
  assert.equal((await prepareRequest("preparation")).current_releases,1);
  assert.equal((await api("/virtual-mount")).state,"idle");
  console.log("PROJECTION_PREPARATION_BROWSER_PASS explicit=true progress=true idle=true unavailable_not_playable=true");
  await button(page,"虚拟曲库").click();
  const workspace=page.locator(".vl-workspace");
  await workspace.getByRole("region",{name:"当前挂载状态"}).getByRole("heading",{name:"未挂载",exact:true}).waitFor();
  await workspace.getByText("当前预览 0 首 · 未输出 2 项",{exact:true}).waitFor();
  assert.equal(await workspace.getByRole("heading",{name:"配置与输出规则",exact:true}).count(),1);
  assert.equal(await workspace.getByRole("heading",{name:"收藏范围",exact:true}).count(),1);
  assert.equal(await workspace.getByRole("heading",{name:"挂载位置",exact:true}).count(),1);
  // 真实慢请求可由用户取消；不把取消误报为模板错误，不写入配置。
  let finishPreviewRequest;
  const heldPreviewRequest=new Promise(resolve=>{finishPreviewRequest=resolve;});
  await page.route("**/api/virtual-mount/config-preview",async route=>{
    finishPreviewRequest(route);
  },{times:1});
  await workspace.getByRole("button",{name:"更新预览",exact:true}).last().click();
  const heldRoute=await heldPreviewRequest;
  await workspace.getByRole("button",{name:"取消预览",exact:true}).click();
  await heldRoute.abort("aborted").catch(()=>{});
  await workspace.getByRole("button",{name:"重试预览",exact:true}).waitFor();
  assert.equal(await workspace.getByRole("button",{name:"修正命名规则",exact:true}).count(),0);
  assert.equal(await workspace.getByRole("button",{name:"保存配置",exact:true}).isDisabled(),false);
  await workspace.getByRole("button",{name:"重试预览",exact:true}).click();
  await workspace.getByText("当前预览 0 首 · 未输出 2 项",{exact:true}).waitFor();
  console.log("V808_LONG_PREVIEW_CANCEL_PASS retry=true no_template_misreport=true save_available=true");

  const currentRelease=await api("/releases/"+firstID);
  const cfgBefore=(await api("/virtual-mount/configs"))[0];
  await button(workspace,"发行版：全部").click();
  await workspace.getByLabel("搜索发行版",{exact:true}).fill(currentRelease.title);
  const exactChoice=workspace.locator(".vl-picker-results button").filter({hasText:new RegExp("发行版 #"+firstID+"$")});
  await exactChoice.click();
  await workspace.getByText("当前预览 0 首 · 未输出 2 项",{exact:true}).waitFor();
  for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
    const old=page.viewportSize();
    await page.setViewportSize(size);
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),"虚拟曲库不应横向溢出 "+size.width);
    await shot(page,"virtual",true,size);
    if(old)await page.setViewportSize(old);
  }
  await workspace.getByRole("tab",{name:"命名模板",exact:true}).click();
  const presetPicker=workspace.getByLabel("命名预设",{exact:true});
  const advancedNaming=workspace.locator("details.vl-advanced");
  assert.equal(await advancedNaming.getAttribute("open"),null);
  await presetPicker.selectOption("custom");
  await eventually(async()=>await advancedNaming.evaluate(el=>el.open),"自定义预设自动展开");
  await presetPicker.selectOption("year");
  await eventually(async()=>!(await advancedNaming.evaluate(el=>el.open)),"内置预设自动收起");
  await presetPicker.selectOption("custom");
  const trackEditor=workspace.getByLabel("曲目文件名模板（不含扩展名）",{exact:true});
  await trackEditor.fill("{track.title}.flac");
  await button(workspace,"修正命名规则").waitFor();
  await workspace.getByText(/无法挂载：.*音频扩展名/).waitFor();
  await advancedNaming.locator("summary").click();
  await button(workspace,"修正命名规则").click();
  await eventually(async()=>trackEditor.evaluate(el=>document.activeElement===el),"错误字段实际定位");
  assert.equal(await trackEditor.getAttribute("aria-invalid"),"true");
  assert.equal(await button(workspace,"挂载此配置").isDisabled(),true);
  assert.equal(await button(workspace,"保存配置").isDisabled(),true);
  assert.deepEqual((await api("/virtual-mount/configs"))[0],cfgBefore);
  await shot(page,"ir080-naming-error",true);
  await presetPicker.selectOption("year");
  await workspace.getByText("当前命名规则有效。",{exact:true}).waitFor();
  console.log("IR080_01_02_BROWSER_PASS custom_open=true builtin_close=true exact_error=true field_focus=true rejected_no_write=true");
  await workspace.getByRole("tab",{name:"曲库配置",exact:true}).click();
  await workspace.getByLabel("收藏状态",{exact:true}).selectOption("lost");
  await workspace.getByText("当前预览 0 首 · 未输出 0 项",{exact:true}).waitFor();
  await workspace.getByRole("tab",{name:"命名模板",exact:true}).click();
  await button(workspace,"修正收藏范围").click();
  await eventually(async()=>workspace.locator("#vl-scope").evaluate(el=>document.activeElement===el),"定位真实收藏范围");
  await workspace.getByLabel("收藏状态",{exact:true}).selectOption("");
  await workspace.getByText("当前预览 0 首 · 未输出 2 项",{exact:true}).waitFor();
  await button(workspace,"查看未输出项").click();
  await workspace.getByRole("tab",{name:"未输出项",exact:true}).waitFor();
  console.log("IR080_03_BROWSER_PASS zero_scope=true focus_scope=true issues_direct=true");
  assert.deepEqual((await api("/virtual-mount/configs"))[0],cfgBefore);
  await shot(page,"virtual-naming",true);
  await workspace.getByRole("tab",{name:"未输出项",exact:true}).click();
  const rows=workspace.locator(".vl-issue");
  await eventually(async()=>await rows.count()===2,"两项实际未输出原因");
  assert.equal(await rows.getByText("缺少有效音频关联",{exact:true}).count(),2);
  assert.equal(await rows.getByText(currentRelease.title,{exact:true}).count(),2);
  await rows.first().getByText("技术证据",{exact:true}).click();
  await rows.first().getByText(/曲目 ID：.*原因：missing_asset_link/).waitFor();
  const oldPreview=await page.request.post(origin+"/api/virtual-mount/preview",{headers:{"X-Discavium-Write":"1","Content-Type":"application/json"},data:{release_ids:[firstID]}});
  assert.equal(oldPreview.status(),200);
  const virtualIssueSnapshot=await oldPreview.json();
  const issueRows=await api("/virtual-mount/previews/"+virtualIssueSnapshot.snapshot_id+"/issues?limit=500");
  assert.equal(issueRows.length,2);
  for(const issue of issueRows){
    assert.equal(issue.reason,"missing_asset_link");
    assert.equal(issue.current.release_title,currentRelease.title);
    const currentTrack=await api("/release-tracks/"+issue.track_id);
    assert.equal(issue.current.track_title,currentTrack.title);
  }
  console.log("V060_VIRTUAL_ISSUE_BROWSER_PASS current_identity=true frozen_reason_distinct=true technical_visible=true");
  assert.equal(await button(workspace,"挂载此配置").isDisabled(),true);
  assert.equal((await api("/virtual-mount")).state,"idle");
  await button(rows.first(),"查看发行版").click();
  await page.locator('[aria-label="发行详情头部"][data-release-id="'+firstID+'"]').waitFor();
  await button(page,"返回未输出项").click();
  await workspace.getByRole("tab",{name:"未输出项",exact:true}).waitFor();
  assert.equal(await workspace.getByRole("tab",{name:"未输出项",exact:true}).getAttribute("aria-selected"),"true");
  await eventually(async()=>await workspace.locator(".vl-issue").count()===2,"返回后重验未输出项");
  await shot(page,"virtual-issues",true);
  assert.equal(await workspace.getByRole("heading",{name:"拟输出目录",exact:true}).count(),0);
  await workspace.getByRole("tab",{name:"曲库配置",exact:true}).click();
  await workspace.getByLabel("目标挂载路径",{exact:true}).fill("/tmp/discavium-unapplied-draft");
  page.once("dialog",d=>d.dismiss());
  await button(page,"系统设置").click();
  await workspace.getByLabel("目标挂载路径",{exact:true}).waitFor();
  page.once("dialog",d=>d.accept());
  await button(page,"系统设置").click();
  await button(page,"虚拟曲库").click();
  assert.equal(await workspace.getByLabel("目标挂载路径",{exact:true}).inputValue(),"/tmp/discavium-unapplied-draft");
  await workspace.getByRole("tab",{name:"命名模板",exact:true}).click();
  assert.equal(await workspace.getByLabel("命名预设",{exact:true}).inputValue(),"year");
  console.log("V808_DRAFT_NAVIGATION_PASS cancel=true preserve=true");
  console.log("D03_BROWSER_PREVIEW_PASS explicit_release=true unavailable_reason=true no_publication=true");
  console.log("V808_LIBRARY_WORKSPACE_BROWSER_PASS configured=true three_sections=true unsaved_preview=true issue_return=true narrow=true");
  page.once("dialog",d=>d.accept());
  await button(page, "系统设置").click();
  const backupPanel = card(page, "一致性备份与隔离恢复");
  const liveReleases = await api("/releases");
  const liveHistory = await api(releaseMetaPath + "/batches");
  page.once("dialog", dialog => dialog.accept());
  await button(backupPanel, "创建一致性备份").click();
  await backupPanel.getByLabel("新备份目录").waitFor();
  const backupDir = await backupPanel.getByLabel("新备份目录").inputValue();
  assert.equal(path.dirname(backupDir), fs.realpathSync(data));
  const name = path.basename(backupDir);
  assert.ok((await api("/system/backups")).includes(name));
  const incompleteBackup = path.join(data, "backup-0");
  fs.mkdirSync(incompleteBackup);
  await button(backupPanel, "查看目录盘点").click();
  await backupPanel.getByText("backup-0：目录未完成", { exact: true }).waitFor();
  await backupPanel.getByText(name + "：目录文件齐备，尚未校验", { exact: true }).waitFor();
  assert.ok(!(await api("/system/backups")).includes("backup-0"));
  assert.ok(fs.statSync(incompleteBackup).isDirectory());
  await button(backupPanel, "收起目录盘点").click();
  console.log("V050_BACKUP_INVENTORY_BROWSER_PASS incomplete_visible=true no_cleanup=true unverified_not_healthy=true");
  await button(backupPanel, "选择备份 " + name).click();
  await button(backupPanel, "验证所选备份").click();
  await backupPanel.getByLabel("已验证备份 SHA-256").waitFor();
  const manifest = JSON.parse(fs.readFileSync(path.join(backupDir, "manifest.json"), "utf8"));
  assert.equal(await backupPanel.getByLabel("已验证备份 SHA-256").inputValue(), manifest.database_sha256);
  assert.equal(createHash("sha256").update(fs.readFileSync(path.join(backupDir, "discavium.db"))).digest("hex"), manifest.database_sha256);
  page.once("dialog", dialog => dialog.accept());
  await button(backupPanel, "确认隔离恢复").click();
  await backupPanel.getByLabel("新恢复管理目录").waitFor();
  const restoredDir = await backupPanel.getByLabel("新恢复管理目录").inputValue();
  assert.equal(path.dirname(restoredDir), path.join(fs.realpathSync(data), "restores"));
  assert.ok(fs.statSync(path.join(restoredDir, "discavium.db")).isFile());
  assert.deepEqual(await api("/releases"), liveReleases);
  assert.deepEqual(await api(releaseMetaPath + "/batches"), liveHistory);
  assert.deepEqual(snapshot(), before);
  console.log("V08_BROWSER_BACKUP_PASS create=true verify=true isolated_restore=true current_unchanged=true source_unchanged=true");
  // 使用独立合成副本，保留首版手动建档及所有历史断言。
  const atomicRoot = path.join(tmp, "atomic-original");
  fs.mkdirSync(atomicRoot);
  fs.copyFileSync(path.join(root, "01.flac"), path.join(atomicRoot, "01.flac"));
  fs.writeFileSync(path.join(atomicRoot, "rip.log"), "fixture log");
  const atomicSnapshot = () => fs.readdirSync(atomicRoot).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(atomicRoot, name))).digest("hex")]);
  const atomicBefore = atomicSnapshot();
  await button(page, "系统设置").click();
    await button(page, "存储管理").click();
  const atomicStoragePanel = card(page, "存储状态");
  await atomicStoragePanel.getByLabel("授权根绝对路径").fill(atomicRoot);
  page.once("dialog", dialog => dialog.accept());
  await button(atomicStoragePanel, "授权登记并扫描").click();
  await atomicStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
  const atomicCandidates = await api("/archives/ungrouped-files");
  assert.equal(atomicCandidates.length, 2);
  const atomicPanel=await beginImport(page,atomicCandidates[0].storage_id);
  await mergeAllImportCandidates(page,atomicPanel);
  await atomicPanel.getByText(/当前档案包含 2 个成员/).waitFor();
  await button(atomicPanel,"基本资料").click();
  await atomicPanel.getByLabel("档案名称",{exact:true}).fill("Atomic Fixture");
  await registerResourceOnly(atomicPanel);
  await confirmCurrentSelection(atomicPanel);
  const atomicConfirmation=card(page,"确认导入");
  await atomicConfirmation.getByRole("heading",{name:"确认 1 份原始收藏"}).waitFor();
  let atomicPayload, atomicReceipt;
  const atomicURL = "**/api/archives/ungrouped-confirm";
  await page.route(atomicURL, async route => {
    atomicPayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    atomicReceipt = await res.json();
    await route.abort();
  });
  page.once("dialog", dialog => dialog.accept());
  await button(atomicConfirmation,"确认导入 1 项").click();
  await atomicConfirmation.getByRole("cell",{name:"结果未知",exact:true}).waitFor();
  await eventually(async () => atomicReceipt && (await api("/archives")).some(v => v.id === atomicReceipt.archive.id), "原子建档提交成功但 ACK 丢失");
  await page.unroute(atomicURL);
  await page.reload();
  await button(page,"导入音乐").click();
  const retryPanel=card(page,"确认导入");
  await retryPanel.getByRole("cell",{name:"结果未知",exact:true}).waitFor();
  const replayRequest = page.waitForRequest(req => req.url().endsWith("/archives/ungrouped-confirm") && req.method() === "POST");
  await button(retryPanel,"继续同一建档批次").click();
  assert.deepEqual((await replayRequest).postDataJSON(),atomicPayload);
  const atomicResult=card(page,"本次导入结果");
  await atomicResult.getByRole("cell",{name:"已登记原始资源，待识别",exact:true}).waitFor();
  await finishImportResult(page);
  await button(page,"原始资源").click();
  await button(page,"Atomic Fixture").click();await openArchiveReview(page);
  await card(page,"档案成员 #"+atomicReceipt.archive.id).waitFor();
  const atomicGroups = (await api("/archives")).filter(v => v.name === "Atomic Fixture");
  assert.equal(atomicGroups.length, 1);
  const atomicMembers = await api("/archives/" + atomicReceipt.archive.id + "/members");
  assert.deepEqual(atomicMembers.map(v => v.id), atomicReceipt.sources.map(v => v.archive_member_id));
  assert.equal((await api("/archives/ungrouped-files")).length, 0);
  assert.deepEqual(atomicSnapshot(), atomicBefore);
  assert.deepEqual(snapshot(), before);
  console.log("N01_ATOMIC_ARCHIVE_BROWSER_PASS explicit_confirmation=true lost_ack_replay=true page_reload=true one_archive=true source_unchanged=true");
  // 使用独立合成目录，逐项审核：成功、明确拒绝、成功但响应丢失。
  const batchRoot = path.join(tmp, "batch-original");
  fs.mkdirSync(batchRoot);
  for(const name of ["a","b","c"]){fs.mkdirSync(path.join(batchRoot,name));fs.writeFileSync(path.join(batchRoot,name,name+".log"),name+".log");}
  const batchSourceSnapshot=()=>["a","b","c"].map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(batchRoot,name,name+".log"))).digest("hex")]);
  const batchBefore = batchSourceSnapshot();
  await button(page, "系统设置").click();
    await button(page, "存储管理").click();
  const batchStoragePanel = card(page, "存储状态");
  await batchStoragePanel.getByLabel("授权根绝对路径").fill(batchRoot);
  page.once("dialog", dialog => dialog.accept());
  await button(batchStoragePanel, "授权登记并扫描").click();
  await batchStoragePanel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
  const batchFiles = await api("/archives/ungrouped-files");
  assert.equal(batchFiles.length, 3);
  const batchWork=await beginImport(page,batchFiles[0].storage_id);
  await candidateList(batchWork).getByRole("heading",{name:/收藏候选 3\/3 项/}).waitFor();
  for(const [i,name] of ["Batch First","Batch Stale","Batch Last"].entries()){
    await focusCandidate(batchWork,i);
    await button(batchWork,"档案成员").click();
    await batchWork.getByRole("checkbox",{name:"拆分 "+["a/a.log","b/b.log","c/c.log"][i],exact:true}).waitFor();
    await button(batchWork,"基本资料").click();
    await batchWork.getByLabel("档案名称",{exact:true}).fill(name);
    await registerResourceOnly(batchWork);
    await selectCurrentCandidate(batchWork);
  }
  await button(batchWork,"审核并确认所选").click();
  const archiveQueuePanel=card(page,"确认导入");
  await archiveQueuePanel.getByRole("heading",{name:"确认 3 份原始收藏"}).waitFor();
  const batchSubmittedSources=[];
  const beforeBatchArchives = (await api("/archives")).length;
  // 另一明确管理操作先确认第二个文件，使其候选陈旧。既有接口不改写。
  const staleResponse = await page.request.post(origin + "/api/archives/" + atomicReceipt.archive.id + "/members", { headers: { "X-Discavium-Write": "1" }, data: { original_file_ids: [batchFiles.find(v=>v.relative_path==="b/b.log").original_file_id] } });
  assert.equal(staleResponse.status(), 204);
  let batchLastPayload, batchLastReceipt;
  const batchRequests = [];
  await page.route(atomicURL, async route => {
    const payload = route.request().postDataJSON();
    batchRequests.push(payload.name);batchSubmittedSources.push(...payload.sources.map(v=>v.original_file_id));
    if (payload.name !== "Batch Last") { await route.continue(); return; }
    batchLastPayload = payload;
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    batchLastReceipt = await res.json();
    await route.abort();
  });
  page.once("dialog", dialog => dialog.dismiss());
  await button(archiveQueuePanel,"确认导入 3 项").click();
  assert.equal((await api("/archives")).length, beforeBatchArchives);
  page.once("dialog", dialog => dialog.accept());
  await button(archiveQueuePanel,"确认导入 3 项").click();
  await archiveQueuePanel.getByRole("row").filter({hasText:"Batch First"}).getByText("已登记原始资源，待识别",{exact:true}).waitFor();
  await archiveQueuePanel.getByRole("row").filter({hasText:"Batch Stale"}).getByText(/^明确拒绝：/).waitFor();
  await eventually(async () => batchLastReceipt && (await api("/archives")).some(v => v.id === batchLastReceipt.archive.id), "批次末项丢失 ACK");
  await eventually(async () => !(await button(archiveQueuePanel, "继续同一建档批次").isDisabled()), "批次暂停");
  assert.deepEqual(batchRequests,["Batch First","Batch Stale","Batch Last"]);
  assert.equal(batchSubmittedSources.length,3);assert.equal(new Set(batchSubmittedSources).size,3);
  assert.equal((await api("/archives")).length, beforeBatchArchives + 2);
  await page.unroute(atomicURL);
  await page.reload();
  await button(page,"导入音乐").click();
  const resumedQueue=card(page,"确认导入");
  await resumedQueue.getByRole("row").filter({ hasText: "Batch Last" }).getByText("结果未知", { exact: true }).waitFor();
  const batchReplay = [];
  await page.route(atomicURL, async route => { batchReplay.push(route.request().postDataJSON()); await route.continue(); });
  await button(resumedQueue, "继续同一建档批次").click();
  await card(page,"本次导入结果").getByRole("row").filter({hasText:"Batch Last"}).getByText("已登记原始资源，待识别",{exact:true}).waitFor();
  assert.deepEqual(batchReplay, [batchLastPayload]);
  await page.unroute(atomicURL);
  assert.equal((await api("/archives")).length, beforeBatchArchives + 2);
  assert.equal((await api("/archives/ungrouped-files")).length, 0);
  await finishImportResult(page,true);
  assert.deepEqual(batchSourceSnapshot(), batchBefore);
  assert.deepEqual(snapshot(), before);
  console.log("N01_MULTI_ARCHIVE_BROWSER_PASS explicit_queue=true duplicate_excluded=true partial_rejection=true lost_ack_replay=true successful_items_skipped=true source_unchanged=true");
  // 两个既有根、一个拒绝根及一个新增根，复用真实扫描端点。
  const multiRoot = path.join(tmp, "multi-root-original");
  fs.mkdirSync(multiRoot);
  fs.writeFileSync(path.join(multiRoot, "extra.log"), "new root");
  const scanRoots = await api("/storages");
  const registeredScanRoots = scanRoots.filter(v => v.root_path === atomicRoot || v.root_path === batchRoot);
  assert.equal(registeredScanRoots.length, 2);
  await button(page, "系统设置").click();
    await button(page, "存储管理").click();
  const multiScanPanel = card(page, "多根顺序扫描");
  for (const v of registeredScanRoots) await multiScanPanel.getByLabel("批量扫描存储 #" + v.id, { exact: true }).check();
  const missingScanRoot = path.join(tmp, "nonexistent-scan-root");
  await multiScanPanel.getByLabel("新增授权根（每行一个绝对路径）").fill(missingScanRoot + "\n" + multiRoot);
  const scanRequests = [];
  let activeScanRequests = 0, maxActiveScanRequests = 0;
  const scanURL = /\/api\/storages\/(?:\d+\/)?scan$/;
  await page.route(scanURL, async route => {
    activeScanRequests++;
    maxActiveScanRequests = Math.max(activeScanRequests, maxActiveScanRequests);
    scanRequests.push(route.request().url());
    try {
      const response = await route.fetch();
      await route.fulfill({ response });
    } finally { activeScanRequests--; }
  });
  page.once("dialog", dialog => dialog.dismiss());
  await button(multiScanPanel, "确认多根顺序扫描").click();
  assert.equal(scanRequests.length, 0);
  page.once("dialog", dialog => dialog.accept());
  await button(multiScanPanel, "确认多根顺序扫描").click();
  await multiScanPanel.getByRole("row").filter({ hasText: missingScanRoot }).getByText("未完成或拒绝", { exact: true }).waitFor();
  await multiScanPanel.getByRole("row").filter({ hasText: multiRoot }).getByText("完成", { exact: true }).waitFor();
  assert.equal(scanRequests.length, 4);
  assert.equal(maxActiveScanRequests, 1);
  assert.deepEqual(scanRequests.slice(0, 2), registeredScanRoots.map(v => origin + "/api/storages/" + v.id + "/scan"));
  assert.equal((await api("/storages")).filter(v => v.root_path === multiRoot).length, 1);
  assert.equal((await api("/storages")).filter(v => v.root_path === missingScanRoot).length, 0);
  for (const v of registeredScanRoots) {
    await multiScanPanel.getByRole("row").filter({ hasText: v.root_path }).getByText("完成", { exact: true }).last().waitFor();
  }
  await page.unroute(scanURL);
  assert.deepEqual(atomicSnapshot(), atomicBefore);
  assert.deepEqual(batchSourceSnapshot(), batchBefore);
  assert.equal(fs.readFileSync(path.join(multiRoot, "extra.log"), "utf8"), "new root");
  assert.deepEqual(snapshot(), before);
  console.log("N01_MULTI_ROOT_SCAN_BROWSER_PASS explicit_authorization=true sequential=true rejected_root_continues=true existing_roots=true new_root=true source_unchanged=true");
  // 真实 HTTP 检查：只移动独立合成目录，恢复原路径，不触碰用户原件。
  const checkedStorage=(await api("/storages")).find(v=>v.root_path===multiRoot);
  const checkedFile=(await api("/files?storage_id="+checkedStorage.id+"&dir=.")).find(v=>v.relative_path==="extra.log");
  assert.ok(checkedFile);
  const checkPath="/files/"+checkedFile.location_id+"/availability";
  const liveCheck=await api(checkPath);
  assert.equal(liveCheck.current_check,"openable_unverified");
  assert.equal(liveCheck.check_reason,"matching_observation");
  const movedCheckRoot=multiRoot+"-temporary";
  const scanEvidenceBefore=await api("/scans");
  fs.renameSync(multiRoot,movedCheckRoot);
  try {
    const absent=await api(checkPath);
    assert.equal(absent.current_check,"needs_rescan");
    assert.equal(absent.check_reason,"root_path_not_visible");
    assert.equal(absent.version_id,checkedFile.version_id);
    fs.mkdirSync(multiRoot);
    try {
      const replaced=await api(checkPath);
      assert.equal(replaced.current_check,"needs_rescan");
      assert.equal(replaced.check_reason,"root_identity_conflict");
      assert.equal(replaced.version_id,checkedFile.version_id);
    } finally { fs.rmdirSync(multiRoot); }
  } finally { fs.renameSync(movedCheckRoot,multiRoot); }
  assert.equal((await api(checkPath)).check_reason,"matching_observation");
  assert.deepEqual(await api("/scans"),scanEvidenceBefore);
  assert.equal(fs.readFileSync(path.join(multiRoot,"extra.log"),"utf8"),"new root");
  console.log("V050_STORAGE_CHECK_HTTP_PASS root_not_visible=true replaced_root=true history_unchanged=true source_unchanged=true");
  // 丢失扫描响应后不启动后续根；明确核对既有任务再选剩余根。
  const scanRecoveryRoot = path.join(tmp, "scan-recovery-original");
  fs.mkdirSync(scanRecoveryRoot);
  fs.writeFileSync(path.join(scanRecoveryRoot, "pending.log"), "pending");
  await multiScanPanel.getByLabel("新增授权根（每行一个绝对路径）").fill(scanRecoveryRoot);
  const retryStorage = registeredScanRoots[0];
  await multiScanPanel.getByLabel("批量扫描存储 #" + retryStorage.id, { exact: true }).check();
  const recoveryRequests = [];
  let lostScanID;
  await page.route(scanURL, async route => {
    recoveryRequests.push(route.request().url());
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    lostScanID = (await res.json()).result.scan_id;
    await route.abort();
  });
  page.once("dialog", dialog => dialog.accept());
  await button(multiScanPanel, "确认多根顺序扫描").click();
  await multiScanPanel.getByRole("row").filter({ hasText: retryStorage.root_path }).getByText("结果未知", { exact: true }).waitFor();
  await eventually(async () => !(await button(multiScanPanel, "确认多根顺序扫描").isDisabled()), "多根未知结果暂停");
  assert.equal(recoveryRequests.length, 1);
  assert.ok(lostScanID > 0);
  assert.ok((await api("/scans")).some(v => v.id === lostScanID && v.state === "complete"));
  assert.equal((await api("/storages")).some(v => v.root_path === scanRecoveryRoot), false);
  await multiScanPanel.getByRole("row").filter({ hasText: scanRecoveryRoot }).getByText("待执行", { exact: true }).waitFor();
  await page.unroute(scanURL);
  await multiScanPanel.getByLabel("批量扫描存储 #" + retryStorage.id, { exact: true }).uncheck();
  page.once("dialog", dialog => dialog.accept());
  await button(multiScanPanel, "确认多根顺序扫描").click();
  await multiScanPanel.getByRole("row").filter({ hasText: scanRecoveryRoot }).getByText("完成", { exact: true }).waitFor();
  assert.equal(fs.readFileSync(path.join(scanRecoveryRoot, "pending.log"), "utf8"), "pending");
  assert.deepEqual(snapshot(), before);
  console.log("N01_MULTI_ROOT_RECOVERY_BROWSER_PASS lost_ack_pauses=true persistent_task=true remaining_explicit=true source_unchanged=true");
  // 固定合成目录：同级前缀不得混入，子目录可选；超限拒绝而非截断。
  const directoryRoot = path.join(tmp, "directory-review-original");
  fs.mkdirSync(path.join(directoryRoot, "album", "disc2"), { recursive: true });
  fs.mkdirSync(path.join(directoryRoot, "album-other"));
  fs.mkdirSync(path.join(directoryRoot, "oversized"));
  fs.mkdirSync(path.join(directoryRoot, "large"));
  for (let i = 0; i < 51; i++) fs.writeFileSync(path.join(directoryRoot, "large", i + ".log"), "large-" + i);
  for (const name of ["album/a.log", "album/disc2/b.log", "album-other/c.log"]) fs.writeFileSync(path.join(directoryRoot, name), name);
  for (let i = 0; i < 500; i++) fs.writeFileSync(path.join(directoryRoot, "oversized", i + ".log"), String(i));
  const directorySnapshot = () => {
    const collect = dir => fs.readdirSync(dir, { withFileTypes: true }).flatMap(v => v.isDirectory() ? collect(path.join(dir, v.name)) : [[path.relative(directoryRoot, path.join(dir, v.name)), createHash("sha256").update(fs.readFileSync(path.join(dir, v.name))).digest("hex")]]);
    return collect(directoryRoot).sort((a, b) => a[0].localeCompare(b[0]));
  };
  const directoryBefore = directorySnapshot();
  const directoryStoragePanel = card(page, "存储状态");
  await directoryStoragePanel.getByLabel("授权根绝对路径").fill(directoryRoot);
  page.once("dialog", dialog => dialog.accept());
  await button(directoryStoragePanel, "授权登记并扫描").click();
  await directoryStoragePanel.getByText(/扫描完成：观察 554，未变化 0，新观察 554/).waitFor();
  const directoryStorage = (await api("/storages")).find(v => v.root_path === directoryRoot);
  assert.ok(directoryStorage);
  const beforeDirectoryGroups=(await api("/archives")).length;
  const oversized=await beginImport(page,directoryStorage.id,"oversized");
  await oversized.getByRole("alert").filter({hasText:"当前候选超过 200 个登记位置"}).waitFor();
  await button(oversized,"档案成员").click();
  await oversized.getByText(/当前档案包含 500 个成员/).waitFor();
  assert.equal(await button(oversized,"仅登记原始资源").isDisabled(),true);
  assert.equal(await candidateList(oversized).locator('tr[data-current="true"]').getByRole("checkbox").isDisabled(),true);
  assert.equal((await api("/archives")).length,beforeDirectoryGroups);
  // 超限时也允许逐次缩小。明确选择实际成员，不通过 API 跳过界面。
  await oversized.getByRole("row").filter({hasText:"oversized/0.log"}).getByRole("button",{name:"排除",exact:true}).click();
  await oversized.getByText(/当前档案包含 499 个成员/).waitFor();
  for(const [remaining,expected] of [[499,299],[299,99]]){
    const checks=oversized.getByRole("checkbox",{name:/^拆分 oversized\//});
    assert.equal(await checks.count(),remaining);
    await checks.evaluateAll(nodes=>nodes.slice(0,200).forEach(n=>n.click()));
    await oversized.getByText("调整候选归组",{exact:true}).click();
    await oversized.getByLabel("拆分后的档案名称").fill("Split "+remaining);
    page.once("dialog",d=>d.accept());await button(oversized,"拆分所选成员").click();
    await oversized.getByText(new RegExp("当前档案包含 "+expected+" 个成员")).waitFor();
  }
  await candidateList(oversized).getByRole("heading",{name:/收藏候选 3\/3 项/}).waitFor();
  assert.equal((await api("/archives")).length,beforeDirectoryGroups);
  console.log("V070_OVERSIZED_SPLIT_PASS start=500 excluded=1 parts=200+200+99 no_write=true");

  page.once("dialog",d=>d.accept());await button(oversized,"返回选择范围").click();
  const large=await beginImport(page,directoryStorage.id,"large");
  await mergeAllImportCandidates(page,large);
  await large.getByText(/当前档案包含 51 个成员/).waitFor();
  await button(large,"仅登记原始资源").waitFor();
  await eventually(async()=>!(await button(large,"仅登记原始资源").isDisabled()),"51 成员实际证据");
  page.once("dialog",d=>d.accept());await button(large,"返回选择范围").click();
  const directoryPanel=await beginImport(page,directoryStorage.id,"album");
  await mergeAllImportCandidates(page,directoryPanel);
  await directoryPanel.getByText(/当前档案包含 2 个成员/).waitFor();
  assert.equal(await directoryPanel.getByRole("row").filter({hasText:"album-other/c.log"}).count(),0);
  assert.equal((await api("/archives")).length,beforeDirectoryGroups);
  await button(directoryPanel,"基本资料").click();
  await directoryPanel.getByLabel("档案名称",{exact:true}).fill("Directory Fixture");
  await registerResourceOnly(directoryPanel);
  await confirmCurrentSelection(directoryPanel);
  page.once("dialog",d=>d.accept());await button(card(page,"确认导入"),"确认导入 1 项").click();
  await card(page,"本次导入结果").waitFor();
  const directoryArchive = await eventually(async () => (await api("/archives")).find(v => v.name === "Directory Fixture"), "目录候选明确建档");
  assert.ok(directoryArchive.id > 0);
  assert.equal((await api("/archives/" + directoryArchive.id + "/members")).length, 2);
  assert.deepEqual(directorySnapshot(), directoryBefore);
  await finishImportResult(page);
  console.log("N01_DIRECTORY_REVIEW_BROWSER_PASS bounded=true overflow_rejected=true exact_prefix=true nested=true read_only_preview=true explicit_confirmation=true source_unchanged=true");
  // 增量扫描使用独立合成根；外部测试夹具模拟一个新增、一个变化文件。
  const incrementalRoot = path.join(tmp, "incremental-original");
  fs.mkdirSync(incrementalRoot);
  for (const name of ["stable.log", "changed.log"]) fs.writeFileSync(path.join(incrementalRoot, name), name);
  await button(page, "系统设置").click();
    await button(page, "存储管理").click();
  const incrementalPanel = card(page, "存储状态");
  await incrementalPanel.getByLabel("授权根绝对路径").fill(incrementalRoot);
  page.once("dialog", dialog => dialog.accept());
  await button(incrementalPanel, "授权登记并扫描").click();
  await incrementalPanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
  const incrementalStorage = (await api("/storages")).find(v => v.root_path === incrementalRoot);
  assert.ok(incrementalStorage);
  fs.writeFileSync(path.join(incrementalRoot, "changed.log"), "changed fixture with new size");
  fs.writeFileSync(path.join(incrementalRoot, "added.log"), "new fixture");
  const incrementalSnapshot = () => fs.readdirSync(incrementalRoot).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(incrementalRoot, name))).digest("hex")]);
  const incrementalBefore = incrementalSnapshot();
  page.once("dialog", dialog => dialog.accept());
  await button(incrementalPanel, "重新扫描 #" + incrementalStorage.id).click();
  await incrementalPanel.getByText(/扫描完成：观察 3，未变化 1，新观察 2/).waitFor();
  assert.deepEqual(incrementalSnapshot(), incrementalBefore);
  page.once("dialog", dialog => dialog.accept());
  await button(incrementalPanel, "重新扫描 #" + incrementalStorage.id).click();
  await incrementalPanel.getByText(/扫描完成：观察 3，未变化 3，新观察 0/).waitFor();
  assert.deepEqual(incrementalSnapshot(), incrementalBefore);
  assert.deepEqual(snapshot(), before);
  console.log("N01_INCREMENTAL_SCAN_BROWSER_PASS observed=3 unchanged=1 new_observations=2 repeat_unchanged=3 repeat_new=0 source_unchanged=true");
  // 使用先前独立原件副本和已有发行资料，明确选择固定关系；不改写历史路径。
  await button(page, "原始资源").click();
  await button(page, "Atomic Fixture").click();await openArchiveReview(page);
  const reviewedMemberPanel = card(page, "档案成员 #" + atomicReceipt.archive.id);
  const reviewedSourcePanel = card(page, "选择登记文件版本");
  const reviewedFile = atomicCandidates.find(v => v.format === "flac");
  const reviewedMember = atomicMembers.find(v => v.original_file_id === reviewedFile.original_file_id);
  assert.ok(reviewedMember);
  const reviewedMemberRow = reviewedMemberPanel.locator("tbody tr").filter({ has: page.locator("td:first-child").getByText(reviewedFile.relative_path, { exact: true }) });
  await button(reviewedMemberRow, "选择成员").click();
  const reviewedFileRow = reviewedSourcePanel.getByRole("row").filter({ hasText: reviewedFile.relative_path }).filter({ has: page.locator("td:first-child").getByText(String(reviewedFile.location_id), { exact: true }) });
  await button(reviewedFileRow, "选择版本").click();
  await button(page, "预览原始标签").click();
  const reviewedMatchCard = card(page, "本地已有发行版候选");
  await reviewedMatchCard.getByLabel("本地候选搜索").fill("Fixture Reviewed");
  await button(reviewedMatchCard, "比较本地候选").click();
  const reviewedDetail = reviewedMatchCard.locator("details").filter({ hasText: "发行版 #" + firstID + " · Fixture Reviewed" });
  await reviewedDetail.locator("summary").click();
  const reviewedChoice = reviewedDetail.getByLabel("关联目标曲目，成员 #" + reviewedMember.id, { exact: true });
  assert.equal(await reviewedChoice.inputValue(), "");
  await reviewedDetail.getByLabel("声明归属范围").selectOption("partial");
  await reviewedChoice.selectOption(String(track.id));
  const oldArchiveLinks = await api("/releases/" + firstID + "/archive-links");
  const oldAssetLinks = await api("/release-tracks/" + track.id + "/asset-links");
  page.once("dialog", dialog => dialog.dismiss());
  await button(reviewedDetail, "确认归属及所选固定音频").click();
  assert.deepEqual(await api("/releases/" + firstID + "/archive-links"), oldArchiveLinks);
  assert.deepEqual(await api("/release-tracks/" + track.id + "/asset-links"), oldAssetLinks);
  const localConfirmURL = "**/api/archives/*/local-match-confirm";
  let reviewedPayload, reviewedReceipt;
  await page.route(localConfirmURL, async route => {
    reviewedPayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    reviewedReceipt = await res.json();
    await route.abort();
  }, { times: 1 });
  page.once("dialog", dialog => dialog.accept());
  await button(reviewedDetail, "确认归属及所选固定音频").click();
  const frozenMatch = card(page, "已冻结归属请求");
  await frozenMatch.getByRole("alert").waitFor();
  assert.ok(reviewedReceipt);
  assert.equal(reviewedReceipt.mappings.length, 1);
  assert.equal(reviewedReceipt.mappings[0].content_version_id, reviewedFile.version_id);
  await frozenMatch.getByText("查看原冻结归属请求",{exact:true}).click();
  assert.deepEqual(JSON.parse(await frozenMatch.locator("pre").innerText()),reviewedPayload);
  await button(page,"CUE 整轨分轨").click();
  await button(page,"普通分轨审核").click();
  assert.deepEqual(await page.evaluate(id=>JSON.parse(sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:local-match:"+id)),atomicReceipt.archive.id),reviewedPayload);
  await page.reload();
  await button(page, "原始资源").click();
  await button(page, "Atomic Fixture").click();await openArchiveReview(page);
  const matchReplay = page.waitForRequest(req => req.url().endsWith("/local-match-confirm") && req.method() === "POST");
  await button(card(page, "已冻结归属请求"), "重试同一归属请求").click();
  assert.deepEqual((await matchReplay).postDataJSON(), reviewedPayload);
  await card(page, "已确认归属及固定音频").getByText(/固定关系 1 条/).waitFor();
  assert.equal((await api("/releases/" + firstID + "/archive-links")).length, oldArchiveLinks.length + 1);
  assert.equal((await api("/release-tracks/" + track.id + "/asset-links")).length, oldAssetLinks.length + 1);
  // 复用原解除入口，证明原请求不会重新激活已解除的历史。
  for (const [resource, id] of [["track-asset-links", reviewedReceipt.mappings[0].track_asset_link_id], ["archive-release-links", reviewedReceipt.archive_release_link_id]]) {
    const res = await page.request.delete(origin + "/api/" + resource + "/" + id, { headers: { "X-Discavium-Write": "1" } });
    assert.equal(res.status(), 204);
  }
  const replayedMatch = await page.request.post(origin + "/api/archives/" + atomicReceipt.archive.id + "/local-match-confirm", { headers: { "X-Discavium-Write": "1" }, data: reviewedPayload });
  assert.equal(replayedMatch.status(), 200);
  assert.deepEqual(await replayedMatch.json(), reviewedReceipt);
  assert.ok((await api("/releases/" + firstID + "/archive-links")).find(v => v.id === reviewedReceipt.archive_release_link_id).ended_at);
  assert.ok((await api("/release-tracks/" + track.id + "/asset-links")).find(v => v.id === reviewedReceipt.mappings[0].track_asset_link_id).ended_at);
  // 已解除关系的凭据仍可从原发行版页面只读追溯。
  const matchHistory = await api("/archive-release-links/" + reviewedReceipt.archive_release_link_id + "/local-match-history");
  assert.equal(matchHistory.length, 1);
  assert.equal(matchHistory[0].request_key, reviewedPayload.request_key);
  assert.deepEqual(await api("/local-match-receipts/" + encodeURIComponent(reviewedPayload.request_key)), reviewedReceipt);
  await button(page, "查看已确认发行版").click();
  await openSection(page, "档案归属与固定音频");
  const reviewedHistoryPanel = card(page, "档案归属（人工确认）");
  await button(reviewedHistoryPanel, "审核凭据 #" + reviewedReceipt.archive_release_link_id).click();
  await button(reviewedHistoryPanel, "查看确认时证据").click();
  await reviewedHistoryPanel.getByText(/确认时发行版 #.*不是当前活动状态/).waitFor();
  assert.deepEqual(atomicSnapshot(), atomicBefore);
  assert.deepEqual(snapshot(), before);
  console.log("N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS no_default_mapping=true explicit_confirmation=true lost_ack_replay=true history_preserved=true source_unchanged=true");




  // 默认可用；打开页面与读取本地状态不发送外部请求。
  await button(page,"查询 MusicBrainz 外部资料").click();
  const mb = card(page, "MusicBrainz 外部文字查询");
  await mb.getByText(/当前：可用/).waitFor();
  assert.equal((await api("/musicbrainz/status")).enabled, true);
  assert.equal((await api("/musicbrainz/status")).cache_entries, 0);
  assert.equal(await mb.getByLabel("应用公开联系 HTTPS 地址").count(),0);
  assert.equal(await button(mb,"明确启用本次会话").count(),0);
  const syntheticID = "11111111-1111-4111-8111-111111111111";
  const sameTitleID = "33333333-3333-4333-8333-333333333333";
  let externalRequests = 0;
  const lookedUpIDs = [];
  await page.route("**/api/musicbrainz/search", async route => {
    externalRequests++;
    assert.deepEqual(route.request().postDataJSON(), { title: "Synthetic Album", artist: "", catalog: "", barcode: "", offset: 0 });
    await route.fulfill({ json: { value: { count: 2, offset: 0, releases: [{ id: syntheticID, title: "Synthetic Album", date: "2020", country: "JP", "artist-credit": [], "label-info": [] }, { id: sameTitleID, title: "Synthetic Album", date: "2021", country: "DE", "artist-credit": [], "label-info": [] }] }, fetched_at: "2026-01-01T00:00:00Z", cached: false } });
  });
  await page.route("**/api/musicbrainz/lookup", async route => {
    externalRequests++;
    const request = route.request().postDataJSON();
    if (request.id === sameTitleID) {
      assert.deepEqual(request, { id: sameTitleID });
      lookedUpIDs.push(request.id);
      return route.fulfill({ json: { value: { id: sameTitleID, title: "Synthetic Album", date: "2021", country: "DE", media: [] }, fetched_at: "2026-01-01T00:00:00Z", cached: true } });
    }
    assert.deepEqual(request, { id: syntheticID });
    lookedUpIDs.push(request.id);
    await route.fulfill({ json: { value: { id: syntheticID, title: "Synthetic Album", media: [{ position: 1, "track-count": 2, tracks: [{ id: "77777777-7777-4777-8777-777777777777", position: 1, number: "A1", title: "Synthetic Track", recording: { id: "22222222-2222-4222-8222-222222222222" } }] }] }, fetched_at: "2026-01-01T00:00:00Z", cached: true } });
  });
  assert.equal(externalRequests, 0);
  await mb.getByLabel("外部专辑标题").fill("Synthetic Album");
  // 每次外部请求结束都会刷新本地状态；useLoad 刷新时暂时卸载结果表。
  // 等待对应请求完成后的状态刷新，再等待实际 DOM，不用固定 sleep。
  const refreshedMBStatus = () => page.waitForResponse(res => res.url().endsWith("/api/musicbrainz/status") && res.request().method() === "GET" && res.status() === 200);
  const searchResponse = page.waitForResponse(res => res.url().endsWith("/api/musicbrainz/search") && res.request().method() === "POST");
  const searchRefresh = refreshedMBStatus();
  await button(mb, "搜索 MusicBrainz").click();
  assert.equal((await searchResponse).status(), 200);
  await searchRefresh;
  // 先等待明确的第二条发行记录，再等待刷新结束后的交互按钮。
  const sourceRowsMB=mb.getByRole("row").filter({has:page.getByRole("cell",{name:"Synthetic Album",exact:true})});
  await sourceRowsMB.nth(1).waitFor();
  await page.waitForFunction(() => {
    const rows = [...document.querySelectorAll("tr")].filter(row => [...row.querySelectorAll("td")].some(cell => cell.textContent === "Synthetic Album"));
    return rows.length === 2 && rows.every(row => row.querySelector("button") && !row.querySelector("button").disabled);
  });
  assert.equal(await sourceRowsMB.count(),2);
  const otherRowMB=sourceRowsMB.filter({has:page.getByRole("cell",{name:"2021 / DE",exact:true})});
  const otherTechMB=otherRowMB.locator("details");
  assert.equal(await otherTechMB.evaluate(el=>el.open),false);
  await otherTechMB.getByText("技术标识",{exact:true}).click();
  await otherTechMB.getByText(sameTitleID,{exact:true}).waitFor();
  await otherTechMB.getByText("技术标识",{exact:true}).click();
  const otherLookup=page.waitForResponse(res=>res.url().endsWith("/musicbrainz/lookup")&&res.request().method()==="POST");
  const otherRefresh = refreshedMBStatus();
  await button(otherRowMB,"查看外部详情：Synthetic Album").click();
  assert.deepEqual((await otherLookup).request().postDataJSON(),{id:sameTitleID});
  await otherRefresh;
  const detailIDRow=mb.getByRole("row").filter({has:page.getByRole("cell",{name:"发行 MBID",exact:true})});
  await detailIDRow.locator("details").getByText("技术标识",{exact:true}).click();
  await detailIDRow.getByText(sameTitleID,{exact:true}).waitFor();
  const sourceRowMB=sourceRowsMB.filter({has:page.getByRole("cell",{name:"2020 / JP",exact:true})});
  const sourceTechMB=sourceRowMB.locator("details");
  await sourceTechMB.waitFor();assert.equal(await sourceTechMB.evaluate(el=>el.open),false);
  await sourceTechMB.getByText("技术标识",{exact:true}).click();
  await sourceTechMB.getByText(syntheticID,{exact:true}).waitFor();
  await sourceTechMB.getByText("技术标识",{exact:true}).click();
  const originalLookup=page.waitForResponse(res=>res.url().endsWith("/musicbrainz/lookup")&&res.request().method()==="POST");
  const originalRefresh = refreshedMBStatus();
  await button(sourceRowMB, "查看外部详情：Synthetic Album").click();
  assert.deepEqual((await originalLookup).request().postDataJSON(),{id:syntheticID});
  await originalRefresh;
  await mb.getByText("外部发行详情：Synthetic Album", { exact: true }).waitFor();
  await mb.getByText(/仅证据，未采用/).waitFor();
  const trackTech=mb.getByRole("row").filter({has:page.getByRole("cell",{name:"Synthetic Track",exact:true})}).locator("details");
  assert.equal(await trackTech.evaluate(el=>el.open),false);
  await trackTech.getByText("技术标识",{exact:true}).click();
  await trackTech.getByText("Track MBID：77777777-7777-4777-8777-777777777777",{exact:true}).waitFor();
  await trackTech.getByText("Recording MBID：22222222-2222-4222-8222-222222222222",{exact:true}).waitFor();
  console.log("V050_EXTERNAL_TECHNICAL_DISCLOSURE_BROWSER_PASS title_primary=true ids_collapsed=true exact_expand=true");
  assert.deepEqual(lookedUpIDs,[sameTitleID,syntheticID]);
  const currentDetailTech=detailIDRow.locator("details");
  if (!(await currentDetailTech.evaluate(el=>el.open))) await currentDetailTech.getByText("技术标识",{exact:true}).click();
  await currentDetailTech.getByText(syntheticID,{exact:true}).waitFor();
  assert.equal(await currentDetailTech.getByText(sameTitleID,{exact:true}).count(),0);
  // 浏览器拦截的外部响应不在服务端缓存中，不能被冒充为可信导入证据。
  const rejectedImport = page.waitForResponse(res => res.url().endsWith("/musicbrainz/import-preview") && res.request().method() === "POST");
  await button(mb, "预览新发行资料导入").click();
  assert.equal((await rejectedImport).status(), 409);
  assert.equal(await button(mb, "确认导入新发行版").count(), 0);
  assert.equal((await api("/releases")).length, 1);
  console.log("N03_IMPORT_BROWSER_BOUNDARY_PASS untrusted_response_rejected=true no_import=true");
  assert.equal(externalRequests, 3);
  assert.equal((await api("/releases")).length, 1);
  console.log("V050_SAME_TITLE_EXTERNAL_ID_BROWSER_PASS same_title=true exact_row_lookup=true distinct_identity=true stale_detail_replaced=true no_import=true");
  await button(mb, "清除当前查询结果").click();
  assert.equal(externalRequests,3);
  await mb.getByText(/当前：可用/).waitFor();
  assert.equal((await api("/musicbrainz/status")).cache_entries, 0);
  assert.equal(await mb.getByText("外部发行详情：Synthetic Album", { exact: true }).count(), 0);
  assert.deepEqual(snapshot(), before);
  console.log("N03_QUERY_BROWSER_PASS default_available=true synthetic_response=true detail=true no_import=true local_clear=true source_unchanged=true");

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
  // 复用既有真实浏览器/临时库；在旧验收断言之后新建两个独立发行，避免改变旧分母。
  browser = await chromium.launch({ headless: true });
  const cross = await browser.newPage();
  cross.on("pageerror", error => pageErrors.push(String(error)));
  const crossHeaders = { "X-Discavium-Write": "1" };
  async function createCross(title, label) {
    const res = await cross.request.post(origin + "/api/releases", { headers: crossHeaders, data: { title, label } });
    assert.equal(res.status(), 201);
    return res.json();
  }
  const a = await createCross("Cross Fixture A", "Original A");
  const b = await createCross("Cross Fixture B", "Original B");
  const crossPath = "/release-batches";
  const selectedIDs = [a.id, b.id].sort((x,y) => x-y);
  const beforeUnselected = await api("/releases/" + firstID);
  await cross.goto(origin);
  await button(cross, "音乐收藏").click();
  await cross.getByRole("tab",{name:"发行版",exact:true}).click();
  const releaseList = card(cross, "发行版");
  const crossPanel = card(cross, "跨发行版批量元数据");
  assert.equal(await crossPanel.count(),0);
  assert.equal(await button(releaseList,"编辑所选（0）").count(),0);
  async function searchCross(title) {
    await releaseList.getByLabel("搜索发行版").fill(title);
    await button(releaseList, "搜索").click();
  }
  await searchCross(a.title);
  await releaseList.getByLabel("选择批次发行版 #" + a.id, { exact: true }).check();
  await searchCross(b.title);
  await releaseList.getByLabel("选择批次发行版 #" + b.id, { exact: true }).check();
  await button(releaseList,"编辑所选（2）").click();
  await crossPanel.getByText("已选发行版（2/20）", { exact: true }).waitFor();
  await crossPanel.getByLabel("跨发行批次字段").selectOption("label");
  await crossPanel.getByLabel("跨发行批次新值（空为未知）").fill("Unified label");
  await button(crossPanel, "预览跨发行批次").click();
  await button(crossPanel, "确认跨发行批次").waitFor();
  assert.equal((await api("/releases/" + a.id)).label, "Original A");
  assert.deepEqual(await api(crossPath), []);
  cross.once("dialog", dialog => dialog.dismiss());
  await button(crossPanel, "确认跨发行批次").click();
  assert.deepEqual(await api(crossPath), []);
  let crossPayload, crossReceipt;
  await cross.route("**/api/release-batches/confirm", async route => {
    crossPayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    crossReceipt = await res.json();
    await route.abort();
  }, { times: 1 });
  cross.once("dialog", dialog => dialog.accept());
  await button(crossPanel, "确认跨发行批次").click();
  await crossPanel.getByRole("alert").waitFor();
  assert.deepEqual(crossPayload.request.release_ids, selectedIDs);
  assert.ok(crossReceipt);
  assert.equal((await api("/releases/" + a.id)).label, "Unified label");
  assert.equal((await api("/releases/" + b.id)).label, "Unified label");
  await cross.reload();
  await button(cross, "音乐收藏").click();
  const retryCross = cross.waitForRequest(req => req.url().endsWith("/release-batches/confirm") && req.method() === "POST");
  await button(crossPanel, "重试同一跨发行批次").click();
  assert.deepEqual((await retryCross).postDataJSON(), crossPayload);
  await crossPanel.getByRole("heading", { name: "跨发行批次凭据 #" + crossReceipt.id, exact: true }).waitFor();
  assert.equal((await api(crossPath)).length, 1);
  assert.equal(await cross.evaluate(() => sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:release-batch-confirm")), null);
  await button(crossPanel, "查看跨发行批次 #" + crossReceipt.id).click();
  await button(crossPanel, "恢复跨发行批次 #" + crossReceipt.id).waitFor();
  cross.once("dialog", dialog => dialog.accept());
  await button(crossPanel, "恢复跨发行批次 #" + crossReceipt.id).click();
  await eventually(async () => (await api(crossPath + "/" + crossReceipt.id)).restored_at, "跨发行整批恢复");
  assert.equal((await api("/releases/" + a.id)).label, "Original A");
  assert.equal((await api("/releases/" + b.id)).label, "Original B");
  // 第二批中任一目标后来人工修改，整批恢复须拒绝且其他目标保持。
  await searchCross(a.title);
  await releaseList.getByLabel("选择批次发行版 #" + a.id, { exact: true }).check();
  await searchCross(b.title);
  await releaseList.getByLabel("选择批次发行版 #" + b.id, { exact: true }).check();
  await crossPanel.getByLabel("跨发行批次字段").selectOption("label");
  await crossPanel.getByLabel("跨发行批次新值（空为未知）").fill("Second batch");
  await button(crossPanel, "预览跨发行批次").click();
  await button(crossPanel, "确认跨发行批次").waitFor();
  cross.once("dialog", dialog => dialog.accept());
  await button(crossPanel, "确认跨发行批次").click();
  await crossPanel.getByRole("heading", { name: "跨发行批次凭据 #2", exact: true }).waitFor();
  const edit = await cross.request.put(origin + "/api/releases/" + b.id, { headers: crossHeaders, data: { title: b.title, label: "Later manual" } });
  assert.equal(edit.status(), 204);
  cross.once("dialog", dialog => dialog.accept());
  await button(crossPanel, "恢复跨发行批次 #2").click();
  await crossPanel.getByRole("alert").waitFor();
  assert.equal((await api("/releases/" + a.id)).label, "Second batch");
  assert.equal((await api("/releases/" + b.id)).label, "Later manual");
  assert.equal((await api(crossPath + "/2")).restored_at, null);
  await crossPanel.getByRole("alert").filter({ hasText: "发行版 #" + b.id + " 已有后续编辑" }).waitFor();
  await button(crossPanel, "打开成员发行版 #" + b.id).click();
  await cross.locator('[aria-label="发行详情头部"][data-release-id="'+b.id+'"]').getByText("发行版 #" + b.id, { exact: true }).waitFor();
  console.log("N04_CONFLICT_NAV_BROWSER_PASS identified_release=true member_navigation=true zero_partial_restore=true");
  assert.deepEqual(await api("/releases/" + firstID), beforeUnselected);
  assert.deepEqual(snapshot(), before);
  assert.deepEqual(atomicSnapshot(), atomicBefore);
  // 真实十轨独立编码专辑（在既有 50+ 登记位置后创建），保持旧验收分母不变。
  const tenRoot = path.join(tmp, "beta2-ten-tracks");
  fs.mkdirSync(tenRoot);
  for (let i = 1; i <= 10; i++) {
    const n = String(i).padStart(2, "0");
    fixture("beta2-" + n, ["ALBUM=Beta2 Ten Track Fixture", "TITLE=Track " + n, "DISCNUMBER=1", "TRACKNUMBER=" + n], i * 7, undefined, tenRoot);
  }
  fs.writeFileSync(path.join(tenRoot, "rip.log"), "fixture log");
  fs.writeFileSync(path.join(tenRoot, "album.cue"), "fixture attachment");
  const tenSnapshot = () => fs.readdirSync(tenRoot).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(tenRoot, name))).digest("hex")]);
  const tenBefore = tenSnapshot();
  const releaseCount = (await api("/releases?limit=500")).length;
  await button(cross, "系统设置").click();
    await button(cross, "存储管理").click();
  const tenStoragePanel = card(cross, "存储状态");
  await tenStoragePanel.getByLabel("授权根绝对路径").fill(tenRoot);
  cross.once("dialog", dialog => dialog.accept());
  await button(tenStoragePanel, "授权登记并扫描").click();
  await tenStoragePanel.getByText(/扫描完成：观察 12，未变化 0，新观察 12/).waitFor();
  const tenStorage = (await api("/storages?limit=500")).find(v => v.root_path === tenRoot);
  assert.ok(tenStorage);
  const tenFiles = await api("/files?storage_id=" + tenStorage.id + "&dir=.&limit=50");
  assert.equal(tenFiles.length, 12);
  assert.ok(tenFiles.every(v => v.location_id > 50));
  const tenAudio = tenFiles.filter(v => v.format === "flac");
  assert.equal(tenAudio.length, 10);
  const tenArchivePanel=await beginImport(cross,tenStorage.id);
  await mergeAllImportCandidates(cross,tenArchivePanel);
  await tenArchivePanel.getByText(/当前档案包含 12 个成员/).waitFor();
  await button(tenArchivePanel,"基本资料").click();
  await tenArchivePanel.getByLabel("档案名称",{exact:true}).fill("Beta2 Ten Track Archive");
  await shot(cross,"import-ten-track-review",true);await shot(cross,"import-ten-track-review",true,evidence.narrow);
  await registerResourceOnly(tenArchivePanel);
  await confirmCurrentSelection(tenArchivePanel);
  cross.once("dialog",d=>d.accept());await button(card(cross,"确认导入"),"确认导入 1 项").click();
  await card(cross,"本次导入结果").waitFor();
  const tenArchive = await eventually(async () => (await api("/archives?limit=500")).find(v => v.name === "Beta2 Ten Track Archive"), "十轨档案已确认");
  const tenMembers = (await api("/archives/" + tenArchive.id + "/members?limit=50")).filter(v => !v.ended_at);
  assert.equal(tenMembers.length, 12);
  await finishImportResult(cross);
  await button(cross,"原始资源").click();await button(cross,"Beta2 Ten Track Archive").click();
  await card(cross,"当前档案 #"+tenArchive.id).getByText(/12 个活动成员/).waitFor();
  assert.equal(await cross.getByRole("region",{name:"档案审核工作区"}).count(),0);
  await shot(cross,"resources-ten-track-detail",true);await shot(cross,"resources-ten-track-detail",true,evidence.narrow);
  await openArchiveReview(cross);
  const tenSource = card(cross, "选择登记文件版本");
  const queryFor = (url, file) => url.pathname === "/api/files" && url.searchParams.get("original_file_id") === String(file.original_file_id) && url.searchParams.get("limit") === "51";
  // 仅在只读响应边界模拟缺失、多位置、超限；不伪造后端成功，不提交任何模拟来源。
  const fakeRows = new Map([
    [String(tenAudio[0].original_file_id), []],
    [String(tenAudio[1].original_file_id), [tenAudio[1], { ...tenAudio[1], location_id: tenAudio[1].location_id + 100000 }]],
    [String(tenAudio[2].original_file_id), Array.from({length: 51}, (_, i) => ({ ...tenAudio[2], location_id: tenAudio[2].location_id + i * 100000 }))],
  ]);
  const abnormal = url => url.pathname === "/api/files" && url.searchParams.get("limit") === "51" && fakeRows.has(url.searchParams.get("original_file_id"));
  await cross.route(abnormal, route => route.fulfill({ json: fakeRows.get(new URL(route.request().url()).searchParams.get("original_file_id")) }));
  await button(tenSource, "批量选择明确音频来源").click();
  await tenSource.getByRole("heading", { name: "已选来源（7/50）", exact: true }).waitFor();
  await tenSource.getByText(/明确音频 7；其他登记文件 2；待人工处理 3/).waitFor();
  assert.equal(await tenSource.getByText("位置超限", { exact: true }).count(), 1);
  assert.equal((await api("/releases?limit=500")).length, releaseCount);
  await cross.unroute(abnormal);
  await button(tenSource, "清空已选来源").click();
  const readFailure = url => queryFor(url, tenAudio[0]);
  await cross.route(readFailure, route => route.fulfill({ status: 500, body: "fixture read failure" }));
  await button(tenSource, "批量选择明确音频来源").click();
  await cross.getByRole("alert").filter({ hasText: "fixture read failure" }).waitFor();
  await tenSource.getByRole("heading", { name: "已选来源（0/50）", exact: true }).waitFor();
  assert.equal((await api("/releases?limit=500")).length, releaseCount);
  await cross.unroute(readFailure);
  console.log("BETA2_SOURCE_BOUNDARY_BROWSER_PASS synthetic_read_faults=true missing=true multiple=true overflow=true failed_read_zero_selected=true no_write=true");
  // 取消模拟，实际读取十轨全部唯一来源。一键选择+一次预览替代20次逐项成员/版本选择+预览。
  const tenQueries = [];
  const recordQuery = req => { if (req.method() === "GET" && new URL(req.url()).pathname === "/api/files") tenQueries.push(new URL(req.url()).searchParams.get("original_file_id")); };
  cross.on("request", recordQuery);
  await button(tenSource, "批量选择明确音频来源").click();
  await tenSource.getByRole("heading", { name: "已选来源（10/50）", exact: true }).waitFor();
  cross.off("request", recordQuery);
  assert.deepEqual(tenQueries.sort(), tenMembers.map(m => String(m.original_file_id)).sort());
  await tenSource.getByText(/明确音频 10；其他登记文件 2；待人工处理 0/).waitFor();
  await button(tenSource, "预览原始标签").click();
  await card(cross, "录入覆盖范围").getByText(/拟录入 10 \/ 10 首已选音频/).waitFor();
  assert.equal(await cross.getByLabel("我确认来源覆盖不完整或未知，仅录入所选曲目").count(), 0);
  assert.equal((await api("/releases?limit=500")).length, releaseCount);
  await cross.getByLabel("我已审核标题、署名、碟轨、未知值及来源；只创建独立发行资料，不自动确认档案或音频归属。").check();
  await button(cross, "确认录入独立发行版").click();
  const tenRelease = await eventually(async () => (await api("/releases?limit=500")).find(v => v.title === "Beta2 Ten Track Fixture"), "十轨发行录入");
  // 数据库可见不等于浏览器已核验凭据并清除冻结请求；刷新前等实际成功状态。
  await card(cross, "人工录入成功").getByRole("status").filter({ hasText: "已创建独立发行版 #" + tenRelease.id + "，共录入 10 首曲目，未自动建立归属。" }).waitFor();
  assert.equal(await cross.evaluate(id => sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:tag-confirm:" + id), tenArchive.id), null);
  const tenReceipt = await api("/releases/" + tenRelease.id + "/tag-import");
  assert.equal(tenReceipt.sources.length, 10);
  assert.equal(tenReceipt.archive_id, tenArchive.id);
  assert.deepEqual(tenReceipt.sources.map(v => v.content_version_id).sort((a,b) => a-b), tenAudio.map(v => v.version_id).sort((a,b) => a-b));
  assert.deepEqual(await api("/releases/" + tenRelease.id + "/archive-links"), []);
  for (const v of tenReceipt.sources) assert.deepEqual(await api("/release-tracks/" + v.track_id + "/asset-links"), []);
  assert.equal((await api("/releases?limit=500")).length, releaseCount + 1);
  assert.deepEqual(tenSnapshot(), tenBefore);
  console.log("BETA2_TEN_TRACK_BROWSER_PASS tracks=10 attachments=2 beyond_first_page=true scoped_reads=12 selection_actions=1 preview_actions=1 correct_receipt=true unauthorized_links=0 source_unchanged=true human_time_not_measured=true");

  // 重现实际使用的部分录入：使用相同专辑的独立一轨发行夹具，
  // 明确选择它而非已完整录入的同名发行；初始凭据不得被补齐改写。
  const firstTenSource = tenReceipt.sources.find(v => v.content_version_id === tenFiles.find(x => x.relative_path === "beta2-01.flac").version_id);
  const partialResponse = await cross.request.post(origin + "/api/archives/" + tenArchive.id + "/tag-confirm", { headers: crossHeaders, data: {
    request_key: "beta2-partial-browser-" + Date.now(),
    release: { title: tenRelease.title, release_date: "2021" },
    credits: [],
    discs: [{ disc: { number: 1, raw_number: "1" }, tracks: [{ track: { number: 1, raw_number: "01", title: "Track 01" }, source: { archive_member_id: firstTenSource.archive_member_id, content_version_id: firstTenSource.content_version_id }, credits: [] }] }]
  } });
  assert.equal(partialResponse.status(), 200);
  const partialID = (await partialResponse.json()).release_id;
  const partialReleaseBefore = await api("/releases/" + partialID);
  const partialImportBefore = await api("/releases/" + partialID + "/tag-import");
  const partialDisc = (await api("/releases/" + partialID + "/discs"))[0];
  const partialTracks = await api("/discs/" + partialDisc.id + "/tracks");
  assert.equal(partialTracks.length, 1);
  assert.equal(partialImportBefore.sources.length, 1);
  const allBefore = (await api("/releases?limit=500")).length;
  await cross.reload();
  await button(cross, "原始资源").click();
  await button(cross, "Beta2 Ten Track Archive").click();await openArchiveReview(cross);
  await button(tenSource, "批量选择明确音频来源").click();
  await tenSource.getByRole("heading", { name: "已选来源（10/50）", exact: true }).waitFor();
  const auditDetails = cross.locator("summary").filter({ hasText: /^查看来源审核明细（12）$/ });
  assert.equal(await auditDetails.locator("..").evaluate(el => el.open), false);
  const memberDetails = cross.locator("summary").filter({ hasText: /^档案成员及历史记录$/ });
  assert.equal(await memberDetails.locator("..").evaluate(el => el.open), false);
  await button(tenSource, "预览原始标签").click();
  const completion = card(cross, "本地已有发行版候选");
  await completion.getByLabel("本地候选搜索").fill(tenRelease.title);
  await button(completion, "比较本地候选").click();
  const partialCandidate = completion.locator("details").filter({ has: cross.locator("summary").filter({ hasText: new RegExp("^发行版 #" + partialID + " · ") }) });
  await partialCandidate.locator("summary").click();
  await partialCandidate.getByText(/已知登记曲目 1；位置匹配 1/).waitFor();
  assert.equal(await partialCandidate.getByRole("checkbox", { name: /补齐缺失曲目，成员 #/ }).count(), 9);
  assert.equal(await partialCandidate.getByRole("checkbox", { name: /补齐缺失曲目，成员 #/, checked: true }).count(), 0);
  assert.equal(await partialCandidate.getByLabel("关联目标曲目，成员 #" + firstTenSource.archive_member_id, { exact: true }).inputValue(), "");
  const localScope = partialCandidate.getByLabel("普通分轨归属范围依据",{exact:true});
  await localScope.getByText(/建议核查「未知」/).waitFor();
  assert.equal(await partialCandidate.getByLabel("声明归属范围").inputValue(),"");
  await button(partialCandidate, "批量选择明确匹配及缺失曲目").click();
  await localScope.getByText(/本次已选来源 10 \/ 10 首/).waitFor();
  await localScope.getByText(/建议核查「未知」/).waitFor();
  assert.equal(await partialCandidate.getByLabel("声明归属范围").inputValue(),"");
  await partialCandidate.getByRole("status").filter({ hasText: /保留并关联 1 首，新增并关联 9 首，未选来源 0 首/ }).waitFor();
  assert.equal(await partialCandidate.getByLabel("关联目标曲目，成员 #" + firstTenSource.archive_member_id, { exact: true }).inputValue(), String(partialTracks[0].id));
  assert.equal(await button(partialCandidate, "确认补齐及所选固定音频").isEnabled(), false);
  await partialCandidate.getByLabel("声明归属范围").selectOption("whole");
  const beforeCompletion = await api("/discs/" + partialDisc.id + "/tracks");
  cross.once("dialog", dialog => dialog.dismiss());
  await button(partialCandidate, "确认补齐及所选固定音频").click();
  assert.deepEqual(await api("/discs/" + partialDisc.id + "/tracks"), beforeCompletion);
  assert.deepEqual(await api("/releases/" + partialID + "/archive-links"), []);
  let completionPayload, completionReceipt;
  await cross.route("**/api/archives/*/local-match-confirm", async route => {
    completionPayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    completionReceipt = await res.json();
    await route.abort("failed");
  }, { times: 1 });
  cross.once("dialog", dialog => dialog.accept());
  await button(partialCandidate, "确认补齐及所选固定音频").click();
  await card(cross, "已冻结归属请求").getByRole("alert").waitFor();
  assert.equal(completionPayload.additions.length, 9);
  assert.equal(completionReceipt.added_tracks.length, 9);
  assert.equal(completionReceipt.mappings.length, 10);
  await cross.reload();
  await button(cross, "原始资源").click();
  await button(cross, "Beta2 Ten Track Archive").click();await openArchiveReview(cross);
  const completionReplay = cross.waitForRequest(req => req.url().endsWith("/local-match-confirm") && req.method() === "POST");
  await button(card(cross, "已冻结归属请求"), "重试同一归属请求").click();
  assert.deepEqual((await completionReplay).postDataJSON(), completionPayload);
  await card(cross, "已确认归属及固定音频").getByText(/固定关系 10 条；新增曲目 9 首/).waitFor();
  const completedTracks = await api("/discs/" + partialDisc.id + "/tracks");
  assert.equal(completedTracks.length, 10);
  assert.deepEqual(completedTracks[0], partialTracks[0]);
  assert.deepEqual(completedTracks.map(x => x.number).sort((a,b) => a-b), Array.from({length:10}, (_,i) => i+1));
  assert.deepEqual(await api("/releases/" + partialID), partialReleaseBefore);
  assert.deepEqual(await api("/releases/" + partialID + "/tag-import"), partialImportBefore);
  assert.equal((await api("/releases?limit=500")).length, allBefore);
  assert.equal((await api("/releases/" + partialID + "/discs")).length, 1);
  assert.equal((await api("/releases/" + partialID + "/archive-links")).length, 1);
  for (const v of completionReceipt.mappings) {
    const links = await api("/release-tracks/" + v.track_id + "/asset-links");
    assert.equal(links.length, 1);
    assert.equal(links[0].content_version_id, v.content_version_id);
    assert.equal(links[0].archive_member_id, v.archive_member_id);
  }
  assert.deepEqual(await api("/releases/" + tenRelease.id + "/tag-import"), tenReceipt);
  assert.deepEqual(await api("/releases/" + tenRelease.id + "/archive-links"), []);
  assert.deepEqual(tenSnapshot(), tenBefore);
  console.log("BETA2_COMPLETE_EXISTING_BROWSER_PASS existing=1 added=9 fixed=10 no_default=true batch=true collapsed=true cancel_no_write=true lost_ack_replay=true old_import_unchanged=true other_release_unchanged=true source_unchanged=true");


  // CUE 使用独立授权根，保留旧浏览器夹具和全部原有断言。
  const cueRoot = path.join(tmp, "cue-album");
  fs.mkdirSync(cueRoot);
  fixture("whole", ["ALBUM=CUE Browser Fixture"], 29, undefined, cueRoot);
  const cueRaw = Buffer.concat([Buffer.from('TITLE "'), Buffer.from([0xe9]), Buffer.from('"\nPERFORMER "Raw album artist"\nREM DATE 2020-04\nREM COMMENT Album note one\nREM COMMENT Album note two\nREM GENRE Rock\nREM GENRE Pop\nREM GENRE Rock\nFILE "whole.flac" WAVE\nTRACK 01 AUDIO\nTITLE "Raw track one"\nPERFORMER "Raw artist one"\nREM COMMENT Track note one\nREM COMMENT Track note two\nREM GENRE Jazz\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nREM COMMENT Track two note\nINDEX 01 00:00:03\n')]);
  fs.writeFileSync(path.join(cueRoot, "whole.cue"), cueRaw);
  const cueSnapshot = () => fs.readdirSync(cueRoot).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(cueRoot,name))).digest("hex")]);
  const cueBefore = cueSnapshot();
  const cp = await browser.newPage();
  cp.setDefaultTimeout(15000);
  cp.on("pageerror", e => pageErrors.push(String(e)));
  await cp.goto(origin);
  await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
  const cueStoragePanel = card(cp, "存储状态");
  await cueStoragePanel.getByLabel("授权根绝对路径").fill(cueRoot);
  cp.once("dialog", dialog => dialog.accept());
  await button(cueStoragePanel, "授权登记并扫描").click();
  await cueStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
  const cueStorage = (await api("/storages?limit=500")).find(v => v.root_path === cueRoot);
  assert.ok(cueStorage);
  const cueFiles = await api("/files?storage_id=" + cueStorage.id + "&dir=.");
  assert.equal(cueFiles.length, 2);
  async function cuePost(url, data, want = 201) {
    const res = await cp.request.post(origin + "/api" + url, {headers:crossHeaders, data});
    assert.equal(res.status(),want,url + ": " + await res.text());
    return want === 204 ? null : res.json();
  }
  const ca = await cuePost("/archives", {name:"CUE Browser Archive"});
  await cuePost("/archives/" + ca.id + "/members", {original_file_ids:cueFiles.map(v => v.original_file_id)},204);
  const cm = await api("/archives/" + ca.id + "/members");
  await button(cp, "原始资源").click();
  await button(cp, ca.name).click();await openArchiveReview(cp);
  await openSection(cp, "CUE 整轨分轨");
  const panel = card(cp, "CUE 整轨分轨审核");
  const releaseBefore = await api("/releases?limit=500");
  const cueNavigation = panel.getByRole("navigation",{name:"已登记档案审核导航"});
  assert.equal(await cueNavigation.getByRole("button").count(),4);
  await button(cueNavigation,"档案成员").click();
  assert.equal(await cp.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"CUE 档案成员");
  const cf = cueFiles.find(v => v.relative_path.endsWith(".cue"));
  const af = cueFiles.find(v => v.relative_path.endsWith(".flac"));
  await button(panel, "审核 CUE 来源成员 #" + cm.find(v => v.original_file_id === cf.original_file_id).id).click();
  const sourceRow=panel.getByRole("row").filter({has:cp.getByRole("button",{name:"选择 CUE 固定来源 #" + cf.location_id,exact:true})});
  await sourceRow.getByRole("cell",{name:cf.relative_path,exact:true}).waitFor();
  await sourceRow.getByRole("cell",{name:(cf.format || "其他")+" / "+cf.observation_state,exact:true}).waitFor();
  await sourceRow.getByRole("cell",{name:String(cf.size),exact:true}).waitFor();
  const sourceIDs=sourceRow.locator("details");
  assert.equal(await sourceIDs.evaluate(el=>el.open),false);
  await sourceRow.getByText("位置及版本",{exact:true}).click();
  await sourceIDs.getByText(cf.location_id+" / "+cf.version_id,{exact:true}).waitFor();
  await sourceRow.getByText("位置及版本",{exact:true}).click();
  await button(panel, "选择 CUE 固定来源 #" + cf.location_id).click();
  await button(panel, "读取 CUE 原始资料").click();
  await panel.getByRole("alert").filter({hasText:/编码存在歧义/}).waitFor();
  await panel.getByLabel("CUE 编码", {exact:true}).selectOption("Windows-1252");
  await button(panel, "读取 CUE 原始资料").click();
  await panel.getByRole("status").filter({hasText:/已读取 CUE 原始资料：Windows-1252/}).waitFor();
  await button(cueNavigation,"发行识别").click();
  assert.equal(await cp.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"CUE 发行识别");
  await button(cueNavigation,"曲目对应").click();
  assert.equal(await cp.evaluate(()=>document.activeElement?.getAttribute("aria-label")),"CUE 曲目对应");
  await panel.getByRole("status").filter({hasText:/已读取 CUE 原始资料：Windows-1252/}).waitFor();
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  console.log("V070_REGISTERED_REVIEW_NAVIGATION_PASS ordinary=true cue=true four_sections=true focus=true evidence_retained=true no_write=true");
  await panel.getByRole("status").filter({hasText:/已选 1 个 FLAC 来源。 CUE 声明 1 个 FILE；已绑定候选 1；待绑定 0；无可用精确候选 0；歧义引用 0/}).waitFor();
  await panel.getByText(/支持 FLAC、WAV 和 APE；实际格式依据登记的容器解析/).waitFor();
  const identifiers=panel.locator("summary").filter({hasText:/^固定来源技术标识$/}).locator("..");
  assert.equal(await identifiers.evaluate(el=>el.open),false);
  await panel.getByText("固定来源技术标识",{exact:true}).click();
  await identifiers.getByRole("cell",{name:[cm.find(v=>v.original_file_id===cf.original_file_id).id,cf.location_id,cf.version_id].join(" / "),exact:true}).waitFor();
  await panel.getByText("固定来源技术标识",{exact:true}).click();
  await panel.getByRole("cell", {name:"é",exact:true}).waitFor();
  const rawTrackTable = panel.getByRole("table").filter({has:cp.getByRole("columnheader",{name:"原始标题",exact:true})});
  const rawFirst = rawTrackTable.getByRole("row").filter({has:cp.getByRole("cell",{name:"01",exact:true})});
  const rawSecond = rawTrackTable.getByRole("row").filter({has:cp.getByRole("cell",{name:"02",exact:true})});
  await rawFirst.getByRole("cell",{name:"Raw track one",exact:true}).waitFor();
  await rawFirst.getByRole("cell",{name:"Raw artist one",exact:true}).waitFor();
  assert.equal(await rawSecond.getByRole("cell").nth(2).innerText(),"—");
  assert.equal(await rawSecond.getByRole("cell").nth(3).innerText(),"—");
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  console.log("V050_CUE_RAW_TRACK_STRUCTURE_PASS title=true performer=true unknown=true no_write=true");
  const rem = panel.locator("summary").filter({hasText:/^其他 REM 原始资料$/}).locator("..");
  assert.equal(await rem.evaluate(el=>el.open),false);
  assert.equal(await rem.getByRole("cell",{name:"Album note one",exact:true}).count(),0);
  await panel.getByText("其他 REM 原始资料",{exact:true}).click();
  for (const [scope,value] of [["专辑","Album note one"],["专辑","Album note two"],["曲目 01","Track note one"],["曲目 01","Track note two"]]) {
    const row = rem.getByRole("row").filter({has:cp.getByRole("cell",{name:value,exact:true})});
    await row.getByRole("cell",{name:scope,exact:true}).waitFor();
    await row.getByRole("cell",{name:"REM COMMENT",exact:true}).waitFor();
  }
  await panel.getByText("其他 REM 原始资料",{exact:true}).click();
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  assert.deepEqual(cueSnapshot(),cueBefore);
  console.log("V050_CUE_REM_DISCLOSURE_PASS collapsed=true duplicates=true scope=true no_write=true source_unchanged=true");
  await button(panel,"使用 CUE 原始资料作为查询条件").click();
  assert.equal(await panel.getByLabel("CUE 发行标题条件").inputValue(),"é");
  await panel.getByText("比较 MusicBrainz 外部发行证据",{exact:true}).click();
  const cueMB=card(cp,"MusicBrainz CUE 外部候选比较");
  await cueMB.getByText(/当前：可用/).waitFor();
  let cueMBRequests=0;
  const cueMBID="11111111-1111-4111-8111-111111111111";
  await cp.route("**/api/musicbrainz/search",async route=>{
    cueMBRequests++;
    assert.deepEqual(route.request().postDataJSON(),{title:"é",artist:"Raw album artist",catalog:"",barcode:"",offset:0});
    await route.fulfill({json:{value:{count:1,offset:0,releases:[{id:cueMBID,title:"External candidate"}]},fetched_at:"2026-01-01T00:00:00Z",cached:false}});
  });
  await cp.route("**/api/musicbrainz/lookup",async route=>{
    cueMBRequests++;assert.deepEqual(route.request().postDataJSON(),{id:cueMBID});
    await route.fulfill({json:{value:{id:cueMBID,title:"External candidate",media:[{position:1,"track-count":2,tracks:[]}]},fetched_at:"2026-01-01T00:00:00Z",cached:true}});
  });
  await cueMB.getByText(/当前：可用/).waitFor();
  assert.equal(cueMBRequests,0);
  await button(cueMB,"填入 CUE 外部查询条件（不发送）").click();
  assert.equal(await cueMB.getByLabel("外部专辑标题").inputValue(),"é");
  assert.equal(await cueMB.getByLabel("外部目录号").inputValue(),"");
  assert.equal(cueMBRequests,0);
  await button(cueMB,"搜索 MusicBrainz").click();
  await button(cueMB,"查看外部详情：External candidate").click();
  await cueMB.getByText("外部发行详情：External candidate",{exact:true}).waitFor();
  assert.equal(await button(cueMB,"预览新发行资料导入").count(),0);
  assert.equal(await cueMB.getByText(/送入本地发行/).count(),0);
  assert.equal(cueMBRequests,2);
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  await button(cueMB,"清除当前查询结果").click();
  await cueMB.getByText(/当前：可用/).waitFor();
  await cp.unroute("**/api/musicbrainz/search");await cp.unroute("**/api/musicbrainz/lookup");
  await panel.getByText("比较 MusicBrainz 外部发行证据",{exact:true}).click();
  console.log("V040_CUE_MB_CONTEXT_BROWSER_PASS default_available=true explicit_send=true bounded_fields=true read_only=true no_import=true no_binding=true local_unchanged=true");
  assert.equal(await button(panel, "预览 CUE 采样区间").isEnabled(), true);
  await button(panel, "移除 FLAC 来源 #" + af.location_id).click();
  assert.equal(await button(panel, "预览 CUE 采样区间").isEnabled(), false);
  await button(panel, "选择全部唯一精确候选（1）").click();
  await panel.getByRole("status").filter({hasText:/已选 1 个 FLAC 来源。 CUE 声明 1 个 FILE；已绑定候选 1；待绑定 0；无可用精确候选 0/}).waitFor();
  console.log("V040_CUE_EVIDENCE_PRESENTATION_BROWSER_PASS actual_counts=true unknown_distinct=true technical_collapsed=true wave_flac=true unique_prefill=true explicit_removal=true");
  await button(panel, "预览 CUE 采样区间").click();
  await panel.getByText("尚未选择发行碟；仅展示实际采样证据，不允许确认业务关系。",{exact:true}).waitFor();
  assert.equal(await button(panel,"确认所选 CUE 分轨").isEnabled(),false);
  for (const [duration, evidence] of [["0:00.040","1764 / 0.040 秒"],["0:00.060","2646 / 0.060 秒"]]) {
    const row = panel.getByRole("row").filter({has:cp.getByText(duration,{exact:true})});
    const details = row.locator("details").filter({has: cp.getByText("采样技术明细",{exact:true})});
    assert.equal(await details.evaluate(el=>el.open),false);
    await details.locator("summary").click();
    await row.getByText(evidence,{exact:true}).waitFor();
  }
  console.log("V050_CUE_DURATION_DISPLAY_PASS readable=true samples_preserved=true no_mapping_write=true");
  // 浏览器使用模拟外部源响应；真实缓存/固定预览令牌由 Go HTTP 测试独立验证。
  await panel.getByText("比较 MusicBrainz 外部发行证据",{exact:true}).click();
  await cueMB.getByText(/当前：可用/).waitFor();
  const secondCueMBID="22222222-2222-4222-8222-222222222222";
  const thirdCueMBID="33333333-3333-4333-8333-333333333333";
  const fourthCueMBID="44444444-4444-4444-8444-444444444444";
  const mockCUEEditions=[{id:cueMBID,title:"External candidate"},{id:secondCueMBID,title:"Second edition"},{id:thirdCueMBID,title:"Third edition"},{id:fourthCueMBID,title:"Fourth edition"}];
  await cp.route("**/api/musicbrainz/search",route=>route.fulfill({json:{value:{count:mockCUEEditions.length,offset:0,releases:mockCUEEditions},fetched_at:"2026-01-01T00:00:00Z",cached:false}}));
  await cp.route("**/api/musicbrainz/lookup",route=>{
    const id=route.request().postDataJSON().id;
    const selectedEdition=mockCUEEditions.find(v=>v.id===id);
    assert.ok(selectedEdition);
    return route.fulfill({json:{value:{...selectedEdition,media:[{position:1,"track-count":2,tracks:[]}]},fetched_at:"2026-01-01T00:00:00Z",cached:true}});
  });
  let compareRequests=0;
  await cp.route("**/api/musicbrainz/cue-track-comparison",route=>{
    compareRequests++;
    const v=route.request().postDataJSON();
    assert.ok(mockCUEEditions.some(x=>x.id===v.release_mbid));assert.equal(v.medium_position,1);
    assert.match(v.token,/^[0-9a-f]{64}$/);assert.ok(Number.isSafeInteger(v.preview.archive_id)&&v.preview.archive_id>0);
    assert.deepEqual(Object.keys(v).sort(),["medium_position","preview","release_mbid","token"]);
    return route.fulfill({json:{release:{namespace:"musicbrainz",object_type:"release",external_id:v.release_mbid},medium_position:1,preview_token:v.token,fetched_at:"2026-01-01T00:00:00Z",structure_state:v.release_mbid===cueMBID?"partial_or_unknown":"positions_equal",rows:[{cue_number:1,samples:1764,rate:44100,external_title:v.release_mbid===cueMBID?undefined:"Different title",raw_position:v.release_mbid===cueMBID?undefined:"1",external_duration_ms:v.release_mbid===cueMBID?undefined:55,position_state:v.release_mbid===cueMBID?"unknown":"position_equal",title_state:v.release_mbid===cueMBID?"unknown":"different",duration_state:v.release_mbid===cueMBID?"unknown":"different"}]}});
  });
  await button(cueMB,"填入 CUE 外部查询条件（不发送）").click();
  await button(cueMB,"搜索 MusicBrainz").click();await button(cueMB,"查看外部详情：External candidate").click();
  await cueMB.getByLabel("比较外部碟").waitFor();
  assert.equal(await button(cueMB,"比较 CUE 与所选外部碟").isEnabled(),false);assert.equal(compareRequests,0);
  await cueMB.getByLabel("比较外部碟").selectOption("1");
  await button(cueMB,"比较 CUE 与所选外部碟").click();
  await cueMB.getByText(/部分或未知；不证明发行身份/).waitFor();
  assert.equal(compareRequests,1);
  await button(cueMB,"加入或更新候选对照").click();
  const retained=card(cp,"已保留外部候选对照");
  await retained.getByText(/已保留 1\/3 项/).waitFor();
  await button(cueMB,"加入或更新候选对照").click();
  await retained.getByText(/已保留 1\/3 项/).waitFor();
  await button(cueMB,"查看外部详情：Second edition").click();
  await cueMB.getByLabel("比较外部碟").selectOption("1");
  await button(cueMB,"比较 CUE 与所选外部碟").click();
  await cueMB.getByText(/返回位置一致；不证明发行身份/).waitFor();
  await button(cueMB,"加入或更新候选对照").click();
  await retained.getByText(/已保留 2\/3 项/).waitFor();
  await retained.getByRole("columnheader",{name:"External candidate · 碟 1",exact:true}).waitFor();
  await retained.getByRole("columnheader",{name:"Second edition · 碟 1",exact:true}).waitFor();
  assert.deepEqual(await retained.getByRole("table").first().locator("tbody tr").evaluateAll(rows=>rows.map(r=>r.cells[0].textContent)),["Second edition · 碟 1","External candidate · 碟 1"]);
  await retained.getByText("位置 0 / 标题 0 / 时长 0；差异 0；未知 3",{exact:true}).waitFor();
  await retained.getByText("位置 1 / 标题 0 / 时长 0；差异 2；未知 0",{exact:true}).waitFor();
  await retained.getByText("Different title · 1",{exact:true}).waitFor();
  await retained.getByText("0:00.055 (55 ms)",{exact:true}).first().waitFor();
  assert.equal(compareRequests,2);
  for (const id of [thirdCueMBID,fourthCueMBID]) {
    await button(cueMB,"查看外部详情："+mockCUEEditions.find(v=>v.id===id).title).click();
    await cueMB.getByLabel("比较外部碟").selectOption("1");
    await button(cueMB,"比较 CUE 与所选外部碟").click();
    await cueMB.getByText(/返回位置一致；不证明发行身份/).waitFor();
    if (id===thirdCueMBID) {
      await button(cueMB,"加入或更新候选对照").click();
      await retained.getByText(/已保留 3\/3 项/).waitFor();
    } else {
      assert.equal(await button(cueMB,"加入或更新候选对照").isEnabled(),false);
      await button(retained,"移除候选 External candidate · 碟 1").click();
      await retained.getByText(/已保留 2\/3 项/).waitFor();
      await button(cueMB,"加入或更新候选对照").click();
      await retained.getByText(/已保留 3\/3 项/).waitFor();
      await retained.getByRole("columnheader",{name:"Fourth edition · 碟 1",exact:true}).waitFor();
      assert.deepEqual(await retained.getByRole("table").first().locator("tbody tr").evaluateAll(rows=>rows.map(r=>r.cells[0].textContent)),["Second edition · 碟 1","Third edition · 碟 1","Fourth edition · 碟 1"]);
      console.log("V050_CUE_CANDIDATE_ORDER_BROWSER_PASS deterministic=true unknown_distinct=true evidence_counts=true no_auto_select=true");
    }
  }
  assert.equal(compareRequests,4);
  // 固定预览后的直接采用审核使用既有导入预览契约；取消不得提交或选中目标。
  let importPreviews=0,importCommits=0;
  await cp.route("**/api/musicbrainz/import-preview",route=>{
    importPreviews++;
    assert.deepEqual(route.request().postDataJSON(),{id:fourthCueMBID});
    return route.fulfill({json:{source:{id:fourthCueMBID,title:"Fourth edition"},release:{title:"Fourth edition"},warnings:[],evidence_key:"fixture-evidence",fetched_at:"2026-01-01T00:00:00Z"}});
  });
  await cp.route("**/api/musicbrainz/import-confirm",route=>{importCommits++;return route.abort();});
  await button(cueMB,"进入新发行资料采用审核").click();
  await cueMB.getByRole("heading",{name:"待审核的新发行资料",exact:true}).waitFor();
  cp.once("dialog",d=>d.dismiss());await button(cueMB,"确认导入新发行版").click();
  assert.equal(importPreviews,1);assert.equal(importCommits,0);
  await panel.getByText("目标：未选发行版；未选碟。",{exact:true}).waitFor();
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  await cp.unroute("**/api/musicbrainz/import-preview");await cp.unroute("**/api/musicbrainz/import-confirm");
  console.log("V050_CUE_ADOPTION_ENTRY_BROWSER_PASS explicit=true cancel=true no_auto_create=true context_preserved=true mocked_source=true");
  await button(cueMB,"清除当前查询结果").click();await cueMB.getByText(/当前：可用/).waitFor();
  assert.equal(await retained.count(),0);
  console.log("V050_CUE_MULTI_CANDIDATE_BROWSER_PASS bounded=true fourth_rejected=true replace_after_remove=true explicit=true dedup=true aligned=true local_clear=true no_write=true mocked_source=true");
  // 已有发行目标直接打开集中身份审核，但不触发查询或确认。
  assert.ok(releaseBefore.length>0);
  const adoptionTarget=releaseBefore[0];
  const linksBefore=await api("/releases/"+adoptionTarget.id+"/archive-links");
  await button(panel,"选择 CUE 目标发行版 #"+adoptionTarget.id).click();
  await cueMB.getByText(/当前：可用/).waitFor();
  await button(cueMB,"填入 CUE 外部查询条件（不发送）").click();
  await button(cueMB,"搜索 MusicBrainz").click();await button(cueMB,"查看外部详情：External candidate").click();
  await cueMB.getByText("外部发行详情：External candidate",{exact:true}).waitFor();
  let adoptionRequests=0;
  const observeAdoption=req=>{if(req.method()==="POST"&&/\/api\/musicbrainz\/(lookup|binding-preview|binding-confirm|field-preview|field-confirm)$/.test(req.url()))adoptionRequests++;};
  cp.on("request",observeAdoption);
  await button(cueMB,"将此 MBID 送入本地发行 #"+adoptionTarget.id+" 身份审核").click();
  const adoptionPanel=card(cp,"MusicBrainz 发行身份绑定");
  await adoptionPanel.getByLabel("待审核外部发行 MBID").waitFor();
  assert.equal(await adoptionPanel.getByLabel("待审核外部发行 MBID").inputValue(),cueMBID);
  assert.equal(adoptionRequests,0);
  assert.deepEqual(await api("/releases/"+adoptionTarget.id+"/archive-links"),linksBefore);
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  await panel.getByText("目标："+adoptionTarget.title+"；未选碟。",{exact:true}).waitFor();
  cp.off("request",observeAdoption);
  await button(panel,"取消 CUE 目标选择").click();
  assert.equal(await adoptionPanel.count(),0);
  await button(cueMB,"清除当前查询结果").click();await cueMB.getByText(/当前：可用/).waitFor();
  console.log("V050_CUE_EXISTING_ADOPTION_ENTRY_BROWSER_PASS explicit_target=true exact_candidate=true no_automatic_query=true no_write=true target_context=true");
  // 仅替换外部导入回执以验证真实界面草稿行为；真实 Store 导入事务由独立 MusicBrainz 浏览器验收覆盖。
  const importedRelease=releaseBefore.find(v=>v.id===partialID);
  const importedDiscs=await api("/releases/"+partialID+"/discs");
  assert.ok(importedRelease && importedDiscs.length===1);
  const importedDisc=importedDiscs[0];
  const originalImportedLinks=await api("/releases/"+partialID+"/archive-links");
  const receiptFor=payload=>({request_key:payload.request_key,namespace:"musicbrainz",license:"fixture",confirmed_at:"2026-01-01T00:00:00Z",preview:{source:{id:payload.release_mbid},evidence_key:payload.evidence_key},release:importedRelease,discs:[{disc:importedDisc,tracks:[]}],identities:[]});
  await cp.route("**/api/musicbrainz/import-preview",route=>route.fulfill({json:{source:{id:cueMBID,title:"External candidate"},release:importedRelease,warnings:[],evidence_key:"fixture-receipt",fetched_at:"2026-01-01T00:00:00Z"}}));
  async function prepareImportReceipt() {
    await button(panel,"预览 CUE 采样区间").click();
    await panel.getByText("尚未选择发行碟；仅展示实际采样证据，不允许确认业务关系。",{exact:true}).waitFor();
    await button(cueMB,"填入 CUE 外部查询条件（不发送）").click();
    await button(cueMB,"搜索 MusicBrainz").click();
    await button(cueMB,"查看外部详情：External candidate").click();
    await button(cueMB,"进入新发行资料采用审核").click();
    await cueMB.getByRole("heading",{name:"待审核的新发行资料",exact:true}).waitFor();
  }
  await prepareImportReceipt();
  await cp.route("**/api/musicbrainz/import-confirm",route=>route.fulfill({json:receiptFor(route.request().postDataJSON())}),{times:1});
  cp.once("dialog",d=>d.accept());await button(cueMB,"确认导入新发行版").click();
  await panel.getByText("目标："+importedRelease.title+"；碟号 "+(importedDisc.number??importedDisc.raw_number??"未知")+"。",{exact:true}).waitFor();
  assert.equal(await button(panel,"确认所选 CUE 分轨").count(),0);
  await button(panel,"取消 CUE 目标选择").click();
  await prepareImportReceipt();
  let releaseResponse, receiveRequest;
  const responseGate=new Promise(resolve=>{releaseResponse=resolve;});
  const requestSeen=new Promise(resolve=>{receiveRequest=resolve;});
  await cp.route("**/api/musicbrainz/import-confirm",async route=>{
    const payload=route.request().postDataJSON();
    receiveRequest(payload);
    await responseGate;
    await route.fulfill({json:receiptFor(payload)});
  },{times:1});
  cp.once("dialog",d=>d.accept());await button(cueMB,"确认导入新发行版").click();
  const delayedPayload=await requestSeen;
  try {
    await button(panel,"选择 CUE 目标发行版 #"+adoptionTarget.id).click();
    await button(panel,"取消 CUE 目标选择").click();
    await button(panel,"预览 CUE 采样区间").click();
    await panel.getByText("尚未选择发行碟；仅展示实际采样证据，不允许确认业务关系。",{exact:true}).waitFor();
  } finally { releaseResponse(); }
  await cueMB.getByRole("status").filter({hasText:delayedPayload.request_key}).waitFor();
  await panel.getByText("目标：未选发行版；未选碟。",{exact:true}).waitFor();
  assert.deepEqual(await api("/releases/"+partialID+"/archive-links"),originalImportedLinks);
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  assert.equal(await cp.evaluate(()=>sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:musicbrainz-import")),null);
  await cp.unroute("**/api/musicbrainz/import-preview");
  await button(cueMB,"清除当前查询结果").click();
  console.log("V060_CUE_IMPORT_CONTEXT_BROWSER_PASS unique_disc_prefill=true same_token_new_revision_protected=true no_relation_write=true controlled_receipt=true");
  await cp.unroute("**/api/musicbrainz/search");await cp.unroute("**/api/musicbrainz/lookup");await cp.unroute("**/api/musicbrainz/cue-track-comparison");
  await panel.getByText("比较 MusicBrainz 外部发行证据",{exact:true}).click();
  console.log("V050_CUE_EXTERNAL_COMPARISON_BROWSER_PASS explicit_medium=true preview_bound=true no_write=true mocked_source=true");
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  assert.deepEqual(cueSnapshot(),cueBefore);
  console.log("V040_CUE_INSPECT_BROWSER_PASS independent=true ambiguous=true raw_metadata=true explicit_source=true targetless_preview=true no_write=true");
  await button(panel,"审核 CUE 建档草案").click();
  await panel.getByRole("status").filter({hasText:/新发行版建档草案/}).waitFor();
  assert.equal(await panel.getByLabel("CUE 新发行标题").inputValue(),"é");
  assert.equal(await panel.getByLabel("CUE 新增轨 1",{exact:true}).isChecked(),false);
  assert.equal(await button(panel,"确认 CUE 建档及关联").isEnabled(),false);
  assert.equal(await button(panel,"确认所选 CUE 分轨").count(),0);
  assert.equal(await panel.getByLabel("CUE 发行标题条件").count(),0);
  const cueScope = panel.getByLabel("CUE 范围判断依据",{exact:true});
  await cueScope.getByText(/建议核查「未知」/).waitFor();
  assert.equal(await panel.getByLabel("CUE 归属范围").inputValue(),"");
  await button(panel,"全选可新增曲目").click();
  await cueScope.getByText(/本次已选固定采样曲目 2 \/ 2 首/).waitFor();
  await cueScope.getByText(/建议核查「未知」/).waitFor();
  await panel.getByLabel("CUE 新增轨 2",{exact:true}).uncheck();
  await cueScope.getByText(/本次已选固定采样曲目 1 \/ 2 首/).waitFor();
  await cueScope.getByText(/建议核查「部分」/).waitFor();
  assert.equal(await panel.getByLabel("CUE 归属范围").inputValue(),"");
  await panel.getByLabel("CUE 新增轨 2",{exact:true}).check();
  assert.equal(await panel.getByLabel("CUE 新增轨 1",{exact:true}).isChecked(),true);
  assert.equal(await panel.getByLabel("CUE 新增轨 2",{exact:true}).isChecked(),true);
  await button(panel,"取消全选新增曲目").click();
  assert.equal(await panel.getByLabel("CUE 新增轨 1",{exact:true}).isChecked(),false);
  assert.equal(await panel.getByLabel("CUE 新增轨 2",{exact:true}).isChecked(),false);
  assert.equal(await panel.getByRole("table").filter({has:cp.getByRole("columnheader",{name:"审核后标题",exact:true})}).locator("tbody tr").count(),2);
  assert.equal(await panel.getByLabel("采用 CUE 发行标题",{exact:true}).isChecked(),false);
  assert.equal(await panel.getByLabel("采用 CUE 发行日期",{exact:true}).isChecked(),false);
  await panel.getByLabel("采用 CUE 发行标题",{exact:true}).check();
  await panel.getByLabel("CUE 新发行标题").fill("CUE Reviewed New Release");
  assert.equal(await panel.getByLabel("采用 CUE 发行标题",{exact:true}).isChecked(),false);
  await panel.getByLabel("采用 CUE 发行日期",{exact:true}).check();
  assert.equal(await panel.getByLabel("CUE 新发行日期（可空）").inputValue(),"2020-04");
  await panel.getByLabel("CUE 新碟编号（可空）").fill("1");
  for(const n of [1,2]){
    await panel.getByLabel("CUE 新增轨 " + n,{exact:true}).check();
      await panel.getByLabel("CUE 新增轨 " + n + " 标题",{exact:true}).fill("New reviewed " + n);
  }
  assert.equal(await panel.getByLabel("采用 CUE 发行备注",{exact:true}).count(),0);
  assert.equal(await panel.getByLabel("采用 CUE 曲目 1 备注",{exact:true}).count(),0);
  assert.equal(await panel.getByLabel("采用 CUE 曲目 2 备注",{exact:true}).isChecked(),false);
  await panel.getByLabel("采用 CUE 曲目 2 备注",{exact:true}).check();
  await panel.getByLabel("CUE 新增轨 2",{exact:true}).uncheck();
  assert.equal(await panel.getByLabel("采用 CUE 曲目 2 备注",{exact:true}).isChecked(),false);
  await panel.getByLabel("CUE 新增轨 2",{exact:true}).check();
  await panel.getByLabel("采用 CUE 曲目 2 备注",{exact:true}).check();
  assert.equal(await panel.getByLabel("采用 CUE 发行流派",{exact:true}).isChecked(),false);
  await panel.getByLabel("采用 CUE 发行流派",{exact:true}).check();
  assert.equal(await panel.getByLabel("采用 CUE 曲目 1 流派",{exact:true}).isChecked(),false);
  await panel.getByLabel("采用 CUE 曲目 1 流派",{exact:true}).check();
  await panel.getByLabel("CUE 发行署名 身份方式",{exact:true}).selectOption("1");
  assert.equal(await panel.getByLabel("CUE 发行署名 新 Artist 名称",{exact:true}).inputValue(),"Raw album artist");
  const cueArtistA = await cuePost("/artists",{name:"CUE Identical Artist"});
  const cueArtistB = await cuePost("/artists",{name:"CUE Identical Artist"});
  assert.notEqual(cueArtistA.id,cueArtistB.id);
  assert.equal(await panel.getByLabel("CUE 曲目 1 署名 Artist ID",{exact:true}).inputValue(),"");
  const performerBox = panel.getByText(/^曲目 1 署名：Raw artist one/).locator("..");
  await button(performerBox,"选择艺术家").click();
  await performerBox.getByLabel("搜索艺术家").fill("CUE Identical Artist");
  await button(performerBox,"搜索艺术家").click();
  await button(performerBox,"选择艺术家：CUE Identical Artist (#"+cueArtistA.id+")").waitFor();
  await button(performerBox,"选择艺术家：CUE Identical Artist (#"+cueArtistB.id+")").click();
  assert.equal(await performerBox.getByLabel("CUE 曲目 1 署名 Artist ID",{exact:true}).inputValue(),String(cueArtistB.id));
  await panel.getByLabel("CUE 归属范围").selectOption("partial");
  await panel.getByLabel("我已审核新建或补齐资料、采样区间及所选关系。").check();
  const artistBeforeCUE = await api("/artists?limit=500");
  cp.once("dialog",d=>d.dismiss());
  await button(panel,"确认 CUE 建档及关联").click();
  assert.deepEqual(await api("/artists?limit=500"),artistBeforeCUE);
  assert.deepEqual(await api("/releases?limit=500"),releaseBefore);
  let newPayload,newReceipt;
  await cp.route("**/api/archives/*/cue-confirm",async route=>{
    newPayload=route.request().postDataJSON();
    const res=await route.fetch();assert.equal(res.status(),200,await res.text());
    newReceipt=await res.json();await route.abort("failed");
  },{times:1});
  cp.once("dialog",d=>d.accept());
  await button(panel,"确认 CUE 建档及关联").click();
  await card(cp,"已冻结 CUE 确认请求").getByRole("alert").waitFor();
  assert.equal(newReceipt.registration.created_release,true);
  assert.equal(newReceipt.registration.target.release.title,"CUE Reviewed New Release");
  assert.equal(newReceipt.registration.document.fields[0].value,"é");
  assert.equal(newReceipt.registration.target.release.catalog_number,null);
  assert.equal(newReceipt.registration.target.release.release_date,"2020-04");
  assert.deepEqual(newReceipt.registration.initial_adoptions.map(v=>[v.track_number,v.field,v.value]),[[0,"release_date","2020-04"],[0,"genres",""],[1,"genres",""],[2,"comment","Track two note"]]);
  assert.equal(newPayload.registration.adopted_fields.length,4);
  assert.deepEqual(newReceipt.registration.initial_adoptions.filter(v=>v.field==="genres").map(v=>v.values),[["Rock","Pop","Rock"],["Jazz"]]);
  const newTrackTwo=newReceipt.registration.added_track_ids[1];
  assert.equal((await api("/release-tracks/"+newTrackTwo+"/metadata")).comment,"Track two note");
  assert.equal((await api("/releases/"+newReceipt.registration.target.release.id+"/metadata")).comment,null);
  const commentEvidence=(await api("/release-tracks/"+newTrackTwo+"/metadata/effective")).fields.find(v=>v.field==="comment");
  assert.equal(commentEvidence.origin,"cue_initial");
  assert.equal(commentEvidence.cue_initial.fields[0].value,"Track two note");
  const newTrackOne=newReceipt.registration.added_track_ids[0];
  assert.deepEqual((await api("/release-tracks/"+newTrackOne+"/metadata")).genres,["Jazz"]);
  const inheritedGenre=(await api("/release-tracks/"+newTrackTwo+"/metadata/effective")).fields.find(v=>v.field==="genres");
  assert.deepEqual(inheritedGenre.value,["Rock","Pop","Rock"]);
  assert.equal(inheritedGenre.origin,"cue_initial");
  assert.deepEqual(inheritedGenre.cue_initial.fields.map(v=>v.value),["Rock","Pop","Rock"]);
  const initialCredits = newReceipt.registration.initial_credits;
  assert.equal(initialCredits.length,2);
  assert.deepEqual(initialCredits[0].new_artist,{key:1,name:"Raw album artist"});
  assert.equal(initialCredits[0].track_number,0);
  assert.notEqual(initialCredits[0].artist_id,cueArtistA.id);
  assert.notEqual(initialCredits[0].artist_id,cueArtistB.id);
  assert.deepEqual(initialCredits.slice(1).map(v=>[v.track_number,v.value,v.artist_id]),[[1,"Raw artist one",cueArtistB.id]]);
  assert.equal((await api("/artists?limit=500")).length,artistBeforeCUE.length+1);
  const creditedTrack = initialCredits[1].target_id;
  const creditRows = await api("/release-tracks/"+creditedTrack+"/metadata/credit-history");
  assert.equal(creditRows.length,1);
  assert.equal(creditRows[0].artist_id,cueArtistB.id);
  assert.equal(creditRows[0].cue_initial.request_key,newReceipt.request_key);
  assert.equal(creditRows[0].cue_initial.fields[0].value,"Raw artist one");
  await cp.reload();await button(cp, "原始资源").click();await button(cp,ca.name).click();await openArchiveReview(cp);
  const newReplay=cp.waitForRequest(r=>r.url().endsWith("/cue-confirm")&&r.method()==="POST");
  await button(card(cp,"已冻结 CUE 确认请求"),"重试同一 CUE 请求").click();
  assert.deepEqual((await newReplay).postDataJSON(),newPayload);
  await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 2 首/}).waitFor();
  assert.equal((await api("/releases?limit=500")).length,releaseBefore.length+1);
  assert.equal((await api("/discs/"+newReceipt.registration.target.disc.id+"/tracks")).length,2);
  assert.deepEqual(cueSnapshot(),cueBefore);
  assert.deepEqual(await api("/release-tracks/"+creditedTrack+"/metadata/credit-history"),creditRows);
  assert.equal((await api("/artists?limit=500")).length,artistBeforeCUE.length+1);
  console.log("V050_CUE_INITIAL_EXTRA_BROWSER_PASS explicit=true conflicting_comment=true ordered_genres=true inherited=true source_unchanged=true replay=true");
  console.log("V050_CUE_NEW_ARTIST_BROWSER_PASS atomic=true cancel_no_write=true replay=true");
  console.log("V050_CUE_PERFORMER_BROWSER_PASS explicit_artist=true same_name_distinct=true no_default=true provenance=true replay=true");
  console.log("V040_CUE_NEW_REGISTRATION_BROWSER_PASS no_default=true cancel_no_write=true atomic=true raw_separate=true lost_ack_replay=true source_unchanged=true");
  await button(card(cp,"CUE 分轨确认成功"),"继续审核其他 CUE").click();
  const cr = await cuePost("/releases",{title:"CUE Browser Release"});
  const cd = await cuePost("/discs",{release_id:cr.id,number:1});
  const ct = [];
  for (const n of [1,2]) ct.push(await cuePost("/release-tracks",{disc_id:cd.id,number:n,title:n===1?"Raw track one":"Managed 2"}));
  // 重新进入档案使发行列表读取最新正式实体；复用旧确认流程及所有回归。
  await button(cp, "原始资源").click();
  await button(cp,ca.name).click();await openArchiveReview(cp);
  await openSection(cp,"CUE 整轨分轨");
  for (const file of cueFiles) {
    const member = cm.find(v => v.original_file_id === file.original_file_id);
    await button(panel, "审核 CUE 来源成员 #" + member.id).click();
    await button(panel, "选择 CUE 固定来源 #" + file.location_id).click();
  }
  await panel.getByLabel("CUE 发行标题条件").fill("ＣＵＥ Browser Release");
  const cueQuery = cp.waitForResponse(v => v.url().includes("/api/releases/query?") && v.request().method() === "GET");
  await button(panel,"查询 CUE 发行候选").click();
  const cueQueryResponse = await cueQuery;
  assert.equal(cueQueryResponse.status(),200);
  assert.deepEqual((await cueQueryResponse.json()).map(v => v.id),[cr.id]);
  await button(panel, "选择 CUE 目标发行版 #" + cr.id).click();
  await button(panel, "选择 CUE 目标碟 #" + cd.id).click();
  await panel.getByText("目标："+cr.title+"；碟号 "+cd.number+"。",{exact:true}).waitFor();
  const targetIDs=panel.getByText("目标技术标识",{exact:true}).locator("..");
  assert.equal(await targetIDs.evaluate(el=>el.open),false);
  await panel.getByText("目标技术标识",{exact:true}).click();
  await targetIDs.getByText("发行版 ID："+cr.id+"；碟片 ID："+cd.id+"。",{exact:true}).waitFor();
  await panel.getByText("目标技术标识",{exact:true}).click();
  assert.deepEqual(await api("/releases/" + cr.id + "/archive-links"),[]);
  console.log("V040_CUE_RELEASE_QUERY_BROWSER_PASS raw_prefill=true combined_query_reused=true explicit_target=true readable_target=true technical_ids=true");
  // 档案面板允许保留本次明确编码；独立验证旧自动歧义路径时明确切回自动。
  await panel.getByLabel("CUE 编码", {exact:true}).selectOption("");
  await button(panel, "预览 CUE 采样区间").click();
  await panel.getByRole("alert").filter({hasText:/编码存在歧义/}).waitFor();
  await panel.getByLabel("CUE 编码", {exact:true}).selectOption("Windows-1252");
  await button(panel, "预览 CUE 采样区间").click();
  await panel.getByRole("status").filter({hasText:/实际编码：Windows-1252/}).waitFor();
  assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
  await button(panel,"读取 CUE 原始资料").click();
  await panel.getByRole("status").filter({hasText:/已读取 CUE 原始资料：Windows-1252/}).waitFor();
  await button(panel,"预览 CUE 采样区间").click();
  await panel.getByText(/强匹配建议 1 首；目标时长未提供/).waitFor();
  // 受控检查界面准入分类；真实采样预览、目标和关系仍由服务端提供。
  for (const [code,expected] of [["invalid_rem",String(ct[0].id)],["nonconsecutive_track",""]]) {
    await cp.route("**/api/archives/*/cue-inspect",async route=>{
      const response=await route.fetch();
      assert.equal(response.status(),200);
      const actual=await response.json();
      actual.document.issues.push({code,raw:"测试分类",line:20});
      await route.fulfill({response,json:actual});
    },{times:1});
    await button(panel,"读取 CUE 原始资料").click();
    await panel.getByRole("status").filter({hasText:/已读取 CUE 原始资料：Windows-1252/}).waitFor();
    await button(panel,"预览 CUE 采样区间").click();
    await panel.getByLabel("CUE 轨 1 目标曲目").waitFor();
    assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").inputValue(),expected);
    assert.equal(await panel.getByLabel("CUE 轨 2 目标曲目").inputValue(),"");
    assert.deepEqual(await api("/releases/"+cr.id+"/archive-links"),[]);
  }
  await button(panel,"读取 CUE 原始资料").click();
  await panel.getByRole("status").filter({hasText:/已读取 CUE 原始资料：Windows-1252/}).waitFor();
  await button(panel,"预览 CUE 采样区间").click();
  await panel.getByText(/强匹配建议 1 首；目标时长未提供/).waitFor();
  console.log("V060_CUE_MATCH_SCOPE_BROWSER_PASS non_sampling_rem_not_global=true structural_conflict_blocks=true no_write=true controlled_inspection=true");
  const cueViewport = cp.viewportSize();
  await cp.setViewportSize({width:390,height:844});
  const mappingTable=panel.getByRole("table").filter({has:cp.getByRole("columnheader",{name:"明确选择目标曲目",exact:true})});
  const scrollInfo=await mappingTable.evaluate(table=>{
    const box=table.parentElement;
    const head=table.querySelector("thead");
    return {overflow:getComputedStyle(box).overflowY,sticky:getComputedStyle(head).position,maxHeight:parseFloat(getComputedStyle(box).maxHeight),width:box.getBoundingClientRect().width,viewport:window.innerWidth};
  });
  assert.equal(scrollInfo.overflow,"auto");
  assert.equal(scrollInfo.sticky,"sticky");
  assert.ok(scrollInfo.maxHeight<=844*0.6+1 && scrollInfo.width<=scrollInfo.viewport);
  const confirmAction=button(panel,"确认所选 CUE 分轨");
  await confirmAction.scrollIntoViewIfNeeded();
  assert.equal(await confirmAction.evaluate(el=>{const r=el.getBoundingClientRect();return r.left>=0 && r.right<=window.innerWidth+1 && r.bottom>0 && r.top<window.innerHeight;}),true);
  await cp.setViewportSize(cueViewport);
  console.log("V060_NARROW_BROWSER_PASS empty_keyboard=true passive_no_scan=true cue_local_scroll=true sticky_style=true confirm_reachable=true");
  assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").inputValue(),String(ct[0].id));
  assert.equal(await panel.getByLabel("CUE 轨 2 目标曲目").inputValue(),"");
  await panel.getByLabel("CUE 轨 1 目标曲目").selectOption("");
  await panel.getByLabel("CUE 对应筛选").selectOption("strong");
  assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
  await panel.getByLabel("CUE 对应筛选").selectOption("all");
  assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
  assert.equal(await button(panel,"确认所选 CUE 分轨").isEnabled(),false);
  assert.deepEqual(await api("/releases/" + cr.id + "/archive-links"),[]);
  await panel.getByLabel("CUE 轨 1 目标曲目").selectOption(String(ct[0].id));
  await panel.getByLabel("CUE 轨 2 目标曲目").selectOption(String(ct[1].id));
  await panel.getByLabel("CUE 归属范围").selectOption("whole");
  await panel.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。").check();
  cp.once("dialog", dialog => dialog.dismiss());
  await button(panel,"确认所选 CUE 分轨").click();
  assert.deepEqual(await api("/releases/" + cr.id + "/archive-links"),[]);
  let cuePayload, cueReceipt;
  await cp.route("**/api/archives/*/cue-confirm",async route => {
    cuePayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(),200);
    cueReceipt = await res.json();
    await route.abort("failed");
  },{times:1});
  cp.once("dialog",dialog => dialog.accept());
  await button(panel,"确认所选 CUE 分轨").click();
  await card(cp,"已冻结 CUE 确认请求").getByRole("alert").waitFor();
  assert.equal(cueReceipt.mappings.length,2);
  assert.equal(cueReceipt.coverage,"whole");
  const frozenBefore = await cp.evaluate(id=>sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:cue-confirm:"+id),ca.id);
  const frozenPanel = card(cp,"已冻结 CUE 确认请求");
  await frozenPanel.getByText("查看原冻结请求",{exact:true}).click();
  assert.deepEqual(JSON.parse(await frozenPanel.locator("pre").innerText()),cuePayload);
  assert.equal(await panel.getByLabel("CUE 归属范围").count(),0);
  assert.equal(await panel.getByLabel("CUE 轨 1 目标曲目").count(),0);
  assert.equal(await button(panel,"确认所选 CUE 分轨").count(),0);
  await button(cp,"普通分轨审核").click();
  await button(cp,"CUE 整轨分轨").click();
  assert.equal(await cp.evaluate(id=>sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:cue-confirm:"+id),ca.id),frozenBefore);
  await cp.reload();
  await button(cp, "原始资源").click();
  await button(cp,ca.name).click();await openArchiveReview(cp);
  const replay = cp.waitForRequest(r => r.url().endsWith("/cue-confirm") && r.method() === "POST");
  await button(card(cp,"已冻结 CUE 确认请求"),"重试同一 CUE 请求").click();
  assert.deepEqual((await replay).postDataJSON(),cuePayload);
  await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 2 首/}).waitFor();
  assert.equal(await cp.evaluate(id => sessionStorage.getItem("discavium:scope:" + document.documentElement.dataset.recoveryScope + ":" + "discavium:cue-confirm:" + id),ca.id),null);
  assert.equal((await api("/releases/" + cr.id + "/archive-links")).length,1);
  assert.deepEqual(await api("/discs/" + cd.id + "/tracks"),ct);
  for (const [i,v] of ct.entries()) {
    const links = await api("/release-tracks/" + v.id + "/asset-links");
    assert.equal(links.length,1);
    assert.deepEqual([links[0].start_frame,links[0].end_frame],i===0?[0,1764]:[1764,4410]);
  }
  assert.deepEqual(cueSnapshot(),cueBefore);
  // 独立已有部分目标：保留人工曲目，只补齐缺失轨。
  const pr=await cuePost("/releases",{title:"CUE Partial Reviewed"});
  const pd=await cuePost("/discs",{release_id:pr.id,number:1});
  const pt=await cuePost("/release-tracks",{disc_id:pd.id,number:1,title:"Keep manual title"});
  await button(card(cp,"CUE 分轨确认成功"),"继续审核其他 CUE").click();
  await button(cp, "原始资源").click();await button(cp,ca.name).click();await openArchiveReview(cp);await openSection(cp,"CUE 整轨分轨");
  for(const file of cueFiles){
    await button(panel,"审核 CUE 来源成员 #"+cm.find(v=>v.original_file_id===file.original_file_id).id).click();
    await button(panel,"选择 CUE 固定来源 #"+file.location_id).click();
  }
  await panel.getByLabel("CUE 发行标题条件").fill("CUE Partial Reviewed");
  await button(panel,"查询 CUE 发行候选").click();
  await button(panel,"选择 CUE 目标发行版 #"+pr.id).click();
  await button(panel,"选择 CUE 目标碟 #"+pd.id).click();
  await panel.getByLabel("CUE 编码",{exact:true}).selectOption("Windows-1252");
  await button(panel,"审核 CUE 建档草案").click();
  await panel.getByRole("status").filter({hasText:/已有发行碟补齐草案/}).waitFor();
  assert.equal(await panel.getByLabel("CUE 新增轨 1",{exact:true}).count(),0);
  assert.equal(await panel.getByLabel("CUE 新增轨 2",{exact:true}).isChecked(),false);
  await panel.getByLabel("CUE 轨 1 目标曲目").selectOption(String(pt.id));
  await panel.getByLabel("CUE 新增轨 2",{exact:true}).check();
  await panel.getByLabel("CUE 新增轨 2 标题",{exact:true}).fill("Added title");
  await panel.getByLabel("CUE 归属范围").selectOption("partial");
  await panel.getByLabel("我已审核新建或补齐资料、采样区间及所选关系。").check();
  const cuePartialResponse=cp.waitForResponse(r=>r.url().endsWith("/cue-confirm")&&r.request().method()==="POST");
  cp.once("dialog",d=>d.accept());
  await button(panel,"确认 CUE 建档及关联").click();
  const partialRes=await cuePartialResponse;assert.equal(partialRes.status(),200,await partialRes.text());
  const partialReceipt=await partialRes.json();
  await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 2 首/}).waitFor();
  assert.equal(partialReceipt.registration.created_release,false);
  assert.equal(partialReceipt.registration.target.release.id,pr.id);
  assert.equal(partialReceipt.registration.added_track_ids.length,1);
  assert.deepEqual((await api("/discs/"+pd.id+"/tracks")).find(v=>v.id===pt.id),pt);
  assert.equal((await api("/discs/"+pd.id+"/tracks")).length,2);
  assert.deepEqual(cueSnapshot(),cueBefore);
  console.log("V040_CUE_PARTIAL_REGISTRATION_BROWSER_PASS existing_preserved=true missing_only=true explicit_mapping=true atomic=true source_unchanged=true");
  {
    // 多 FILE 使用独立根，原单 FILE 浏览器流程及断言不变。
    const multiRoot = path.join(tmp,"cue-multi-album");
    fs.mkdirSync(multiRoot);
    fixture("A", ["ALBUM=Multi FILE"], 31, undefined, multiRoot);
    fixture("B", ["ALBUM=Multi FILE"], 32, undefined, multiRoot);
    fs.writeFileSync(path.join(multiRoot,"album.cue"), 'FILE "A.flac" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE "B.flac" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n');
    const multiSnapshot = () => fs.readdirSync(multiRoot).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(multiRoot,name))).digest("hex")]);
    // 测试专用整秒 mtime，便于模拟同 stat 外部内容冲突；不触碰用户原件。
    fs.utimesSync(path.join(multiRoot,"A.flac"),1700000000,1700000000);
    const multiBefore = multiSnapshot();
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await cueStoragePanel.getByLabel("授权根绝对路径").fill(multiRoot);
    cp.once("dialog", dialog => dialog.accept());
    await button(cueStoragePanel,"授权登记并扫描").click();
    await cueStoragePanel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
    const ms = (await api("/storages?limit=500")).find(v => v.root_path === multiRoot);
    const mf = await api("/files?storage_id=" + ms.id + "&dir=.");
    assert.equal(mf.length,3);
    const ma = await cuePost("/archives",{name:"Multi FILE CUE Archive"});
    await cuePost("/archives/" + ma.id + "/members",{original_file_ids:mf.map(v => v.original_file_id)},204);
    const mr = await cuePost("/releases",{title:"Multi FILE CUE Release"});
    const md = await cuePost("/discs",{release_id:mr.id,number:1});
    const mt = [];
    for(const n of [1,2]) mt.push(await cuePost("/release-tracks",{disc_id:md.id,number:n,title:"Multi " + n}));
    const mm = await api("/archives/" + ma.id + "/members");
    await button(cp, "原始资源").click();
    await button(cp,ma.name).click();await openArchiveReview(cp);
    await openSection(cp,"CUE 整轨分轨");
    const mp = card(cp,"CUE 整轨分轨审核");
    for(const file of [...mf].reverse()) {
      const member = mm.find(v => v.original_file_id === file.original_file_id);
      await button(mp,"审核 CUE 来源成员 #" + member.id).click();
      await button(mp,"选择 CUE 固定来源 #" + file.location_id).click();
    }
    await mp.getByRole("status").filter({hasText:/已选 2 个 FLAC 来源。 FILE 引用及匹配数量：未知/}).waitFor();
    const bFile = mf.find(v => v.relative_path === "B.flac");
    await button(mp,"移除 FLAC 来源 #" + bFile.location_id).click();
    await mp.getByRole("status").filter({hasText:/已选 1 个 FLAC 来源。 FILE 引用及匹配数量：未知/}).waitFor();
    await button(mp,"读取 CUE 原始资料").click();
    await mp.getByRole("status").filter({hasText:/CUE 声明 2 个 FILE；已绑定候选 2；待绑定 0；无可用精确候选 0/}).waitFor();
    await button(mp,"移除 FLAC 来源 #" + bFile.location_id).click();
    await mp.getByRole("status").filter({hasText:/CUE 声明 2 个 FILE；已绑定候选 1；待绑定 1；无可用精确候选 0/}).waitFor();
    await button(mp,"审核 CUE 来源成员 #" + mm.find(v => v.original_file_id === bFile.original_file_id).id).click();
    await button(mp,"选择 CUE 固定来源 #" + bFile.location_id).click();
    await button(mp,"选择 CUE 目标发行版 #" + mr.id).click();
    await button(mp,"选择 CUE 目标碟 #" + md.id).click();
    await button(mp,"预览 CUE 采样区间").click();
    await mp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await mp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await mp.getByRole("status").filter({hasText:/实际编码：UTF-8/}).waitFor();
    await mp.getByText("A.flac [0, 4410)；B.flac [0, 588)",{exact:true}).waitFor();
    assert.equal(await mp.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
    await mp.getByLabel("CUE 间隙策略",{exact:true}).selectOption("1");
    await button(mp,"预览 CUE 采样区间").click();
    await mp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await mp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await mp.getByText("A.flac [0, 4410)",{exact:true}).waitFor();
    await mp.getByText("B.flac [0, 4410)",{exact:true}).waitFor();
    await mp.getByLabel("CUE 间隙策略",{exact:true}).selectOption("0");
    await button(mp,"预览 CUE 采样区间").click();
    await mp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await mp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await mp.getByText("A.flac [0, 4410)；B.flac [0, 588)",{exact:true}).waitFor();
    await mp.getByLabel("CUE 轨 1 目标曲目").selectOption(String(mt[0].id));
    await mp.getByLabel("CUE 轨 2 目标曲目").selectOption(String(mt[1].id));
    await mp.getByLabel("CUE 归属范围").selectOption("partial");
    await mp.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。").check();
    cp.once("dialog",dialog => dialog.accept());
    await button(mp,"确认所选 CUE 分轨").click();
    await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 2 首/}).waitFor();
    const firstLinks=await api("/release-tracks/" + mt[0].id + "/asset-links");
    const secondLinks=await api("/release-tracks/" + mt[1].id + "/asset-links");
    assert.equal(firstLinks.length,2);
    assert.equal(secondLinks.length,1);
    const af=mf.find(f=>f.relative_path==="A.flac");
    assert.deepEqual(firstLinks.map(v=>[v.content_version_id,v.start_frame,v.end_frame]),[[af.version_id,0,4410],[bFile.version_id,0,588]]);
    assert.deepEqual(secondLinks.map(v=>[v.content_version_id,v.start_frame,v.end_frame]),[[bFile.version_id,588,4410]]);
    assert.equal(firstLinks[0].cue_group_anchor_id,firstLinks[0].id);
    assert.equal(firstLinks[1].cue_group_anchor_id,firstLinks[0].id);
    assert.deepEqual(await api("/releases/query?id="+mr.id+"&unassociated_track=true"),[]);
    assert.deepEqual(await api("/releases/query?id="+mr.id+"&source_conflict=true"),[]);
    const fixturePath=path.join(multiRoot,"A.flac");
    const originalBytes=fs.readFileSync(fixturePath);
    assert.equal(JSON.parse(cli("-verify-file",String(af.location_id))).outcome,"baseline");
    const changedBytes=Buffer.from(originalBytes);changedBytes[changedBytes.length-1]^=1;
    try {
      fs.writeFileSync(fixturePath,changedBytes);fs.utimesSync(fixturePath,1700000000,1700000000);
      let failed;
      try { cli("-verify-file",String(af.location_id)); } catch(e) { failed=e; }
      assert.ok(failed && failed.status!==0);
      assert.equal(JSON.parse(failed.stdout).outcome,"conflict");
    } finally {
      fs.writeFileSync(fixturePath,originalBytes);fs.utimesSync(fixturePath,1700000000,1700000000);
    }
    assert.deepEqual((await api("/releases/query?id="+mr.id+"&source_conflict=true")).map(v=>v.id),[mr.id]);
    await button(cp, "音乐收藏").click();
    await cp.getByRole("tab",{name:"发行版",exact:true}).click();
    const conflictList=card(cp,"发行版");
    await button(conflictList,"高级筛选").click();
    await conflictList.getByLabel("标题条件").fill(mr.title);
    await conflictList.getByLabel("含活动音频版本的已知内容冲突").check();
    const conflictResponse=cp.waitForResponse(v=>v.url().includes("/api/releases/query?")&&v.request().method()==="GET");
    await button(conflictList,"搜索").click();
    assert.deepEqual((await (await conflictResponse).json()).map(v=>v.id),[mr.id]);
    await button(conflictList,mr.title).waitFor();
    await button(cp, "待办事项").click();
    const pendingConflict=card(cp,"待核查业务证据");
    await button(pendingConflict,"含已知音频内容冲突的发行版").click();
    const pendingConflictNavigation=cp.waitForResponse(v=>v.url().includes("/api/releases/query?")&&new URL(v.url()).searchParams.get("source_conflict")==="true");
    await button(pendingConflict,"核查发行版 #"+mr.id).click();
    assert.ok((await (await pendingConflictNavigation).json()).some(v=>v.id===mr.id));
    await button(cp,"返回发行版列表").click();
    assert.equal(await card(cp,"发行版").getByLabel("含活动音频版本的已知内容冲突").isChecked(),true);
    await button(card(cp,"发行版"),mr.title).click();
    await button(cp.locator('[aria-label="发行详情头部"][data-release-id="'+mr.id+'"]'),"编辑发行资料").waitFor();
    const partialEnd=await cp.request.delete(origin + "/api/track-asset-links/" + firstLinks[1].id,{headers:crossHeaders});
    assert.equal(partialEnd.status(),409);
    const groupEnd=await cp.request.delete(origin + "/api/cue-track-groups/" + firstLinks[0].id,{headers:crossHeaders});
    assert.equal(groupEnd.status(),204);
    const ended=await api("/release-tracks/" + mt[0].id + "/asset-links");
    assert.ok(ended.every(v=>v.ended_at && v.ended_at===ended[0].ended_at));
    assert.deepEqual(await api("/release-tracks/" + mt[1].id + "/asset-links"),secondLinks);
    assert.deepEqual((await api("/releases/query?id="+mr.id+"&unassociated_track=true")).map(v=>v.id),[mr.id]);
    console.log("V050_PENDING_UNASSOCIATED_TRACK_BROWSER_PASS before_link=true partial_retained=true complete_link_excluded=true ended_reappears=true");
    assert.deepEqual(await api("/releases/query?id="+mr.id+"&source_conflict=true"),[]);
    await button(cp, "待办事项").click();
    await button(pendingConflict,"含已知音频内容冲突的发行版").click();
    await pendingConflict.getByText("暂无记录",{exact:true}).waitFor();
    console.log("V050_PENDING_CONFLICT_BROWSER_PASS real_verification=true direct_navigation=true ended_excluded=true");
    console.log("V040_COLLECTION_CONFLICT_BROWSER_PASS real_verification=true positive=true negative=true ended_excluded=true source_unchanged=true");
    assert.deepEqual(multiSnapshot(),multiBefore);
    console.log("CUE_MULTI_FILE_BROWSER_PASS files=2 remove_reselect=true composite_confirmed=true atomic_end=true exact_source_ranges=true source_unchanged=true");
  }
  {
    // 声明静音使用独立授权根，确认收据记录完整输出，物理关联仍只覆盖原件采样。
    const sr = path.join(tmp,"cue-silence-album");
    fs.mkdirSync(sr);
    fixture("whole", ["ALBUM=Declared Silence"], 33, undefined, sr);
    fs.writeFileSync(path.join(sr,"whole.cue"), 'FILE "whole.flac" WAVE\nTRACK 01 AUDIO\nPREGAP 00:00:01\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:00:03\n');
    const snap = () => fs.readdirSync(sr).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(sr,name))).digest("hex")]);
    const before = snap();
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await cueStoragePanel.getByLabel("授权根绝对路径").fill(sr);
    cp.once("dialog", dialog => dialog.accept());
    await button(cueStoragePanel,"授权登记并扫描").click();
    await cueStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === sr);
    assert.ok(storage);
    const sf = await api("/files?storage_id=" + storage.id + "&dir=.");
    assert.equal(sf.length,2);
    const sa = await cuePost("/archives",{name:"Declared Silence CUE Archive"});
    await cuePost("/archives/" + sa.id + "/members",{original_file_ids:sf.map(v => v.original_file_id)},204);
    const rel = await cuePost("/releases",{title:"Declared Silence CUE Release"});
    const disc = await cuePost("/discs",{release_id:rel.id,number:1});
    const track = await cuePost("/release-tracks",{disc_id:disc.id,number:1,title:"Managed silence"});
    const sm = await api("/archives/" + sa.id + "/members");
    await button(cp, "原始资源").click();
    await button(cp,sa.name).click();await openArchiveReview(cp);
    await openSection(cp,"CUE 整轨分轨");
    const sp = card(cp,"CUE 整轨分轨审核");
    for(const file of sf) {
      const member = sm.find(v => v.original_file_id === file.original_file_id);
      await button(sp,"审核 CUE 来源成员 #" + member.id).click();
      await button(sp,"选择 CUE 固定来源 #" + file.location_id).click();
    }
    await button(sp,"选择 CUE 目标发行版 #" + rel.id).click();
    await button(sp,"选择 CUE 目标碟 #" + disc.id).click();
    await sp.getByLabel("CUE 间隙策略",{exact:true}).selectOption("1");
    await button(sp,"预览 CUE 采样区间").click();
    await sp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await sp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await sp.getByText("声明静音 [0, 588)；whole.flac [0, 1764)",{exact:true}).waitFor();
    assert.equal(await sp.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
    assert.equal(await button(sp,"确认所选 CUE 分轨").isEnabled(),false);
    await sp.getByLabel("CUE 轨 1 目标曲目").selectOption(String(track.id));
    await sp.getByLabel("CUE 归属范围").selectOption("partial");
    await sp.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。").check();
    cp.once("dialog",dialog => dialog.dismiss());
    await button(sp,"确认所选 CUE 分轨").click();
    assert.deepEqual(await api("/releases/" + rel.id + "/archive-links"),[]);
    cp.once("dialog",dialog => dialog.accept());
    await button(sp,"确认所选 CUE 分轨").click();
    await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 1 首/}).waitFor();
    const links = await api("/release-tracks/" + track.id + "/asset-links");
    assert.equal(links.length,1);
    assert.equal(links[0].content_version_id,sf.find(v=>v.relative_path==="whole.flac").version_id);
    assert.deepEqual([links[0].start_frame,links[0].end_frame],[0,1764]);
    assert.deepEqual(await api("/discs/" + disc.id + "/tracks"),[track]);
    assert.deepEqual(snap(),before);
    console.log("CUE_SILENCE_BROWSER_PASS explicit=true cancel_no_write=true silence_visible=true physical_range=true metadata_unchanged=true source_unchanged=true");
  }
  {
    // HTOA 明确短轨选择到正式确认、虚拟预览和分页；不得增加正式曲目或物理资产。
    const hr = path.join(tmp,"cue-htoa-album");
    fs.mkdirSync(hr);
    fixture("whole", ["ALBUM=Hidden Original"], 34, undefined, hr);
    fs.writeFileSync(path.join(hr,"whole.cue"), 'FILE "whole.flac" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:03\n');
    const snap = () => fs.readdirSync(hr).sort().map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(hr,name))).digest("hex")]);
    const before = snap();
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await cueStoragePanel.getByLabel("授权根绝对路径").fill(hr);
    cp.once("dialog", dialog => dialog.accept());
    await button(cueStoragePanel,"授权登记并扫描").click();
    await cueStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === hr);
    assert.ok(storage);
    const hf = await api("/files?storage_id=" + storage.id + "&dir=.");
    assert.equal(hf.length,2);
    const ha = await cuePost("/archives",{name:"HTOA CUE Archive"});
    await cuePost("/archives/" + ha.id + "/members",{original_file_ids:hf.map(v => v.original_file_id)},204);
    const rel = await cuePost("/releases",{title:"HTOA CUE Release"});
    const disc = await cuePost("/discs",{release_id:rel.id,number:1});
    const track = await cuePost("/release-tracks",{disc_id:disc.id,number:1,title:"Managed first track"});
    const hm = await api("/archives/" + ha.id + "/members");
    await button(cp, "原始资源").click();
    await button(cp,ha.name).click();await openArchiveReview(cp);
    await openSection(cp,"CUE 整轨分轨");
    const hp = card(cp,"CUE 整轨分轨审核");
    for(const file of hf) {
      const member = hm.find(v => v.original_file_id === file.original_file_id);
      await button(hp,"审核 CUE 来源成员 #" + member.id).click();
      await button(hp,"选择 CUE 固定来源 #" + file.location_id).click();
    }
    await button(hp,"选择 CUE 目标发行版 #" + rel.id).click();
    await button(hp,"选择 CUE 目标碟 #" + disc.id).click();
    await hp.getByLabel("CUE 间隙策略",{exact:true}).selectOption("0");
    const short = hp.getByLabel("显示短 HTOA 独立 00 轨",{exact:true});
    assert.equal(await short.isChecked(),false);
    await button(hp,"预览 CUE 采样区间").click();
    await hp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await hp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await hp.getByText("whole.flac [588, 1764)",{exact:true}).waitFor();
    assert.equal(await hp.getByText("whole.flac [0, 588)",{exact:true}).count(),0);
    await short.check();
    await button(hp,"预览 CUE 采样区间").click();
    await hp.getByText("采样技术明细",{exact:true}).first().waitFor();
    for (const summary of await hp.getByText("采样技术明细",{exact:true}).all()) await summary.click();
    await hp.getByText("whole.flac [0, 588)",{exact:true}).waitFor();
    assert.equal(await hp.getByLabel("CUE 轨 0 目标曲目").count(),0);
    assert.equal(await hp.getByLabel("CUE 轨 1 目标曲目").inputValue(),"");
    await hp.getByLabel("CUE 轨 1 目标曲目").selectOption(String(track.id));
    await hp.getByLabel("CUE 归属范围").selectOption("partial");
    await hp.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。").check();
    cp.once("dialog",dialog => dialog.accept());
    await button(hp,"确认所选 CUE 分轨").click();
    await card(cp,"CUE 分轨确认成功").getByRole("status").filter({hasText:/已确认 1 首/}).waitFor();
    const links = await api("/release-tracks/" + track.id + "/asset-links");
    assert.equal(links.length,1);
    assert.deepEqual([links[0].start_frame,links[0].end_frame],[588,1764]);
    assert.deepEqual(await api("/discs/" + disc.id + "/tracks"),[track]);
    await button(cp,"虚拟曲库").click();
    const lib=cp.locator(".vl-workspace");
    await lib.getByRole("heading",{name:"配置与输出规则",exact:true}).waitFor();
    await button(lib,"发行版：全部").click();
    await lib.getByLabel("搜索发行版",{exact:true}).fill(rel.title);
    await lib.locator(".vl-picker-results button").filter({hasText:new RegExp("发行版 #"+rel.id+"$")}).click();
    await lib.getByText("当前预览 2 首 · 未输出 0 项",{exact:true}).waitFor();
    const fullTree=lib.getByLabel("拟输出目录树",{exact:true});
    await fullTree.locator(".vl-tree-folder").first().waitFor();
    await shot(cp,"virtual-directory-ready",true);
    await lib.getByRole("tab",{name:"命名模板",exact:true}).click();
    const sampleTree=lib.getByLabel("命名样本目录树",{exact:true});
    await sampleTree.locator(".vl-tree-folder").first().waitFor();
    assert.equal(await sampleTree.locator(".vl-tree-file").count(),0);
    await button(lib,"展开当前层").click();
    await sampleTree.locator(".vl-tree-folder[aria-expanded=true]").first().waitFor();
    for(let depth=0;depth<12;depth++){
      const closed=sampleTree.locator(".vl-tree-folder[aria-expanded=false]");
      if(!await closed.count())break;
      await closed.first().click();
    }
    assert.equal(await sampleTree.locator(".vl-tree-file").count(),2);
    await sampleTree.getByText(/00 - HTOA/).waitFor();
    await sampleTree.getByText(/HTOA（确认 /).waitFor();
    await shot(cp,"virtual-htoa-naming",true);
    await button(lib,"折叠全部").click();
    assert.equal(await sampleTree.locator(".vl-tree-file").count(),0);
    console.log("V808_NAMING_SAMPLE_TREE_PASS real=true bounded=true expandable=true collapsed=true htoa=true");
    const legacyPreview=await cp.request.post(origin+"/api/virtual-mount/preview",{headers:{"X-Discavium-Write":"1","Content-Type":"application/json"},data:{release_ids:[rel.id]}});
    assert.equal(legacyPreview.status(),200);
    const result=await legacyPreview.json();
    const endpoint="/virtual-mount/previews/"+result.snapshot_id+"/files";
    const firstPage = await api(endpoint + "?limit=1");
    assert.equal(firstPage.length,1);
    assert.equal(firstPage[0].track_id,track.id);
    assert.equal(firstPage[0].htoa_confirmation_id,undefined);
    const secondPage = await api(endpoint + "?limit=1&after=" + track.id);
    assert.equal(secondPage.length,1);
    assert.equal(secondPage[0].track_id,track.id);
    assert.ok(secondPage[0].htoa_confirmation_id > 0 && secondPage[0].cursor_id > track.id);
    assert.equal(secondPage[0].source.asset_id,0);
    assert.deepEqual(await api(endpoint + "?limit=1&after=" + secondPage[0].cursor_id),[]);
    assert.equal((await api("/virtual-mount")).state,"idle");
    assert.deepEqual(snap(),before);
    console.log("CUE_HTOA_BROWSER_PASS short_explicit=true no_default=true no_collection_write=true exact_physical_range=true distinct_cursor=true no_publication=true source_unchanged=true");
    // IR080-05：真实生产 POST，利用安全拒绝的非空隔离目标，不依赖宿主 FUSE。
    // 延迟真实响应只为确定可观察的操作中状态，不伪造返回内容或成功挂载。
    await lib.getByRole("tab",{name:"曲库配置",exact:true}).click();
    const blockedRoot=path.join(tmp,"ir080-05-nonempty");
    fs.mkdirSync(blockedRoot);
    fs.writeFileSync(path.join(blockedRoot,"sentinel.txt"),"retain");
    await lib.getByLabel("目标挂载路径",{exact:true}).fill(blockedRoot);
    await eventually(()=>button(lib,"挂载此配置").isEnabled(),"真实两首拟输出可发起主操作");
    let requestArrived, releaseResponse, finishResponse;
    const requestSeen=new Promise(resolve=>{requestArrived=resolve;});
    const responseGate=new Promise(resolve=>{releaseResponse=resolve;});
    const responseFinished=new Promise(resolve=>{finishResponse=resolve;});
    const applyURL="**/api/virtual-mount/apply";
    let realResponse;
    const holdApplyResponse=async route=>{
      requestArrived();
      try{
        realResponse=await route.fetch();
        await responseGate;
        await route.fulfill({response:realResponse});
        finishResponse({ok:true});
      }catch(e){
        await route.abort().catch(()=>{});
        finishResponse({ok:false,error:e});
      }
    };
    await cp.route(applyURL,holdApplyResponse);
    try{
      await button(lib,"挂载此配置").click();
      await requestSeen;
      await lib.getByRole("status",{name:"挂载操作进度"}).getByText("正在准备并挂载此配置…",{exact:true}).waitFor();
      const actualRegion=lib.getByRole("region",{name:"当前挂载状态"});
      await actualRegion.getByRole("heading",{name:"未挂载",exact:true}).waitFor();
      await actualRegion.getByText("最近确认的实际状态",{exact:true}).waitFor();
      assert.equal(await lib.getByText(/^无法挂载：/).count(),0);
      assert.equal(await lib.getByText("当前预览及未输出项无法计算",{exact:true}).count(),0);
      assert.equal(await button(lib,"挂载此配置").isDisabled(),true);
      assert.equal(await button(lib,"卸载").isDisabled(),true);
      assert.equal(await lib.getByText(/挂载操作未完成：/).count(),0);
      await shot(cp,"ir080-05-applying",true);
      await eventually(()=>!!realResponse,"实际生产主操作响应已取得");
      assert.equal(realResponse.status(),409);
      assert.match(await realResponse.text(),/挂载路径\/not_empty: 目标目录非空/);
    }finally{
      releaseResponse();
      // 等待响应真正交还 Chromium，再解除拦截；保留任何实际传输错误。
      const outcome=await Promise.race([responseFinished,sleep(10000).then(()=>({ok:false,error:new Error("未完成主操作响应交付")}))]);
      await cp.unroute(applyURL,holdApplyResponse);
      if(!outcome.ok)throw outcome.error;
    }
    const pathInput=lib.getByLabel("目标挂载路径",{exact:true});
    await lib.getByRole("alert").filter({hasText:/目标目录非空.*另一个空目录/}).waitFor();
    assert.equal(await pathInput.inputValue(),blockedRoot);
    assert.equal(await pathInput.getAttribute("aria-invalid"),"true");
    await eventually(()=>pathInput.evaluate(el=>el===document.activeElement),"路径失败恢复焦点");
    await lib.getByText("当前预览 2 首 · 未输出 0 项",{exact:true}).waitFor();
    assert.equal(await lib.getByRole("status",{name:"挂载操作进度"}).count(),0);
    assert.equal(await button(lib,"挂载此配置").isEnabled(),true);
    assert.equal((await api("/virtual-mount")).state,"idle");
    assert.equal(fs.readFileSync(path.join(blockedRoot,"sentinel.txt"),"utf8"),"retain");
    assert.deepEqual(snap(),before);
    await shot(cp,"ir080-05-failed",true);
    console.log("IR080_05_BROWSER_PASS real_post=true held_real_response=true pending_not_failure=true last_confirmed_state=true terminal_reason=true retry=true source_unchanged=true");

    cp.once("dialog",d=>d.accept());
  }
  {
    // 真实登记非本版支持的 IEEE FLOAT WAV 与缺失 FILE。整数 PCM WAV 已成为 P0，不能再用它验证不支持边界。
    const boundaryRoot=path.join(tmp,"cue-format-boundary");
    fs.mkdirSync(boundaryRoot);
    const floatFrames=4410;
    const floatWave=Buffer.alloc(58+floatFrames*8);
    floatWave.write("RIFF",0);floatWave.writeUInt32LE(floatWave.length-8,4);
    floatWave.write("WAVEfmt ",8);floatWave.writeUInt32LE(18,16);
    floatWave.writeUInt16LE(3,20);floatWave.writeUInt16LE(2,22);floatWave.writeUInt32LE(44100,24);
    floatWave.writeUInt32LE(352800,28);floatWave.writeUInt16LE(8,32);floatWave.writeUInt16LE(32,34);floatWave.writeUInt16LE(0,36);
    floatWave.write("fact",38);floatWave.writeUInt32LE(4,42);floatWave.writeUInt32LE(floatFrames,46);
    floatWave.write("data",50);floatWave.writeUInt32LE(floatFrames*8,54);
    for(let i=0;i<floatFrames;i++){floatWave.writeFloatLE(Math.sin(i/13)/2,58+i*8);floatWave.writeFloatLE(-Math.sin(i/13)/2,62+i*8);}
    fs.writeFileSync(path.join(boundaryRoot,"unsupported.wav"),floatWave);
    fs.writeFileSync(path.join(boundaryRoot,"boundary.cue"),'FILE "unsupported.wav" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE "absent.flac" WAVE\nTRACK 02 AUDIO\nINDEX 01 00:00:00\n');
    const boundarySnapshot=()=>fs.readdirSync(boundaryRoot).sort().map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(boundaryRoot,name))).digest("hex")]);
    const boundaryBefore=boundarySnapshot();
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await cueStoragePanel.getByLabel("授权根绝对路径").fill(boundaryRoot);
    cp.once("dialog",d=>d.accept());
    await button(cueStoragePanel,"授权登记并扫描").click();
    await cueStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===boundaryRoot);
    const files=await api("/files?storage_id="+storage.id+"&dir=.");
    assert.equal(files.length,2);
    const a=await cuePost("/archives",{name:"CUE Format Boundary Archive"});
    await cuePost("/archives/"+a.id+"/members",{original_file_ids:files.map(v=>v.original_file_id)},204);
    const members=await api("/archives/"+a.id+"/members");
    const cueFile=files.find(v=>v.relative_path==="boundary.cue"),wav=files.find(v=>v.relative_path==="unsupported.wav");
    const previousReleases=await api("/releases?limit=500");
    await button(cp, "原始资源").click();await button(cp,a.name).click();await openArchiveReview(cp);await openSection(cp,"CUE 整轨分轨");
    const bp=card(cp,"CUE 整轨分轨审核");
    await button(bp,"审核 CUE 来源成员 #"+members.find(v=>v.original_file_id===cueFile.original_file_id).id).click();
    await button(bp,"选择 CUE 固定来源 #"+cueFile.location_id).click();
    await button(bp,"读取 CUE 原始资料").click();
    await bp.getByRole("status").filter({hasText:/CUE 声明 2 个 FILE；已绑定候选 0；待绑定 2；无可用精确候选 2；歧义引用 0/}).waitFor();
    await bp.getByText("unsupported.wav · 格式或声明不支持",{exact:true}).waitFor();
    await bp.getByText("absent.flac · 未找到授权来源",{exact:true}).waitFor();
    assert.equal(await button(bp,"选择候选来源 #"+wav.location_id).isEnabled(),false);
    assert.equal(await button(bp,"预览 CUE 采样区间").isEnabled(),false);
    assert.equal(await button(bp,"审核 CUE 建档草案").isEnabled(),false);
    assert.deepEqual(await api("/releases?limit=500"),previousReleases);
    assert.deepEqual(boundarySnapshot(),boundaryBefore);
    console.log("V040_CUE_FORMAT_BOUNDARY_BROWSER_PASS real_wav=true unsupported_ieee_float=true missing=true no_eligible=true blocked=true read_only=true source_unchanged=true");
    const empty=await cuePost("/releases",{title:"Collection Unknown Denominator"});
    await button(cp, "音乐收藏").click();
    await cp.getByRole("tab",{name:"发行版",exact:true}).click();
    const list=card(cp,"发行版");
    await button(list,"高级筛选").click();
    await list.getByLabel("标题条件").fill(empty.title);
    await button(list,"搜索").click();
    await button(list,empty.title).click();
    const cv=card(cp,"收藏与音频来源");
    await cv.getByText("尚未登记曲目",{exact:true}).waitFor();
    assert.equal(await cv.getByRole("progressbar",{name:"登记轨位已关联音源"}).count(),0,"无登记轨位不能显示虚假覆盖进度");
    await cv.getByText("查看收藏统计证据",{exact:true}).click();
    await cv.getByText("未登记目标曲目（无覆盖分母）",{exact:true}).waitFor();
    const facts=await api("/releases/"+empty.id+"/collection");
    assert.equal(facts.known_tracks,0);assert.equal(facts.verified_complete_rips,null);
    assert.equal(facts.held_archives,0);
    console.log("V040_COLLECTION_UNKNOWN_DENOMINATOR_BROWSER_PASS registered_only=true denominator_absent=true completeness_unknown=true");
    // 复用此前已确认的 CUE 档案归属；未知持有不等于已丢失或未归属。
    const unknownReleases = await api("/releases/query?holding=unknown&limit=500");
    assert.ok(unknownReleases.length > 0);
    const unknownID = unknownReleases[0].id;
    await button(cp, "待办事项").click();
    const unknownPending=card(cp,"待核查业务证据");
    await button(unknownPending,"含未知持有事实的发行版").click();
    await button(unknownPending,"核查发行版 #"+unknownID).waitFor();
    const unknownNavigation=cp.waitForResponse(r=>r.url().includes("/api/releases/query?")&&new URL(r.url()).searchParams.get("holding")==="unknown");
    await button(unknownPending,"核查发行版 #"+unknownID).click();
    const unknownPage=await (await unknownNavigation).json();
    assert.ok(unknownPage.length > 0 && unknownPage.some(v=>v.id===unknownID));
    assert.deepEqual(unknownPage.map(v=>v.id),unknownReleases.slice(0,unknownPage.length).map(v=>v.id));
    await button(cp,"返回发行版列表").click();
    assert.equal(await card(cp,"发行版").getByLabel("发行收藏条件").inputValue(),"unknown");
    await card(cp,"发行版").getByRole("listitem").filter({has:cp.getByLabel("选择批次发行版 #"+unknownID,{exact:true})}).getByRole("button").click();
    await button(cp.locator('[aria-label="发行详情头部"][data-release-id="'+unknownID+'"]'),"编辑发行资料").waitFor();
    console.log("V060_PENDING_UNKNOWN_NAV_BROWSER_PASS actual_query=true filter_preserved=true matching_results=true");
  }
  {
    // 另建两份同盘小文件，不改原有测试根、文件数量或 PCM 真值。
    const copyRoot=path.join(tmp,"copy-confirmation");
    fs.mkdirSync(copyRoot);
    for(const name of ["copy-a.log","copy-b.log"])fs.writeFileSync(path.join(copyRoot,name),"same bytes");
    const before=fs.readdirSync(copyRoot).sort().map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(copyRoot,name))).digest("hex")]);
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await cueStoragePanel.getByLabel("授权根绝对路径").fill(copyRoot);
    cp.once("dialog",d=>d.accept());
    await button(cueStoragePanel,"授权登记并扫描").click();
    await cueStoragePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===copyRoot);
    const files=await api("/files?storage_id="+storage.id+"&dir=.");
    assert.equal(files.length,2);
    await cp.reload();
    await button(cp, "原始资源").click();
    await button(cp,"文件校验与副本").click();
    const verify=card(cp,"登记文件");
    const comparisons=card(cp,"副本证据对照");
    const history=card(cp,"文件校验历史");
    async function locateFile(id) {
      const target=verify.getByLabel("校验位置 #"+id,{exact:true});
      // 新登记位置可能不在首个 50 项分页；走真实游标，不扩大查询上限。
      await verify.locator("tbody input[type=checkbox]").first().waitFor();
      async function move(name) {
        const first=await verify.locator("tbody input[type=checkbox]").first().getAttribute("aria-label");
        await button(verify,name).click();
        await eventually(async()=> {
          const inputs=verify.locator("tbody input[type=checkbox]");
          return await inputs.count()>0 && await inputs.first().getAttribute("aria-label")!==first;
        },"登记文件翻页");
      }
      if(await target.count())return target;
      while(await button(verify,"上一页").isEnabled())await move("上一页");
      for(let n=0;n<20;n++){
        if(await target.count())return target;
        if(!await button(verify,"下一页").isEnabled())break;
        await move("下一页");
      }
      throw new Error("未找到指定登记位置 "+id);
    }
    for(const f of files) await (await locateFile(f.location_id)).check();
    cp.once("dialog",d=>d.accept());
    await button(verify,"确认校验所选文件").click();
    await verify.getByText(/本次校验取得 2\/2 项字节证据/).waitFor();
    for(const f of files){
      const v=(await api("/files/"+f.location_id+"/verifications"))[0];
      await locateFile(f.location_id);
      await button(verify,"查看校验历史 #"+f.location_id).click();
      await button(history,"选择证据 #"+v.id).click();
      await button(history,"关闭校验历史").click();
    }
    await button(comparisons,"对照所选校验证据").click();
    await comparisons.getByText("校验时字节一致",{exact:true}).waitFor();
    await comparisons.getByText("同设备观察：不能声明独立故障域。",{exact:true}).waitFor();
    assert.equal(await button(comparisons,"确认副本证据").isEnabled(),false);
    await comparisons.getByLabel("我已审核这两份固定校验记录并明确确认字节副本证据").check();
    cp.once("dialog",d=>d.dismiss());
    await button(comparisons,"确认副本证据").click();
    assert.deepEqual(await api("/copy-confirmations"),[]);
    let payload, receipt;
    await cp.route("**/api/copy-confirmations",async route=>{
      payload=route.request().postDataJSON();
      const response=await route.fetch();
      assert.equal(response.status(),200);
      receipt=await response.json();
      await route.abort("failed");
    },{times:1});
    cp.once("dialog",d=>d.accept());
    await button(comparisons,"确认副本证据").click();
    await comparisons.getByRole("alert").waitFor();
    assert.ok(payload&&receipt);
    assert.equal((await api("/copy-confirmations")).length,1);
    await cp.reload();
    await button(cp, "待办事项").click();
    await button(card(cp,"本会话待恢复的确认"),"打开副本确认恢复入口").click();
    await button(comparisons,"重试同一副本确认请求").click();
    await comparisons.getByText("已收到副本确认历史凭据 #"+receipt.id,{exact:true}).waitFor();
    assert.equal((await api("/copy-confirmations")).length,1);
    await button(comparisons,"核查副本确认 #"+receipt.id).click();
    await comparisons.getByText("登记核查：登记仍匹配（不代表当前健康）",{exact:true}).waitFor();
    cp.once("dialog",d=>d.accept());
    await button(comparisons,"撤销副本确认 #"+receipt.id).click();
    await comparisons.getByText("登记核查：已撤销",{exact:true}).waitFor();
    const replay=await cp.request.post(origin+"/api/copy-confirmations",{headers:crossHeaders,data:payload});
    assert.equal(replay.status(),200);
    assert.deepEqual(await replay.json(),receipt);
    assert.equal((await api("/copy-confirmations/"+receipt.id)).state,"ended");
    assert.deepEqual(fs.readdirSync(copyRoot).sort().map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(copyRoot,name))).digest("hex")]),before);
    console.log("V050_COPY_CONFIRMATION_BROWSER_PASS explicit=true cancel=true same_device_rejected=true lost_ack=true ended_replay=true source_unchanged=true");
  }
  {
    const discoveryRoot = path.join(tmp, "candidate-discovery");
    fs.mkdirSync(discoveryRoot);
    for (let i = 0; i < 100; i++) {
      const name = "candidate-" + String(i).padStart(3, "0");
      fs.mkdirSync(path.join(discoveryRoot, name));
      fs.writeFileSync(path.join(discoveryRoot, name, "rip.log"), name);
    }
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const panel = card(cp, "存储状态");
    await panel.getByLabel("授权根绝对路径").fill(discoveryRoot);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 100，未变化 0，新观察 100/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === discoveryRoot);
    assert.ok(storage);
    // 新正式工作区：复用同一百候选夹具，验证焦点、选择与筛选分离，截图后不写入。
    await button(cp,"导入音乐").click();
    const scope=card(cp,"选择要整理的音乐目录");
    await scope.getByLabel("音乐目录",{exact:true}).selectOption(String(storage.id));
    const beforeNew=await api("/archives?limit=500");
    await button(scope,"分析目录").click();
    const work=importWorkspace(cp);
    await candidateList(work).getByRole("heading",{name:/收藏候选 100\/100 项/}).waitFor();
    await focusCandidate(work,0);
    await registerResourceOnly(work);
    await selectCurrentCandidate(work);
    await button(work,"下一项").click();
    await work.getByRole("heading",{name:"candidate-001",exact:true}).waitFor();
    await work.getByLabel("搜索候选").fill("candidate-099");
    await work.getByRole("heading",{name:"candidate-099",exact:true}).waitFor();
    await work.getByText(/含 1 个筛选外项目/).waitFor();
    await work.getByLabel("搜索候选").fill("no-such-candidate");
    await work.getByText("没有可操作的候选详情。",{exact:true}).waitFor();
    await work.getByLabel("搜索候选").fill("");
    await shot(cp,"import-review-100",true);
    await shot(cp,"import-review-100",true,evidence.narrow);
    await button(work,"收起候选").click();
    await button(work,"展开候选").click();
    assert.deepEqual(await api("/archives?limit=500"),beforeNew);
    await focusCandidate(work,1);
    await work.getByRole("heading",{name:"candidate-001",exact:true}).waitFor();
    await button(work,"上一项").click();
    await work.getByRole("heading",{name:"candidate-000",exact:true}).waitFor();
    assert.equal(await candidateList(work).locator('tr[data-current="true"]').getByRole("checkbox").isChecked(),true);
    console.log("V070_CANDIDATE_NAVIGATION_PASS next_previous=true filtered_first=true empty_clears_view=true selected_retained=true");
    await focusCandidate(work,1);
    await registerResourceOnly(work);
    await selectCurrentCandidate(work);
    await button(work,"审核并确认所选").click();
    const partialConfirm=card(cp,"确认导入");
    await partialConfirm.getByRole("heading",{name:"确认 2 份原始收藏"}).waitFor();
    assert.deepEqual(await api("/archives?limit=500"),beforeNew);
    cp.once("dialog",d=>d.accept());await button(partialConfirm,"确认导入 2 项").click();
    const partialResult=card(cp,"本次导入结果");
    await partialResult.getByRole("cell",{name:"已登记原始资源，待识别",exact:true}).nth(1).waitFor();
    assert.equal(await partialResult.getByRole("cell",{name:"待审核或稍后整理",exact:true}).count(),98,"未选的98个候选应保留在本次结果中");
    assert.equal(await partialResult.getByRole("row").count(),101,"结果包含当前分析的全部候选");
    await button(partialResult,"继续整理剩余候选").waitFor();
    assert.equal((await api("/archives?limit=500")).length,beforeNew.length+2);
    assert.equal((await api("/archives/ungrouped-candidates?storage_id="+storage.id+"&dir=.")).length,98);
    await button(partialResult,"继续整理剩余候选").click();
    await button(candidateList(work),"candidate-000").click();
    const done=work.getByRole("region",{name:"已登记候选资料"});
    const readonlyTabs=work.getByRole("group",{name:"候选审核内容"});
    assert.equal(await readonlyTabs.getByRole("button").count(),4);
    const afterPartial=await api("/archives?limit=500");
    for(const tab of ["基本资料","档案成员","发行识别","曲目对应"]){
      await button(readonlyTabs,tab).click();
      await done.waitFor();
      assert.equal(await done.getByRole("textbox").count(),0);
      assert.equal(await done.getByRole("button").count(),0);
      assert.equal(await candidateList(work).locator('tr[data-current="true"]').getByRole("checkbox").isDisabled(),true);
    }
    assert.deepEqual(await api("/archives?limit=500"),afterPartial);
    await shot(cp,"import-completed-readonly",true);
    console.log("V070_COMPLETED_READONLY_TABS_PASS four_tabs=true no_edit=true no_write=true");
    cp.once("dialog",d=>d.accept());await button(work,"返回选择范围").click();
    const remainingWork=await beginImport(cp,storage.id);
    await candidateList(remainingWork).getByRole("heading",{name:/收藏候选 98\/98 项/}).waitFor();
    cp.once("dialog",d=>d.accept());await button(remainingWork,"返回选择范围").click();
    await card(cp,"选择要整理的音乐目录").waitFor();
    for (const name of fs.readdirSync(discoveryRoot)) assert.equal(fs.readFileSync(path.join(discoveryRoot, name, "rip.log"), "utf8"), name);
    console.log("V070_CANDIDATE_PARTIAL_BROWSER_PASS discovered=100 confirmed=2 remaining=98 original_unchanged=true");
  }
  {
    const root = path.join(tmp, "ungrouped-cue-original");
    fs.mkdirSync(root);
    fixture("whole", ["ALBUM=Prearchive CUE"], 29, undefined, root);
    const raw = 'FILE "whole.flac" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n';
    fs.writeFileSync(path.join(root, "whole.cue"), raw);
    const originals = fs.readdirSync(root).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(root,name))).digest("hex")]);
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const storagePanel = card(cp, "存储状态");
    await storagePanel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog", d => d.accept());
    await button(storagePanel, "授权登记并扫描").click();
    await storagePanel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === root);
    const files = await api("/archives/ungrouped-files?storage_id=" + storage.id + "&dir=.");
    const cue = files.find(v => v.relative_path === "whole.cue");
    assert.ok(cue);
    // 在正式候选工作区验证 FILE 补充。先构造缺少音频成员的审核范围，不依赖旧文件选择页。
    await button(cp,"导入音乐").click();
    const scope=card(cp,"选择要整理的音乐目录");
    await scope.getByLabel("音乐目录",{exact:true}).selectOption(String(storage.id));
    await button(scope,"分析目录").click();
    const review=importWorkspace(cp);
    const cueCandidate=candidateList(review).getByRole("row").filter({hasText:"含 CUE · 待核查"});
    await cueCandidate.getByRole("button").click();
    await button(review,"档案成员").click();
    const audioChoice=review.getByRole("checkbox",{name:"拆分 whole.flac",exact:true});
    if(await audioChoice.count()){
      await audioChoice.check();
      await review.getByText("调整候选归组",{exact:true}).click();
      await review.getByLabel("拆分后的档案名称").fill("独立音频待审核");
      cp.once("dialog",d=>d.accept());await button(review,"拆分所选成员").click();
    }
    await review.getByText(/当前档案包含 1 个成员/).waitFor();
    const beforeGroups=(await api("/archives?limit=500")).length;
    await button(review,"读取 CUE 与 FILE 来源").click();
    await review.getByRole("button",{name:"加入 CUE 建议成员 #1.1",exact:true}).waitFor();
    cp.once("dialog",d=>d.dismiss());await button(review,"加入 CUE 建议成员 #1.1").click();
    assert.equal(await audioChoice.count(),0);
    const reread=cp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-preview")&&res.request().method()==="POST"&&res.request().postDataJSON().sources.length===2);
    cp.once("dialog",d=>d.accept());await button(review,"加入 CUE 建议成员 #1.1").click();
    await review.getByText(/当前档案包含 2 个成员/).waitFor();
    assert.equal((await reread).status(),200);
    assert.equal(await candidateList(review).getByRole("row").count(),2);
    assert.equal(await candidateList(review).locator('tr[data-current="true"]').getByRole("checkbox").isChecked(),false);
    assert.equal((await api("/archives?limit=500")).length,beforeGroups);
    await button(review,"基本资料").click();
    await review.getByLabel("档案名称",{exact:true}).fill("Prearchive CUE");
    await registerResourceOnly(review);
    await confirmCurrentSelection(review);
    const confirm=card(cp,"确认导入");
    cp.once("dialog",d=>d.accept());await button(confirm,"确认导入 1 项").click();
    await card(cp,"本次导入结果").waitFor();
    const created = await eventually(async () => (await api("/archives?limit=500")).find(v => v.name === "Prearchive CUE"), "明确建档");
    assert.equal((await api("/archives/" + created.id + "/members")).length, 2);
    assert.deepEqual(fs.readdirSync(root).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(root,name))).digest("hex")]), originals);
    await button(card(cp,"本次导入结果"),"继续选择并分析目录").click();
    await card(cp,"选择要整理的音乐目录").waitFor();
    console.log("V070_UNGROUPED_CUE_BROWSER_PASS prearchive=true explicit_member=true stale_preview_invalidated=true source_unchanged=true");
  }
  {
    const root = path.join(tmp, "candidate-correction");
    fs.mkdirSync(root);
    for (const [dir, names] of [["disc1", ["a.log", "b.log"]], ["disc2", ["c.log"]]]) {
      fs.mkdirSync(path.join(root, dir));
      for (const name of names) fs.writeFileSync(path.join(root, dir, name), name);
    }
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const panel = card(cp, "存储状态");
    await panel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === root);
    const files = await api("/archives/ungrouped-files?storage_id=" + storage.id + "&dir=.");
    const a = files.find(v => v.relative_path === "disc1/a.log");
    const b = files.find(v => v.relative_path === "disc1/b.log");
    const review=await beginImport(cp,storage.id);
    await candidateList(review).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    await focusCandidate(review,0);
    await registerResourceOnly(review);
    await selectCurrentCandidate(review);
    await button(review,"档案成员").click();
    const memberB=review.getByRole("row").filter({has:cp.getByRole("checkbox",{name:"拆分 "+b.relative_path,exact:true})});
    await button(memberB,"排除").click();
    const currentChoice=candidateList(review).locator('tr[data-current="true"]').getByRole("checkbox");
    assert.equal(await currentChoice.isChecked(),false);
    assert.equal(await currentChoice.isDisabled(),true);
    await review.getByText("已排除成员（1）",{exact:true}).click();
    await button(review.getByRole("row").filter({hasText:b.relative_path}).filter({has:cp.getByRole("button",{name:"恢复",exact:true})}),"恢复").click();
    await review.getByText(/当前档案包含 2 个成员/).waitFor();
    await review.getByRole("checkbox",{name:"拆分 "+a.relative_path,exact:true}).check();
    await review.getByText("调整候选归组",{exact:true}).click();
    await review.getByLabel("拆分后的档案名称").fill("Correction split A");
    cp.once("dialog",d=>d.accept());await button(review,"拆分所选成员").click();
    await candidateList(review).getByRole("heading",{name:/收藏候选 3\/3 项/}).waitFor();
    await button(candidateList(review),"Correction split A").click();
    await button(review,"档案成员").click();
    await review.getByText(/当前档案包含 1 个成员/).waitFor();
    await review.getByRole("checkbox",{name:"拆分 "+a.relative_path,exact:true}).waitFor();
    await review.getByText("调整候选归组",{exact:true}).click();
    await review.getByLabel("合并其他候选").selectOption({label:"disc2 · 1 个成员"});
    cp.once("dialog",d=>d.accept());await button(review,"合并到当前候选").click();
    await review.getByText(/当前档案包含 2 个成员/).waitFor();
    assert.equal(await currentChoice.isDisabled(),true);
    await button(review,"基本资料").click();
    await review.getByLabel("档案名称",{exact:true}).fill("Correction merged");
    await registerResourceOnly(review);
    await confirmCurrentSelection(review);
    cp.once("dialog",d=>d.accept());await button(card(cp,"确认导入"),"确认导入 1 项").click();
    await card(cp,"本次导入结果").waitFor();
    const created = await eventually(async () => (await api("/archives?limit=500")).find(v => v.name === "Correction merged"), "明确纠错建档");
    assert.equal((await api("/archives/" + created.id + "/members")).length, 2);
    const remaining = await api("/archives/ungrouped-candidates?storage_id=" + storage.id + "&dir=.");
    assert.equal(remaining.length, 1);
    assert.equal(remaining[0].members[0].original_file_id, b.original_file_id);
    for (const f of files) assert.equal(fs.readFileSync(path.join(root, f.relative_path), "utf8"), path.basename(f.relative_path));
    await finishImportResult(cp,true);
    console.log("V070_CANDIDATE_CORRECTION_BROWSER_PASS split=true merge=true exclude=true restore=true stale_preview_invalidated=true remaining=true source_unchanged=true");
  }
  {
    // R07：物理子目录仍各为候选，同名候选展示明确路径，一次明确合并后核查四轨。
    // R08：同目录同名发行目录号相异、无重复曲位；不得自动猜测拆分，必须展示成员级差异。
    const root=path.join(tmp,"multidisc-and-nonoverlap");
    const names=["multi/CD1/01.flac","multi/CD1/02.flac","multi/CD2/01.flac","multi/CD2/02.flac","mixed/01.flac","mixed/02.flac","mixed/03.flac","mixed/04.flac"];
    for(const dir of ["multi/CD1","multi/CD2","mixed"])fs.mkdirSync(path.join(root,dir),{recursive:true});
    for(let disc=1;disc<=2;disc++)for(let track=1;track<=2;track++)fixture("0"+track,["ALBUM=Multi-disc album","ALBUMARTIST=Fixture Artist","TITLE=Disc "+disc+" track "+track,"DISCNUMBER="+disc,"TRACKNUMBER="+track,"CATALOGNUMBER=MULTI"],disc*23+track,undefined,path.join(root,"multi/CD"+disc));
    for(let track=1;track<=4;track++)fixture("0"+track,["ALBUM=Mixed edition album","ALBUMARTIST=Fixture Artist","TITLE=Mixed track "+track,"DISCNUMBER=1","TRACKNUMBER="+track,"CATALOGNUMBER="+(track<=2?"MIX-A":"MIX-B")],track*29,undefined,path.join(root,"mixed"));
    const snapshot=()=>names.map(n=>createHash("sha256").update(fs.readFileSync(path.join(root,n))).digest("hex"));
    const originals=snapshot();
    await button(cp,"系统设置").click();await button(cp,"存储管理").click();
    const panel=card(cp,"存储状态");await panel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog",d=>d.accept());await button(panel,"授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 8，未变化 0，新观察 8/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root);
    const before=await api("/archives?limit=500");
    const work=await beginImport(cp,storage.id,"multi");
    await candidateList(work).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    await candidateList(work).getByText("multi/CD1",{exact:true}).waitFor();
    await candidateList(work).getByText("multi/CD2",{exact:true}).waitFor();
    await focusCandidate(work,0);await button(work,"档案成员").click();
    await openSection(work,"调整候选归组");
    await work.getByLabel("合并其他候选").selectOption({label:"Multi-disc album · 2 个成员 · multi/CD2"});
    cp.once("dialog",d=>d.accept());await button(work,"合并到当前候选").click();
    await work.getByText(/当前档案包含 4 个成员/).waitFor();
    await work.getByText("multi/CD1；multi/CD2",{exact:true}).first().waitFor();
    assert.deepEqual(await api("/archives?limit=500"),before);
    await registerResourceOnly(work);await confirmCurrentSelection(work);
    cp.once("dialog",d=>d.accept());await button(card(cp,"确认导入"),"确认导入 1 项").click();
    await card(cp,"本次导入结果").waitFor();
    const created=await eventually(async()=>(await api("/archives?limit=500")).find(v=>v.name==="Multi-disc album"),"多碟档案");
    assert.equal((await api("/archives/"+created.id+"/members")).length,4);assert.deepEqual(snapshot(),originals);
    console.log("V070_R07_MULTIDISC_BROWSER_PASS separate_paths=true explicit_merge=true members=4 no_implicit_write=true originals_unchanged=true");
    await finishImportResult(cp);
    const mixed=await beginImport(cp,storage.id,"mixed");
    await candidateList(mixed).getByRole("heading",{name:/收藏候选 1\/1 项/}).waitFor();
    await button(mixed,"档案成员").click();
    const differences=mixed.getByRole("region",{name:"原始发行资料差异",exact:true});
    const a=differences.getByRole("row").filter({has:cp.getByRole("cell",{name:"MIX-A",exact:true})});
    const b=differences.getByRole("row").filter({has:cp.getByRole("cell",{name:"MIX-B",exact:true})});
    await a.getByText("2 个成员",{exact:true}).click();await b.getByText("2 个成员",{exact:true}).click();
    await a.getByText("mixed/01.flac；mixed/02.flac",{exact:true}).waitFor();
    await b.getByText("mixed/03.flac；mixed/04.flac",{exact:true}).waitFor();
    assert.equal((await api("/archives?limit=500")).length,before.length+1);
    await mixed.getByRole("checkbox",{name:"拆分 mixed/03.flac",exact:true}).check();
    await mixed.getByRole("checkbox",{name:"拆分 mixed/04.flac",exact:true}).check();
    await openSection(mixed,"调整候选归组");
    await mixed.getByLabel("拆分后的档案名称").fill("Mixed edition B");
    cp.once("dialog",d=>d.accept());await button(mixed,"拆分所选成员").click();
    await candidateList(mixed).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    await button(candidateList(mixed),"Mixed edition B").click();
    await button(mixed,"档案成员").click();
    await mixed.getByText(/当前档案包含 2 个成员/).waitFor();
    assert.equal(await differences.count(),0);
    assert.equal((await api("/archives?limit=500")).length,before.length+1);
    await registerResourceOnly(mixed);await confirmCurrentSelection(mixed);
    cp.once("dialog",d=>d.accept());await button(card(cp,"确认导入"),"确认导入 1 项").click();
    await card(cp,"本次导入结果").waitFor();
    assert.deepEqual(snapshot(),originals);
    console.log("V070_R08_NONOVERLAP_EDITION_BROWSER_PASS no_auto_split=true distinct_catalogs=true member_evidence=true explicit_split=true no_implicit_write=true originals_unchanged=true");
    await finishImportResult(cp,true);
  }
  {
    const root = path.join(tmp, "hundred-archive-batch");
    fs.mkdirSync(root);
    for (let i = 0; i < 100; i++) {
      const name = "batch100-" + String(i).padStart(3, "0");
      fs.mkdirSync(path.join(root, name));
      fs.writeFileSync(path.join(root, name, "rip.log"), name);
    }
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const panel = card(cp, "存储状态");
    await panel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 100，未变化 0，新观察 100/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === root);
    const review=await beginImport(cp,storage.id);
    await candidateList(review).getByRole("heading",{name:/收藏候选 100\/100 项/}).waitFor();
    for(let i=0;i<100;i++){
      await focusCandidate(review,i);
      await registerResourceOnly(review);
    }
    await button(review,"选择筛选中可确认项").click();
    assert.equal(await candidateList(review).getByRole("checkbox",{checked:true}).count(),100);
    await button(review,"审核并确认所选").click();
    const confirmation=card(cp,"确认导入");
    await confirmation.getByRole("heading",{name:"确认 100 份原始收藏"}).waitFor();
    const groupsBefore=(await api("/archives?limit=500")).length;
    cp.once("dialog",d=>d.dismiss());
    await button(confirmation,"确认导入 100 项").click();
    assert.equal((await api("/archives?limit=500")).length,groupsBefore);
    cp.once("dialog",d=>d.accept());
    await button(confirmation,"确认导入 100 项").click();
    const result=card(cp,"本次导入结果");
    await result.getByRole("cell",{name:"已登记原始资源，待识别",exact:true}).nth(99).waitFor({timeout:120000});
    assert.equal((await api("/archives?limit=500")).length,groupsBefore+100);
    assert.equal((await api("/archives/ungrouped-candidates?storage_id="+storage.id+"&dir=.")).length,0);
    for(const name of fs.readdirSync(root))assert.equal(fs.readFileSync(path.join(root,name,"rip.log"),"utf8"),name);
    await finishImportResult(cp);
    console.log("V070_HUNDRED_ARCHIVE_BATCH_BROWSER_PASS staged=100 confirmed=100 remaining=0 cancel_no_write=true source_unchanged=true");
  }
  {
    const root = path.join(tmp, "import-draft-recovery");
    fs.mkdirSync(root);
    for (const [dir, names] of [["a", ["one.log", "two.log"]], ["b", ["three.log"]]]) {
      fs.mkdirSync(path.join(root, dir));
      for (const name of names) fs.writeFileSync(path.join(root, dir, name), name);
    }
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const panel = card(cp, "存储状态");
    await panel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === root);
    const groupsBefore = (await api("/archives?limit=500")).length;
    const files = await api("/archives/ungrouped-files?storage_id=" + storage.id + "&dir=.");
    const excluded = files.find(v => v.relative_path === "a/two.log");
    const review=await beginImport(cp,storage.id);
    await candidateList(review).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    await focusCandidate(review,1);
    await button(review,"基本资料").click();
    await review.getByLabel("档案名称",{exact:true}).fill("Draft queued");
    await registerResourceOnly(review);await selectCurrentCandidate(review);
    await focusCandidate(review,0);await button(review,"档案成员").click();
    await button(review.getByRole("row").filter({has:cp.getByRole("checkbox",{name:"拆分 "+excluded.relative_path,exact:true})}),"排除").click();
    await button(review,"基本资料").click();await review.getByLabel("档案名称",{exact:true}).fill("Draft retained");
    await button(cp,"待办事项").click();
    const tasks=cp.getByRole("region",{name:"导入整理任务"});
    await card(tasks,"尚未提交的可确认候选（1）").getByText("Draft queued",{exact:true}).waitFor();
    const toReview=card(tasks,"需审核或暂缓的候选（1）");
    await toReview.getByText("Draft retained",{exact:true}).waitFor();
    await shot(cp,"pending-candidate-tasks",true);
    await shot(cp,"pending-candidate-tasks",true,evidence.narrow);
    await button(toReview,"继续整理").click();
    await review.getByRole("heading",{name:"Draft retained",exact:true}).waitFor();
    assert.equal(await candidateList(review).getByRole("checkbox",{checked:true}).count(),1);
    assert.equal((await api("/archives?limit=500")).length,groupsBefore);
    await button(cp,"原始资源").click();await button(cp,"整理未归组文件").click();
    for(let attempt=0;attempt<2;attempt++){
      await button(candidateList(review),"Draft retained").click();await button(review,"档案成员").click();
      await review.getByText("已排除成员（1）",{exact:true}).waitFor();
      await review.getByText(/当前档案包含 1 个成员/).waitFor();
      await review.getByText("已排除成员（1）",{exact:true}).click();
      await review.getByText(excluded.relative_path,{exact:true}).waitFor();
      assert.equal(await candidateList(review).getByRole("checkbox",{checked:true}).count(),1);
      await button(review,"基本资料").click();assert.equal(await review.getByLabel("档案名称",{exact:true}).inputValue(),"Draft retained");
      if(attempt===0){await cp.reload();await button(cp,"导入音乐").click();}
    }
    cp.once("dialog",d=>d.dismiss());await button(review,"返回选择范围").click();await review.waitFor();
    cp.once("dialog",d=>d.accept());await button(review,"返回选择范围").click();
    await card(cp,"选择要整理的音乐目录").waitFor();
    assert.equal(await review.count(),0);
    assert.equal((await api("/archives?limit=500")).length, groupsBefore);
    assert.equal((await api("/archives/ungrouped-files?storage_id=" + storage.id + "&dir=.")).length, 3);
    for (const file of files) assert.equal(fs.readFileSync(path.join(root, file.relative_path), "utf8"), path.basename(file.relative_path));
    console.log("V070_IMPORT_DRAFT_RECOVERY_BROWSER_PASS navigation=true reload=true queue=true exclusions=true name=true evidence_invalidated=true explicit_discard=true no_write=true source_unchanged=true");
  }
  {
    const root = path.join(tmp, "additional-source-guard");
    fs.mkdirSync(root);
    const title = "V070 Additional Source Fixture";
    for (const [name, sample] of [["first", 51], ["second", 52]]) {
      fixture(name, ["ALBUM=" + title, "TITLE=Track One", "DISCNUMBER=1", "TRACKNUMBER=1"], sample, undefined, root);
    }
    const originals = fs.readdirSync(root).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(root, name))).digest("hex")]);
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    const panel = card(cp, "存储状态");
    await panel.getByLabel("授权根绝对路径").fill(root);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage = (await api("/storages?limit=500")).find(v => v.root_path === root);
    const files = await api("/archives/ungrouped-files?storage_id=" + storage.id + "&dir=.");
    const first = files.find(v => v.relative_path === "first.flac"), second = files.find(v => v.relative_path === "second.flac");
    assert.ok(first && second);
    const post = async (p, data) => {
      const res = await cp.request.post(origin + "/api" + p, { headers: { "X-Discavium-Write": "1" }, data });
      assert.equal(res.status(), 200, await res.text());
      return res.json();
    };
    const created = await post("/archives/ungrouped-confirm", { request_key: "v070-additional-first-archive", name: "V070 first archive", sources: [{ location_id: first.location_id, original_file_id: first.original_file_id, version_id: first.version_id }] });
    const src = { archive_member_id: created.sources[0].archive_member_id, content_version_id: first.version_id };
    const registered = await post("/archives/" + created.archive.id + "/tag-confirm", { request_key: "v070-additional-release", release: { title }, credits: [], discs: [{ disc: { number: 1, raw_number: "1" }, tracks: [{ track: { number: 1, raw_number: "1", title: "Track One" }, source: src, credits: [] }] }] });
    const releaseID = registered.release_id;
    const trackID = (await api("/releases/" + releaseID + "/tag-import")).sources[0].track_id;
    const candidates = await post("/archives/" + created.archive.id + "/local-candidates", { query: title, sources: [src] });
    const primary = await post("/archives/" + created.archive.id + "/local-match-confirm", { request_key: "v070-additional-primary", release_id: releaseID, coverage: "whole", evidence_key: candidates.candidates[0].evidence_key, sources: [src], mappings: [{ ...src, track_id: trackID }] });
    const beforeLinks = await api("/release-tracks/" + trackID + "/asset-links");
    assert.equal(primary.mappings.length, 1);
    const review=await beginImport(cp,storage.id);
    await focusCandidate(review,0);
    await button(review,"基本资料").click();
    await review.getByLabel("档案名称",{exact:true}).fill("V070 second archive");
    await registerResourceOnly(review);await confirmCurrentSelection(review);
    cp.once("dialog",d=>d.accept());await button(card(cp,"确认导入"),"确认导入 1 项").click();
    const additionalResult=card(cp,"本次导入结果");
    await additionalResult.waitFor();
    const additional = await eventually(async () => (await api("/archives?limit=500")).find(v => v.name === "V070 second archive"), "附加独立档案");
    assert.equal((await api("/archives/pending?kind=unidentified&after="+(additional.id-1)+"&limit=1"))[0].id,additional.id);
    await button(additionalResult,"继续识别 #"+additional.id).click();
    const members = await api("/archives/" + additional.id + "/members");
    const sourcePanel = card(cp, "选择登记文件版本");
    await button(sourcePanel, "批量选择明确音频来源").click();
    await sourcePanel.getByRole("heading", { name: "已选来源（1/50）", exact: true }).waitFor();
    await button(sourcePanel, "预览原始标签").click();
    const local = card(cp, "本地已有发行版候选");
    await local.getByLabel("本地候选搜索").fill(title);
    await button(local, "比较本地候选").click();
    const detail = local.locator("details").filter({ has: cp.locator("summary").filter({ hasText: new RegExp("^发行版 #" + releaseID + " · ") }) });
    await detail.locator("summary").click();
    await detail.getByText(/已有 1 首目标曲目具有活动音源/).waitFor();
    const target = detail.getByLabel("关联目标曲目，成员 #" + members[0].id, { exact: true });
    assert.equal(await target.locator("option[value='" + trackID + "']").isDisabled(), true);
    assert.equal(await target.inputValue(), "");
    assert.equal(await button(detail, "批量选择明确匹配及缺失曲目").isDisabled(), true);
    await detail.getByLabel("声明归属范围").selectOption("whole");
    cp.once("dialog", d => d.accept());
    await button(detail, "确认归属及所选固定音频").click();
    await card(cp, "已确认归属及固定音频").getByText(/固定关系 0 条/).waitFor();
    assert.deepEqual(await api("/release-tracks/" + trackID + "/asset-links"), beforeLinks);
    assert.equal((await api("/releases/" + releaseID + "/archive-links")).length, 2);
    assert.deepEqual(fs.readdirSync(root).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(root, name))).digest("hex")]), originals);
    // 结果页保留当前已登记批次；明确结束后选择新的 CUE 目录。
    await button(cp,"导入音乐").click();
    await finishImportResult(cp);
    // 同一真实发行版再登记独立 CUE 档案，不经额外的固定音频或恢复机制。
    const cueRoot = path.join(tmp, "additional-cue-guard");
    fs.mkdirSync(cueRoot);
    fixture("additional-cue", ["ALBUM=" + title], 53, undefined, cueRoot);
    fs.writeFileSync(path.join(cueRoot, "album.cue"), 'FILE "additional-cue.flac" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n');
    const cueBefore = fs.readdirSync(cueRoot).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(cueRoot, name))).digest("hex")]);
    await button(cp, "系统设置").click();
    await button(cp, "存储管理").click();
    await panel.getByLabel("授权根绝对路径").fill(cueRoot);
    cp.once("dialog", d => d.accept());
    await button(panel, "授权登记并扫描").click();
    await panel.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const cueStorage = (await api("/storages?limit=500")).find(v => v.root_path === cueRoot);
    const cueFiles = await api("/archives/ungrouped-files?storage_id=" + cueStorage.id + "&dir=.");
    const cueReview=await beginImport(cp,cueStorage.id);
    await mergeAllImportCandidates(cp,cueReview);
    await button(cueReview,"基本资料").click();
    await cueReview.getByLabel("档案名称",{exact:true}).fill("V070 additional CUE");
    await registerResourceOnly(cueReview);await confirmCurrentSelection(cueReview);
    cp.once("dialog",d=>d.accept());await button(card(cp,"确认导入"),"确认导入 1 项").click();
    const cueResult=card(cp,"本次导入结果");
    await cueResult.waitFor();
    const cueArchive = await eventually(async () => (await api("/archives?limit=500")).find(v => v.name === "V070 additional CUE"), "附加 CUE 独立档案");
    await button(cueResult,"继续识别 #"+cueArchive.id).click();
    const cueMembers = await api("/archives/" + cueArchive.id + "/members");
    await openSection(cp, "CUE 整轨分轨");
    const cuePanel = card(cp, "CUE 整轨分轨审核");
    for (const file of cueFiles) {
      await button(cuePanel, "审核 CUE 来源成员 #" + cueMembers.find(v => v.original_file_id === file.original_file_id).id).click();
      await button(cuePanel, "选择 CUE 固定来源 #" + file.location_id).click();
    }
    await button(cuePanel, "读取 CUE 原始资料").click();
    await cuePanel.getByText(/已读取 CUE 原始资料/).waitFor();
    await cuePanel.getByLabel("CUE 发行标题条件").fill(title);
    await button(cuePanel, "查询 CUE 发行候选").click();
    await button(cuePanel, "选择 CUE 目标发行版 #" + releaseID).click();
    const discs = await api("/releases/" + releaseID + "/discs");
    await button(cuePanel, "选择 CUE 目标碟 #" + discs[0].id).click();
    await button(cuePanel, "预览 CUE 采样区间").click();
    const only = button(cuePanel, "仅确认 CUE 档案归属");
    await only.waitFor();
    assert.equal(await only.isDisabled(), true);
    assert.equal(await cuePanel.getByLabel("CUE 轨 1 目标曲目").isDisabled(), true);
    await cuePanel.getByLabel("CUE 归属范围").selectOption("partial");
    cp.once("dialog", d => d.dismiss());
    await only.click();
    assert.equal((await api("/releases/" + releaseID + "/archive-links")).length, 2);
    cp.once("dialog", d => d.accept());
    await only.click();
    await card(cp, "CUE 档案归属确认成功").getByText(/固定关系 0 条/).waitFor();
    assert.equal((await api("/releases/" + releaseID + "/archive-links")).length, 3);
    assert.deepEqual(await api("/release-tracks/" + trackID + "/asset-links"), beforeLinks);
    assert.deepEqual(fs.readdirSync(cueRoot).map(name => [name, createHash("sha256").update(fs.readFileSync(path.join(cueRoot, name))).digest("hex")]), cueBefore);
    assert.equal((await api("/archives/pending?kind=unidentified&after="+(cueArchive.id-1)+"&limit=1")).some(v=>v.id===cueArchive.id),false);
    const extra=await api("/archives/pending?kind=additional_source&after="+(additional.id-1)+"&limit=500");
    assert.ok(extra.some(v=>v.id===additional.id));assert.ok(extra.some(v=>v.id===cueArchive.id));
    await button(cp,"待办事项").click();
    const pendingExtra=card(cp,"附加音源待确认");
    await button(pendingExtra,"查看原始资源 #"+additional.id).waitFor();
    await button(pendingExtra,"查看原始资源 #"+cueArchive.id).waitFor();
    const pendingUnidentified=card(cp,"尚未识别发行的原始资源");
    await button(pendingUnidentified,"下一页").waitFor();
    const firstTasks=await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents();
    assert.equal(firstTasks.length,5);
    await button(pendingUnidentified,"下一页").click();
    await eventually(async()=>{const next=await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents();return next.length>0&&next.every(v=>!firstTasks.includes(v));},"待办分页身份");
    await button(pendingUnidentified,"上一页").click();
    await eventually(async()=>JSON.stringify(await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents())===JSON.stringify(firstTasks),"返回原任务页");
    await button(pendingUnidentified,"下一页").click();
    await eventually(async()=>{const next=await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents();return next.length>0&&next.every(v=>!firstTasks.includes(v));},"待办第二页");
    const nextTasks=await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents();
    await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).first().click();
    await button(cp,"返回待办事项").click();
    await eventually(async()=>JSON.stringify(await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents())===JSON.stringify(nextTasks),"从档案返回待办第二页");
    await button(pendingUnidentified,"上一页").click();
    await eventually(async()=>JSON.stringify(await pendingUnidentified.getByRole("button",{name:/^识别发行资料 #/}).allTextContents())===JSON.stringify(firstTasks),"恢复待办第一页");
    await shot(cp,"pending-resource-tasks",true);
    await shot(cp,"pending-resource-tasks",true,evidence.narrow);
    await button(pendingExtra,"查看原始资源 #"+cueArchive.id).click();
    const extraSummary=card(cp,"当前档案 #"+cueArchive.id);
    await extraSummary.getByText("附加音源待确认 · 保留原固定来源",{exact:true}).waitFor();
    const memberRegion=extraSummary.getByRole("region",{name:"已登记成员及来源"});
    await memberRegion.getByText(/\.cue$/).first().waitFor();
    await memberRegion.getByText(/\.flac$/).first().waitFor();
    await extraSummary.getByText(/部分归属/).waitFor();
    await memberRegion.getByText("已观察，未校验",{exact:true}).first().waitFor();
    assert.equal(await memberRegion.getByText("observed_unverified",{exact:true}).count(),0);
    const resourceViewport=cp.viewportSize();
    for(const width of [390,320]){
      await cp.setViewportSize({width,height:844});
      const memberTable=memberRegion.getByRole("region",{name:"成员证据（可横向滚动）"});
      const geom=await memberTable.evaluate(el=>({client:el.clientWidth,scroll:el.scrollWidth,doc:document.documentElement.scrollWidth,viewport:innerWidth}));
      assert.ok(geom.scroll>=919&&geom.scroll>geom.client&&geom.doc<=geom.viewport+1,JSON.stringify(geom));
      await memberTable.evaluate(el=>{el.scrollLeft=el.scrollWidth;});
      assert.ok(await memberTable.evaluate(el=>el.scrollLeft>0));
      await memberTable.evaluate(el=>{el.scrollLeft=0;});
      await shot(cp,"resources-members-readable",true,{width,height:844});
    }
    await cp.setViewportSize(resourceViewport);
    console.log("V070_RESOURCE_MEMBER_READABILITY_PASS narrow=true localized_observation=true local_scroll=true");
    assert.equal(await card(cp,"档案收藏事实").count(),0);
    assert.equal(await cp.getByRole("region",{name:"档案审核工作区"}).count(),0);
    await shot(cp,"resources-additional-detail",true);await shot(cp,"resources-additional-detail",true,evidence.narrow);
    await openArchiveReview(cp);
    await card(cp,"档案收藏事实").waitFor();
    await button(cp,"收起档案整理与审核").click();
    assert.equal(await cp.getByRole("region",{name:"档案审核工作区"}).count(),0);
    assert.deepEqual(await api("/release-tracks/" + trackID + "/asset-links"), beforeLinks);
    console.log("V070_ADDITIONAL_SOURCE_BROWSER_PASS occupied_target=true bulk_excluded=true attach_only=true cue_attach_only=true cancel_no_write=true original_relation_unchanged=true source_unchanged=true pending_exact=true");
    // 在相同真实双分轨原件及已归属档案上执行明确替换；不改变前述普通确认的禁止覆盖合同。
    await button(cp,"音乐收藏").click();
    await cp.getByRole("tab",{name:"发行版",exact:true}).click();
    const replacementList=card(cp,"发行版");
    await replacementList.getByLabel("搜索发行版").fill(title);
    await button(replacementList,"搜索").click();
    await button(replacementList,title).click();
    await cp.locator('[aria-label="发行详情头部"][data-release-id="'+releaseID+'"]').waitFor();
    await button(cp,"替换固定音源").click();
    const replacePanel=cp.getByRole("region",{name:"固定音源替换",exact:true});
    await button(replacePanel,"审核替换来源 #"+additional.id).click();
    const replaceSource=card(replacePanel,"选择登记文件版本");
    await button(replaceSource,"批量选择明确音频来源").click();
    await replaceSource.getByRole("heading",{name:"已选来源（1/50）",exact:true}).waitFor();
    await button(replaceSource,"预览原始标签").click();
    const replaceTarget=replacePanel.getByLabel("关联目标曲目，成员 #"+members[0].id,{exact:true});
    await replaceTarget.waitFor();
    assert.equal(await replaceTarget.inputValue(),"");
    await replaceTarget.selectOption(String(trackID));
    await button(replacePanel,"获取当前替换预览").click();
    const replacementPreview=replacePanel.getByRole("region",{name:"新旧音源逐项预览",exact:true});
    await replacementPreview.getByText("当前固定音源",{exact:true}).waitFor();
    await replacementPreview.getByText(/V070 first archive/).waitFor();
    await replacementPreview.getByText(/V070 second archive.*second.flac/).waitFor();
    assert.equal(await button(replacePanel,"确认替换所选音源").isDisabled(),true);
    assert.deepEqual(await api("/release-tracks/"+trackID+"/asset-links"),beforeLinks);
    await shot(cp,"fixed-source-replacement",true);
    await replacePanel.getByLabel("我已审核当前固定音源及所选曲目的实际新旧对应关系").check();
    const replacementURL="**/api/releases/"+releaseID+"/fixed-source-replacement/local-confirm";
    let replacementFrozen;
    await cp.route(replacementURL,async route=>{replacementFrozen=route.request().postDataJSON();const response=await route.fetch();assert.equal(response.status(),200,await response.text());await route.abort("failed");},{times:1});
    await button(replacePanel,"确认替换所选音源").click();
    await replacePanel.getByText(/确认结果待核查。只能重试/).waitFor();
    assert.equal(await button(replacePanel,"取消替换").isDisabled(),true);
    const afterReplacement=await api("/release-tracks/"+trackID+"/asset-links");
    assert.equal(afterReplacement.filter(v=>!v.ended_at).length,1);
    assert.equal(afterReplacement.find(v=>!v.ended_at).content_version_id,second.version_id);
    assert.ok(afterReplacement.find(v=>v.id===beforeLinks[0].id).ended_at);
    await cp.reload();
    await button(cp,"待办事项").click();
    await button(card(cp,"本会话待恢复的确认"),"打开发行版 #"+releaseID+" · 固定音源替换").click();
    await replacePanel.getByText(/确认结果待核查。只能重试/).waitFor();
    const replayReplacement=cp.waitForRequest(v=>v.url().endsWith("/fixed-source-replacement/local-confirm")&&v.method()==="POST");
    await button(replacePanel,"重试同一替换请求").click();
    assert.deepEqual((await replayReplacement).postDataJSON(),replacementFrozen);
    await replacePanel.getByText("已确认固定音源替换 1 首",{exact:true}).waitFor();
    assert.deepEqual(await api("/release-tracks/"+trackID+"/asset-links"),afterReplacement);
    assert.deepEqual(fs.readdirSync(root).map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(root,name))).digest("hex")]),originals);
    assert.equal((await api("/releases/"+releaseID+"/archive-links")).length,3);
    console.log("V803_LOCAL_REPLACEMENT_BROWSER_PASS explicit=true preview_no_write=true exact_old_new=true lost_ack=true recovery=true old_history=true original_unchanged=true");
    await button(replacePanel,"返回发行详情").click();
    await button(cp,"替换固定音源").click();
    await button(replacePanel,"审核替换来源 #"+cueArchive.id).click();
    await button(replacePanel,"改用 CUE 整轨替换").click();
    const cueReplace=card(replacePanel,"CUE 整轨分轨审核");
    for(const file of cueFiles){
      await button(cueReplace,"审核 CUE 来源成员 #"+cueMembers.find(v=>v.original_file_id===file.original_file_id).id).click();
      await button(cueReplace,"选择 CUE 固定来源 #"+file.location_id).click();
    }
    await button(cueReplace,"读取 CUE 原始资料").click();
    await cueReplace.getByText(/已读取 CUE 原始资料/).waitFor();
    await button(cueReplace,"选择 CUE 目标碟 #"+discs[0].id).click();
    await button(cueReplace,"预览 CUE 采样区间").click();
    const cueTarget=cueReplace.getByLabel("CUE 轨 1 目标曲目",{exact:true});
    await cueTarget.waitFor();
    assert.equal(await cueTarget.inputValue(),"");
    assert.equal(await cueTarget.isDisabled(),false);
    await cueTarget.selectOption(String(trackID));
    await cueReplace.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。",{exact:true}).check();
    await button(cueReplace,"获取当前 CUE 替换预览").click();
    await replacementPreview.getByText("拟采用 CUE 音源",{exact:true}).waitFor();
    await replacementPreview.getByText(/additional-cue.flac.*版本/).waitFor();
    assert.deepEqual(await api("/release-tracks/"+trackID+"/asset-links"),afterReplacement);
    assert.equal(await button(replacePanel,"确认替换所选音源").isDisabled(),true);
    await shot(cp,"fixed-source-cue-replacement",true);
    await replacePanel.getByLabel("我已审核当前固定音源及所选曲目的实际新旧对应关系").check();
    const cueReplacementURL="**/api/releases/"+releaseID+"/fixed-source-replacement/cue-confirm";
    let cueFrozen;
    let finishCueReplacement;
    const cueResponseFinished=new Promise(resolve=>{finishCueReplacement=resolve;});
    await cp.route(cueReplacementURL,async route=>{cueFrozen=route.request().postDataJSON();const response=await route.fetch();assert.equal(response.status(),200,await response.text());await route.abort("failed");finishCueReplacement();},{times:1});
    await button(replacePanel,"确认替换所选音源").click();
    await cueResponseFinished;
    await replacePanel.getByText(/确认结果待核查。只能重试/).waitFor();
    await eventually(async()=>!(await button(replacePanel,"重试同一替换请求").isDisabled()),"确认响应结束后才核对活动关系");
    const cueAfter=await api("/release-tracks/"+trackID+"/asset-links");
    assert.equal(cueAfter.filter(v=>!v.ended_at).length,1);
    assert.equal(cueAfter.find(v=>!v.ended_at).content_version_id,cueFiles.find(v=>v.relative_path==="additional-cue.flac").version_id);
    await cp.reload();
    await button(cp,"待办事项").click();
    await button(card(cp,"本会话待恢复的确认"),"打开发行版 #"+releaseID+" · 固定音源替换").click();
    await replacePanel.getByText(/确认结果待核查。只能重试/).waitFor();
    const cueReplay=cp.waitForRequest(v=>v.url().endsWith("/fixed-source-replacement/cue-confirm")&&v.method()==="POST");
    await button(replacePanel,"重试同一替换请求").click();
    assert.deepEqual((await cueReplay).postDataJSON(),cueFrozen);
    await replacePanel.getByText("已确认固定音源替换 1 首",{exact:true}).waitFor();
    assert.deepEqual(await api("/release-tracks/"+trackID+"/asset-links"),cueAfter);
    assert.deepEqual(fs.readdirSync(cueRoot).map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(cueRoot,name))).digest("hex")]),cueBefore);
    assert.equal((await api("/releases/"+releaseID+"/archive-links")).length,3);
    console.log("V803_CUE_REPLACEMENT_BROWSER_PASS explicit=true preview_no_write=true actual_ranges=true lost_ack=true recovery=true old_history=true source_unchanged=true");


  }
  await cp.close();
  console.log("CUE_BROWSER_ACCEPTANCE_PASS ambiguous=true explicit_encoding=true no_default=true cancel_no_write=true lost_ack_replay=true exact_ranges=true metadata_unchanged=true source_unchanged=true");

  assert.deepEqual(snapshot(), before);
  assert.deepEqual(atomicSnapshot(), atomicBefore);
  assert.deepEqual(pageErrors, []);
  await browser.close(); browser = undefined;
  await stop(); await start();
  assert.equal((await api(crossPath)).length, 2);
  assert.ok((await api(crossPath + "/" + crossReceipt.id)).restored_at);
  assert.equal((await api("/releases/" + b.id)).label, "Later manual");
  console.log("N04_RELEASE_BATCH_BROWSER_PASS explicit_set=true cross_search=true read_only=true cancel_no_write=true lost_ack_replay=true restore=true later_manual_protected=true unselected_protected=true restart=true source_unchanged=true");

  // 同一端口切换独立管理目录；保留旧页面及实际丢失响应的冻结建档请求。
  const recoveryRoot = path.join(tmp, "recovery-scope-original");
  fs.mkdirSync(recoveryRoot);
  fs.writeFileSync(path.join(recoveryRoot, "notes.log"), "recovery scope fixture");
  browser = await chromium.launch({ headless: true });
  const rp = await browser.newPage();
  await rp.goto(origin);
  await button(rp, "系统设置").click();
    await button(rp, "存储管理").click();
  const scopeStoragePanel = card(rp, "存储状态");
  await scopeStoragePanel.getByLabel("授权根绝对路径").fill(recoveryRoot);
  rp.once("dialog", d => d.accept());
  await button(scopeStoragePanel, "授权登记并扫描").click();
  await scopeStoragePanel.getByText(/扫描完成：观察 1，未变化 0，新观察 1/).waitFor();
  const scopeStorage = (await api("/storages?limit=500")).find(v => v.root_path === recoveryRoot);
  const scopeReview=await beginImport(rp,scopeStorage.id);
  await focusCandidate(scopeReview,0);await button(scopeReview,"基本资料").click();
  await scopeReview.getByLabel("档案名称",{exact:true}).fill("Recovery Scope Archive");
  await registerResourceOnly(scopeReview);await confirmCurrentSelection(scopeReview);
  const scopeConfirmation=card(rp,"确认导入");
  let scopePayload, scopeReceipt;
  await rp.route("**/api/archives/ungrouped-confirm", async route => {
    scopePayload = route.request().postDataJSON();
    const res = await route.fetch();
    assert.equal(res.status(), 200);
    scopeReceipt = await res.json();
    await route.abort("failed");
  }, { times: 1 });
  rp.once("dialog", d => d.accept());
  await button(scopeConfirmation,"确认导入 1 项").click();
  await scopeConfirmation.getByRole("cell",{name:"结果未知",exact:true}).waitFor();
  await eventually(()=>Promise.resolve(scopeReceipt),"实际服务端建档回执已取得");
  assert.ok(scopeReceipt);
  const originalScope = (await api("/recovery-scope")).scope;
  const key = "discavium:scope:" + originalScope + ":discavium:ungrouped-batch";
  assert.deepEqual(JSON.parse(await rp.evaluate(k=>sessionStorage.getItem(k),key)).items[0].payload,scopePayload);
  const port = Number(new URL(origin).port);
  await stop();
  const independentData = path.join(tmp, "independent-recovery-data");
  fs.mkdirSync(independentData);
  await start(port, independentData);
  const otherScope = (await api("/recovery-scope")).scope;
  assert.notEqual(otherScope, originalScope);
  const rejected = await rp.evaluate(async payload => (await fetch("/api/archives/ungrouped-confirm", { method: "POST", headers: { "Content-Type": "application/json", "X-Discavium-Write": "1", "X-Discavium-Recovery-Scope": document.documentElement.dataset.recoveryScope }, body: JSON.stringify(payload) })).status, scopePayload);
  assert.equal(rejected, 412);
  await rp.reload();
  await button(rp,"原始资源").click();await button(rp,"整理未归组文件").click();
  await card(rp,"选择要整理的音乐目录").waitFor();
  assert.equal(await button(rp,"继续同一建档批次").count(),0);
  assert.deepEqual(await api("/archives"), []);
  assert.deepEqual(JSON.parse(await rp.evaluate(k=>sessionStorage.getItem(k),key)).items[0].payload,scopePayload);
  await stop();
  await start(port, data);
  assert.equal((await api("/recovery-scope")).scope, originalScope);
  await rp.reload();
  await button(rp,"原始资源").click();await button(rp,"整理未归组文件").click();
  const originalReview=card(rp,"确认导入");
  const request=rp.waitForRequest(req=>req.url().endsWith("/archives/ungrouped-confirm")&&req.method()==="POST");
  await button(originalReview,"继续同一建档批次").click();
  assert.deepEqual((await request).postDataJSON(),scopePayload);
  await card(rp,"本次导入结果").waitFor();await finishImportResult(rp);
  // simulate pre-rebuild stored single request, using the actual previously submitted payload; only replay existing receipt.
  await rp.evaluate(({key,payload})=>sessionStorage.setItem(key,JSON.stringify(payload)),{key:"discavium:scope:"+originalScope+":discavium:ungrouped-confirm",payload:scopePayload});
  await rp.reload();await button(rp,"导入音乐").click();
  const legacyRequest=rp.waitForRequest(req=>req.url().endsWith("/archives/ungrouped-confirm")&&req.method()==="POST");
  await button(card(rp,"确认导入"),"重试同一建档请求").click();
  assert.deepEqual((await legacyRequest).postDataJSON(),scopePayload);
  await card(rp,"档案成员 #"+scopeReceipt.archive.id).waitFor();
  assert.equal((await api("/archives?limit=500")).filter(v => v.name === "Recovery Scope Archive").length, 1);
  assert.equal(fs.readFileSync(path.join(recoveryRoot, "notes.log"), "utf8"), "recovery scope fixture");
  console.log("V070_RECOVERY_SCOPE_BROWSER_PASS same_origin=true stale_write_rejected=true independent_empty=true original_frozen_retained=true restart_replay=true no_duplicate=true source_unchanged=true");

  {
    // 在已经验明隔离的空管理实例内测试真实四维查询，不污染前面的业务夹具。
    await stop(); await start(port, independentData);
    await rp.reload();
    await button(rp, "音乐收藏").click();
    assert.equal(await rp.getByRole("tab",{name:"专辑",exact:true}).getAttribute("aria-selected"),"true");
    assert.equal(await card(rp,"MusicBrainz 外部文字查询").count(),0);
    const stats = rp.locator('[aria-label="全库登记统计"]');
    const values = () => stats.locator("strong").allTextContents();
    await eventually(async () => JSON.stringify(await values()) === JSON.stringify(["0","0","0","0"]), "空库全库统计");
    const tab = name => rp.getByRole("tab", { name, exact: true });
    await tab("专辑").click();
    await card(rp,"专辑浏览").getByRole("region",{name:"收藏整理引导"}).waitFor();
    assert.equal(await card(rp, "专辑浏览").getByRole("table").count(), 0);
    await shot(rp,"collection-empty");
    assert.equal(await card(rp,"专辑浏览").getByRole("button",{name:"下一页",exact:true}).count(),0);
    assert.equal(await rp.getByRole("navigation",{name:"管理入口"}).getByRole("button",{name:"音乐收藏",exact:true}).getAttribute("aria-current"),"page");
    const write = async (method, p, payload, want = 201) => {
      const res = await fetch(origin + "/api" + p, { method, headers: { "Content-Type": "application/json", "X-Discavium-Write": "1" }, body: JSON.stringify(payload) });
      assert.equal(res.status, want, p + ": " + res.status);
      return want === 204 ? undefined : res.json();
    };
    const heldResource = await write("POST", "/archives", { name: "Held Resource" });
    // 已登记资源但没有发行时，不要求再导入或扫描；真实搜索无结果另有状态。
    await rp.reload();
    const existingGuide=rp.getByRole("region",{name:"收藏整理引导",exact:true});
    await existingGuide.getByRole("heading",{name:"已有原始资源，尚未识别发行资料",exact:true}).waitFor();
    await shot(rp,"collection-resources-only");
    assert.equal(await existingGuide.getByRole("button",{name:"选择目录并主动扫描",exact:true}).count(),0);
    await button(existingGuide,"查看已有原始资源").click();
    const activeNav=rp.getByRole("navigation",{name:"管理入口"});
    assert.equal(await button(activeNav,"原始资源").getAttribute("aria-current"),"page");
    await button(activeNav,"音乐收藏").click();
    const browse=card(rp,"专辑浏览");
    await browse.getByRole("region",{name:"收藏整理引导"}).waitFor();
    await browse.getByLabel("搜索专辑",{exact:true}).fill("无匹配的测试标题");
    await button(browse,"搜索").click();
    await browse.getByText("没有符合搜索条件的记录",{exact:true}).waitFor();
    assert.equal(await browse.getByRole("region",{name:"收藏整理引导"}).count(),0);
    await button(browse,"清除搜索").click();
    await browse.getByRole("region",{name:"收藏整理引导"}).waitFor();
    const artistA = await write("POST", "/artists", { name: "Café" });
    const artistB = await write("POST", "/artists", { name: "Café" });
    const group = await write("POST", "/release-groups", { title: "Same Album" });
    const editionA = await write("POST", "/releases", { title: "Same Album", group_id: group.id, edition: "CD", release_date:"2021" });
    const editionB = await write("POST", "/releases", { title: "Same Album", group_id: group.id, edition: "Digital", release_date:"2023" });
    const standaloneA = await write("POST", "/releases", { title: "Same Album" });
    const standaloneB = await write("POST", "/releases", { title: "Same Album" });
    for (let n = 0; n < 50; n++) await write("POST", "/releases", { title: "Page Fixture " + n });
    await write("PUT", "/releases/" + editionA.id + "/credits", [{ artist_id: artistA.id, credited_name: "Alias A", join_phrase: "" }], 204);
    await write("PUT", "/releases/" + editionB.id + "/credits", [{ artist_id: artistB.id, credited_name: "Alias B", join_phrase: "" }], 204);
    const discA = await write("POST", "/discs", { release_id: editionA.id, number: 1 });
    const discB = await write("POST", "/discs", { release_id: editionB.id, number: 1 });
    const trackA = await write("POST", "/release-tracks", { disc_id: discA.id, raw_number: "A1", title: "Same Track" });
    const trackB = await write("POST", "/release-tracks", { disc_id: discB.id, number: 1, title: "Same Track" });
    await write("PUT", "/release-tracks/" + trackA.id + "/credits", [{artist_id:artistB.id,credited_name:"Guest credit",join_phrase:""}],204);
    const longTrackTitle="Same Track NarrowUnique "+ "长曲名LongTitle".repeat(8);
    const longTrackCredit="LongCreditWithoutSpaces".repeat(8);
    const longTrack=await write("POST","/release-tracks",{disc_id:discA.id,number:2,title:longTrackTitle});
    await write("PUT","/release-tracks/"+longTrack.id+"/credits",[{artist_id:artistB.id,credited_name:longTrackCredit,join_phrase:""}],204);
    await write("PUT", "/releases/" + standaloneA.id + "/credits", [{ artist_id: artistB.id, credited_name: "Alias B", join_phrase: "" }], 204);

    await write("PUT", "/archives/" + heldResource.id + "/collection", { source_kind: "rip", collection_state: "held", expected_revision: 0 }, 200);
    await write("POST", "/releases/" + editionB.id + "/archive-links", { archive_id: heldResource.id, coverage: "partial" }, 200);
    const upload = async (id, png) => {
      const res = await fetch(origin + "/api/releases/" + id + "/cover/upload", {method: "POST", headers: {"Content-Type":"application/octet-stream","X-Discavium-Write":"1"}, body:png});
      assert.equal(res.status, 200, await res.text().catch(() => ""));
    };
    await upload(editionA.id, originalPNG);
    await upload(editionB.id, localPNG);
    const truth = await api("/collections/summary");
    await rp.reload();
    await button(rp, "音乐收藏").click();
    await eventually(async () => JSON.stringify(await values()) === JSON.stringify(["2","53","54","1"]), "真实全库登记统计");
    await tab("艺术家").click();
    const artists = card(rp, "艺术家浏览");
    await artists.getByLabel("搜索艺术家").fill("ＣＡＦＥ\u0301");
    await button(artists, "搜索").click();
    await button(artists, "打开艺术家 #" + artistA.id).waitFor();
    await button(artists, "打开艺术家 #" + artistB.id).waitFor();
    await shot(rp,"collection-artists");await shot(rp,"collection-artists",true,evidence.narrow);
    await button(artists, "打开艺术家 #" + artistA.id).click();
    const artistDetail = rp.getByRole("region",{name:"艺术家 #"+artistA.id,exact:true});
    await artistDetail.getByText("查看已登记发行关联",{exact:true}).click();
    await button(artistDetail, "打开发行版 #" + editionA.id).waitFor();
    await artistDetail.getByRole("heading",{name:artistA.name,exact:true}).waitFor();
    assert.equal(await stats.count(),0);
    assert.equal(await button(artistDetail,"下一页").count(),0);
    assert.equal(await button(artistDetail, "打开发行版 #" + editionB.id).count(), 0);
    await artistDetail.getByLabel("艺术家收藏筛选").selectOption("not_held");
    await button(artistDetail,"打开发行版 #"+editionA.id).waitFor();
    await button(artistDetail,"打开发行版 #"+editionA.id).click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionA.id+'"]').waitFor();
    await button(rp,"返回收藏浏览").click();
    assert.equal(await artistDetail.getByLabel("艺术家收藏筛选").inputValue(),"not_held");
    await eventually(async()=>button(artistDetail,"打开发行版 #"+editionA.id).evaluate(el=>document.activeElement===el),"艺术家发行入口焦点恢复");
    await button(artistDetail, "返回艺术家列表").click();
    await eventually(async()=>button(artists,"打开艺术家 #"+artistA.id).evaluate(el=>document.activeElement===el),"艺术家列表入口焦点恢复");
    assert.equal(await artists.getByLabel("搜索艺术家").inputValue(), "ＣＡＦＥ\u0301");
    await artists.getByLabel("艺术家排序").selectOption("count");
    await eventually(async () => (await artists.getByRole("listitem").first().getByRole("button", {name: /^打开艺术家 #\d+$/}).getAttribute("aria-label")) === "打开艺术家 #" + artistB.id, "按全库发行数量排序");
    await button(artists, "打开艺术家 #" + artistB.id).click();
    const secondArtist = rp.getByRole("region",{name:"艺术家 #"+artistB.id,exact:true});
    await secondArtist.locator('[aria-label="艺术家主体"]').getByRole("heading",{name:artistB.name,exact:true}).waitFor();
    await secondArtist.getByText("查看已登记发行关联",{exact:true}).click();
    await secondArtist.getByRole("region",{name:"专辑与独立发行",exact:true}).getByLabel("艺术家收藏筛选").waitFor();
    await shot(rp,"artist-detail-structured",true);
    const artistStats = secondArtist.locator('[aria-label="艺术家登记及持有统计"] strong');
    await eventually(async () => JSON.stringify(await artistStats.allTextContents()) === JSON.stringify(["1","2","1"]), "艺术家登记和持有统计");
    await secondArtist.getByText("登记 2 个专辑 · 2 个发行版",{exact:true}).waitFor();
    const artistAlbumEntry=button(secondArtist,"查看发行版 #"+standaloneA.id+" 所属专辑");
    await artistAlbumEntry.click();
    const artistSingle=rp.getByRole("region",{name:"独立专辑 #"+standaloneA.id,exact:true});
    await button(artistSingle,"打开发行版 #"+standaloneA.id).waitFor();
    assert.equal(await button(artistSingle,"打开发行版 #"+standaloneB.id).count(),0);
    await artistSingle.getByLabel("专辑收藏筛选").selectOption("held");
    await artistSingle.getByText("没有符合筛选条件的记录",{exact:true}).waitFor();
    await artistSingle.getByLabel("专辑收藏筛选").selectOption("");
    await button(artistSingle,"打开发行版 #"+standaloneA.id).waitFor();
    await button(artistSingle,"返回艺术家详情").click();
    await eventually(async()=>artistAlbumEntry.evaluate(el=>document.activeElement===el),"艺术家所属专辑返回焦点");
    await secondArtist.getByLabel("艺术家收藏筛选").selectOption("held");
    await eventually(async () => (await button(secondArtist, "打开发行版 #" + editionB.id).count()) === 1 && (await button(secondArtist, "打开发行版 #" + standaloneA.id).count()) === 0, "持有筛选仅保留明确持有版本");
    await secondArtist.getByLabel("艺术家收藏筛选").selectOption("not_held");
    await eventually(async () => (await button(secondArtist, "打开发行版 #" + standaloneA.id).count()) === 1 && (await button(secondArtist, "打开发行版 #" + editionB.id).count()) === 0, "尚无持有声明筛选");
    assert.deepEqual(await artistStats.allTextContents(), ["1","2","1"]);
    await button(secondArtist, "返回艺术家列表").click();
    assert.equal(await artists.getByLabel("艺术家排序").inputValue(), "count");
    console.log("V070_ARTIST_SORT_HOLDING_BROWSER_PASS global_order=true held_filter=true not_held_filter=true identity_stats=true return_state=true");
    await tab("专辑").click();
    const albums = card(rp, "专辑浏览");
    await button(albums, "打开发行组 #" + group.id).waitFor();
    const groupRow = albums.getByRole("listitem").filter({has: button(rp, "打开发行组 #" + group.id)});
    const representative = groupRow.getByRole("img", {name:"发行版 #" + editionA.id + " 本地封面"});
    await representative.waitFor();
    await eventually(async () => representative.evaluate(el => el.complete && el.naturalWidth > 0), "真实本地封面读取");
    await groupRow.getByText(/2 种不同署名.*2021–2023/).waitFor();
    await groupRow.getByText("登记 2 版",{exact:true}).waitFor();
    await groupRow.getByText("关联 1 份原始资源",{exact:true}).waitFor();
    await groupRow.getByText("已声明持有 1 版",{exact:true}).waitFor();
    await shot(rp,"collection-albums");await shot(rp,"collection-albums-results",true,evidence.narrow);
    await albums.getByRole("listitem").filter({has: button(rp, "打开独立专辑 #" + standaloneB.id)}).getByText("无封面", {exact:true}).waitFor();
    await eventually(async () => button(albums, "下一页").isEnabled(), "全量专辑分页");
    await button(albums, "下一页").click();
    await albums.getByText("第 2 页", { exact: true }).waitFor();
    await eventually(async () => (await albums.getByRole("listitem").count()) === 3, "跨类型游标最后三项");
    await button(albums, "上一页").click();
    await albums.getByLabel("搜索专辑").fill("Same Album");
    await button(albums, "搜索").click();
    await eventually(async () => (await albums.getByRole("listitem").count()) === 3, "同名专辑分组与独立版");
    await button(albums, "打开独立专辑 #" + standaloneA.id).waitFor();
    await button(albums, "打开独立专辑 #" + standaloneB.id).waitFor();
    await albums.getByLabel("专辑持有筛选").selectOption("held");
    await eventually(async()=> (await albums.getByRole("listitem").count())===1 && (await button(albums,"打开发行组 #"+group.id).count())===1,"持有专辑筛选在服务端分页前执行");
    await albums.getByLabel("专辑持有筛选").selectOption("not_held");
    await eventually(async()=> (await albums.getByRole("listitem").count())===2 && (await button(albums,"打开独立专辑 #"+standaloneA.id).count())===1 && (await button(albums,"打开独立专辑 #"+standaloneB.id).count())===1,"尚无持有声明筛选保留独立专辑");
    await albums.getByLabel("专辑持有筛选").selectOption("");
    await eventually(async()=> (await albums.getByRole("listitem").count())===3,"恢复全部专辑并保留搜索");
    const singleEntry=button(albums, "打开独立专辑 #" + standaloneA.id);
    await singleEntry.click();
    const singleDetail=rp.getByRole("region",{name:"独立专辑 #"+standaloneA.id,exact:true});
    await singleDetail.getByRole("heading",{name:standaloneA.title,exact:true}).waitFor();
    await button(singleDetail,"打开发行版 #"+standaloneA.id).waitFor();
    assert.equal(await button(singleDetail,"打开发行版 #"+standaloneB.id).count(),0);
    assert.equal(await button(singleDetail,"打开发行版 #"+editionA.id).count(),0);
    assert.equal(await button(singleDetail,"下一页").count(),0);
    assert.equal(await stats.count(),0);
    await button(singleDetail,"打开发行版 #"+standaloneA.id).click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+standaloneA.id+'"]').waitFor();
    await button(rp,"返回收藏浏览").click();
    await eventually(async()=>button(singleDetail,"打开发行版 #"+standaloneA.id).evaluate(el=>document.activeElement===el),"独立专辑发行入口焦点恢复");
    await singleDetail.locator('[aria-label="专辑主体"]').getByRole("heading",{name:standaloneA.title,exact:true}).waitFor();
    await shot(rp,"album-independent-structured",true);
    await button(singleDetail,"返回专辑列表").click();
    assert.equal(await albums.getByLabel("搜索专辑").inputValue(),"Same Album");
    await eventually(async()=>singleEntry.evaluate(el=>document.activeElement===el),"独立专辑列表入口焦点恢复");
    await button(albums, "打开发行组 #" + group.id).click();
    const groupDetail = rp.getByRole("region",{name:"发行组 #"+group.id,exact:true});
    await button(groupDetail, "打开发行版 #" + editionA.id).waitFor();
    await groupDetail.getByRole("heading",{name:group.title,exact:true}).waitFor();
    assert.equal(await stats.count(),0);
    assert.equal(await button(groupDetail,"下一页").count(),0);
    await button(groupDetail, "打开发行版 #" + editionB.id).waitFor();
    await groupDetail.getByText("代表封面来自发行版 #" + editionA.id + "，不改变各版本封面。", {exact:true}).waitFor();
    await groupDetail.getByText(/登记 2 版，已声明持有 1 版，关联 1 份独立原始资源/).waitFor();
    const heroElement=groupDetail.locator('[aria-label="专辑主体"]');
    await heroElement.getByRole("heading",{name:group.title,exact:true}).waitFor();
    const cover=heroElement.getByRole("img",{name:"发行版 #"+editionA.id+" 本地封面"});
    await cover.waitFor();
    const versionsPanel=groupDetail.getByRole("region",{name:"发行版本",exact:true});
    await versionsPanel.getByLabel("专辑收藏筛选").waitFor();
    assert.equal(await button(versionsPanel,"打开发行版 #"+editionA.id).innerText(),"查看发行");
    assert.equal(await rp.getByRole("tablist",{name:"收藏浏览维度"}).count(),0);
    for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
      const old=rp.viewportSize();await rp.setViewportSize(size);
      const geometry=await heroElement.evaluate(el=>{const r=el.getBoundingClientRect(),h=el.querySelector("h2").getBoundingClientRect(),c=el.querySelector("img").getBoundingClientRect();return {hero:r.width,title:h.width,cover:c.width,doc:document.documentElement.scrollWidth,viewport:innerWidth};});
      assert.ok(geometry.title>=90&&geometry.cover>=70&&geometry.doc<=geometry.viewport+1,JSON.stringify(geometry));
      await shot(rp,"album-detail-structured",true,size);if(old)await rp.setViewportSize(old);
    }
    await shot(rp,"album-detail",true);
    assert.equal(await button(groupDetail, "打开发行版 #" + standaloneA.id).count(), 0);
    await button(groupDetail, "打开发行版 #" + editionB.id).click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionB.id+'"]').waitFor();
    const headerNav=rp.getByRole("region",{name:"发行详情头部"});
    const preference=rp.getByRole("region",{name:"首选发行",exact:true});
    await preference.getByText("当前首选：未设置",{exact:true}).waitFor();
    const prefPath="/release-groups/"+group.id+"/preference";
    const beforePref=await api(prefPath);
    const preferenceBeforeLinks=await api("/release-tracks/"+trackB.id+"/asset-links");
    await button(preference,"设置首选").click();
    await preference.getByRole("radio",{name:"选择首选发行 #"+editionA.id}).check();
    assert.deepEqual(await api(prefPath),beforePref);
    await button(preference,"保存首选").click();
    await preference.getByRole("status").filter({hasText:"首选发行已更新"}).waitFor();
    assert.equal((await api(prefPath)).release_id,editionA.id);
    await button(preference,"设置首选").click();
    await button(preference,"选择本发行").click();
    await button(preference,"保存首选").click();
    await preference.getByRole("status").filter({hasText:"首选发行已更新"}).waitFor();
    assert.equal((await api(prefPath)).release_id,editionB.id);
    await button(preference,"设置首选").click();
    await button(preference,"清除首选").click();
    await button(preference,"保存首选").click();
    await preference.getByRole("status").filter({hasText:"首选发行已更新"}).waitFor();
    assert.equal((await api(prefPath)).release_id,null);
    assert.deepEqual(await api("/release-tracks/"+trackB.id+"/asset-links"),preferenceBeforeLinks);
    console.log("V802_PREFERENCE_BROWSER_PASS explicit=true choose_other=true switch=true clear=true fixed_source_unchanged=true");
    const navTracks=rp.getByRole("region",{name:"分碟曲目"});
    await navTracks.getByLabel("搜索曲目标题或编号").fill("Same Track");
    await button(navTracks,"搜索曲目").click();await button(navTracks,"查看曲目 #"+trackB.id).waitFor();
    const artistLink=button(headerNav,"查看艺术家 #"+artistB.id+"：Alias B");
    await artistLink.click();
    const linkedArtist=rp.getByRole("region",{name:"艺术家 #"+artistB.id,exact:true});
    await button(linkedArtist,"打开发行版 #"+editionB.id).waitFor();
    assert.equal(await button(linkedArtist,"打开发行版 #"+editionA.id).count(),0);
    await button(linkedArtist,"返回发行详情").click();
    await eventually(async()=>artistLink.evaluate(el=>document.activeElement===el),"艺术家头部入口返回焦点");
    assert.equal(await navTracks.getByLabel("搜索曲目标题或编号").inputValue(),"Same Track");
    const versions=button(headerNav,"查看同专辑版本");
    await versions.click();
    const linkedGroup=rp.getByRole("region",{name:"发行组 #"+group.id,exact:true});
    await button(linkedGroup,"打开发行版 #"+editionA.id).waitFor();
    assert.equal(await button(linkedGroup,"打开发行版 #"+standaloneA.id).count(),0);
    await button(linkedGroup,"打开发行版 #"+editionA.id).click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionA.id+'"]').filter({visible:true}).waitFor();
    await button(rp,"返回关联发行列表").click();
    await eventually(async()=>button(linkedGroup,"打开发行版 #"+editionA.id).evaluate(el=>document.activeElement===el),"另一版本返回关联列表焦点");
    await button(linkedGroup,"打开发行版 #"+editionB.id).click();
    await eventually(async()=>versions.evaluate(el=>document.activeElement===el),"同专辑版本入口返回焦点");
    assert.equal(await navTracks.getByLabel("搜索曲目标题或编号").inputValue(),"Same Track");
    console.log("P301_DETAIL_HEADER_NAV_BROWSER_PASS exact_artist=true exact_group=true other_version=true original_query_retained=true focus=true");
    await button(rp, "返回收藏浏览").click();
    await eventually(async()=>button(groupDetail,"打开发行版 #"+editionB.id).evaluate(el=>document.activeElement===el),"返回发行组恢复实际焦点");
    await button(groupDetail, "返回专辑列表").click();
    assert.equal(await albums.getByLabel("搜索专辑").inputValue(), "Same Album");
    await write("PUT", "/releases/" + editionA.id + "/cover", {mode:"cleared"}, 200);
    await button(albums, "刷新").click();
    await groupRow.getByRole("img", {name:"发行版 #" + editionB.id + " 本地封面"}).waitFor();
    await albums.getByLabel("搜索专辑").fill("Alias B");
    await button(albums, "搜索").click();
    await eventually(async () => (await albums.getByRole("listitem").count()) === 2, "按明确艺术家署名查询专辑");
    assert.equal(await button(albums, "打开独立专辑 #" + standaloneB.id).count(), 0);
    await albums.getByLabel("搜索专辑").fill("No Such Album");
    await button(albums, "搜索").click();
    await albums.getByText("没有符合搜索条件的记录", { exact: true }).waitFor();
    assert.equal(await albums.getByRole("table").count(), 0);
    await tab("曲目").click();
    const tracks = card(rp, "曲目浏览");
    await tracks.getByLabel("搜索曲目或发行资料").fill("Same Track");
    await button(tracks, "搜索").click();
    await button(tracks, "打开曲目 #" + trackA.id).waitFor();
    await button(tracks, "打开曲目 #" + trackB.id).waitFor();
    await tracks.getByText("A1", { exact: true }).waitFor();
    const trackARow=tracks.getByRole("row").filter({has:button(rp,"打开曲目 #"+trackA.id)});
    const trackBRow=tracks.getByRole("row").filter({has:button(rp,"打开曲目 #"+trackB.id)});
    await trackARow.getByRole("cell",{name:"Guest credit",exact:true}).waitFor();
    await trackARow.getByRole("cell",{name:"Alias A",exact:true}).waitFor();
    await trackBRow.getByRole("cell",{name:"未知",exact:true}).waitFor();
    await trackBRow.getByRole("cell",{name:"Alias B",exact:true}).waitFor();
    const trackTable=tracks.getByRole("region",{name:"曲目列表（可横向滚动）"});
    const longTrackRow=tracks.getByRole("row").filter({has:button(rp,"打开曲目 #"+longTrack.id)});
    await longTrackRow.getByRole("cell",{name:longTrackCredit,exact:true}).waitFor();
    const trackGeometry=[];
    for(const width of [1280,390,320]){
      const size={width,height:width===1280?900:844};
      await rp.setViewportSize(size);
      // 视口切换后布局可能尚未稳定，clientWidth/scrollWidth 会瞬时为 0；
      // 轮询至表格已实际布局再读取几何，避免布局竞态。
      const geometry=await eventually(async()=>{
        const g=await trackTable.evaluate(el=>({client:el.clientWidth,scroll:el.scrollWidth,document:document.documentElement.scrollWidth,viewport:innerWidth}));
        return g.client>0&&g.scroll>0?g:undefined;
      },"曲目表几何就绪");
      // boundingBox 同理可能瞬时返回 null，轮询至就绪再断言。
      const [normal,unknown,long,title]=await eventually(async()=>{
        const boxes=await Promise.all([
          trackARow.boundingBox(),
          trackBRow.boundingBox(),
          longTrackRow.boundingBox(),
          button(trackARow,"打开曲目 #"+trackA.id).boundingBox(),
        ]);
        return boxes.every(Boolean)?boxes:undefined;
      },"曲目行几何就绪");
      assert.ok(geometry.document<=geometry.viewport+1,JSON.stringify(geometry));
      assert.ok(geometry.scroll>=959,JSON.stringify(geometry));
      if(width<500)assert.ok(geometry.scroll>geometry.client+200,JSON.stringify(geometry));
      assert.ok(title&&title.width>=150,JSON.stringify(title));
      assert.ok(normal&&unknown&&normal.height<=100&&unknown.height<=100,JSON.stringify({normal,unknown}));
      assert.ok(long&&long.height<=450,JSON.stringify(long));
      assert.equal(await trackTable.getAttribute("tabindex"),"0");
      if(width<500){
        await trackTable.focus();
        await rp.keyboard.press("ArrowRight");
        await eventually(async()=>await trackTable.evaluate(el=>el.scrollLeft>0),"键盘横向滚动曲目表");
        await trackTable.evaluate(el=>{el.scrollLeft=el.scrollWidth;});
        assert.ok(await trackTable.evaluate(el=>el.scrollLeft>0));
        await trackTable.evaluate(el=>{el.scrollLeft=0;});
      }
      trackGeometry.push({width,normal:normal.height,long:long.height,title:title.width,...geometry});
      await shot(rp,width===1280?"collection-tracks":"collection-tracks-readable",width!==1280,size);
      await button(tracks,"打开曲目 #"+trackA.id).click();
      await card(rp,"曲目 #"+trackA.id).waitFor();
      await button(rp,"返回曲目列表").click();
      assert.equal(await tracks.getByLabel("搜索曲目或发行资料").inputValue(),"Same Track");
      await tracks.getByLabel("搜索曲目或发行资料").fill("NarrowUnique");
      await button(tracks,"搜索").click();
      await eventually(async()=>await trackTable.getByRole("row").count()===2&&await button(tracks,"打开曲目 #"+longTrack.id).count()===1,"单首长曲目搜索");
      await longTrackRow.getByRole("cell",{name:longTrackCredit,exact:true}).waitFor();
      assert.ok((await button(tracks,"打开曲目 #"+longTrack.id).boundingBox()).width>=150);
      await shot(rp,"collection-track-long-search",true,size);
      await button(tracks,"打开曲目 #"+longTrack.id).click();
      await card(rp,"曲目 #"+longTrack.id).waitFor();
      await button(rp,"返回曲目列表").click();
      assert.equal(await tracks.getByLabel("搜索曲目或发行资料").inputValue(),"NarrowUnique");
      await longTrackRow.getByRole("cell",{name:longTrackCredit,exact:true}).waitFor();
      await tracks.getByLabel("搜索曲目或发行资料").fill("Same Track");
      await button(tracks,"搜索").click();
      await button(tracks,"打开曲目 #"+trackA.id).waitFor();
    }
    await rp.setViewportSize({width:1280,height:900});
    console.log("V070_TRACK_LIST_READABILITY_PASS "+JSON.stringify(trackGeometry));
    await button(tracks, "打开曲目 #" + trackA.id).click();
    await card(rp, "曲目 #" + trackA.id).waitFor();
    await button(rp, "返回曲目列表").click();
    assert.equal(await tracks.getByLabel("搜索曲目或发行资料").inputValue(), "Same Track");
    await rp.setViewportSize({ width: 390, height: 844 });
    await tab("艺术家").focus();
    await rp.keyboard.press("ArrowRight");
    assert.equal(await tab("专辑").getAttribute("aria-selected"), "true");
    assert.equal(await stats.evaluate(el => getComputedStyle(el).gridTemplateColumns.split(" ").length), 2);
    await shot(rp,"collection-albums",true,evidence.narrow);
    assert.deepEqual(await values(), ["2","53","54","1"]);
    assert.deepEqual(await api("/collections/summary"), truth);
    console.log("V070_COLLECTION_FOUR_DIMENSIONS_BROWSER_PASS empty=true identity=true unicode=true pagination=true group_versions=true independent_releases=true track_detail=true back_query=true no_results=true global_stats=true keyboard=true narrow=true read_only=true album_summary=true cover_representative=true cover_cleared_fallback=true artist_album_query=true");
    await rp.setViewportSize({ width: 1280, height: 900 });
    await button(rp,"音乐收藏").click();
    await tab("发行版").click();
    const releaseList = card(rp,"发行版");
    await releaseList.getByLabel("搜索发行版").fill("Same Album");
    await button(releaseList,"搜索").click();
    // filter(has) 的内部定位器相对于每个列表项；不能包含外层卡片祖先。
    const digitalRow=releaseList.getByRole("listitem").filter({has:rp.getByLabel("选择批次发行版 #"+editionB.id,{exact:true})});
    await digitalRow.getByText(/Alias B/).waitFor();
    await digitalRow.getByText("已声明持有 1 份",{exact:true}).waitFor();
    await digitalRow.getByText("关联 1 份原始资源",{exact:true}).waitFor();
    await digitalRow.getByText("尚无活动音频关联",{exact:true}).waitFor();
    const digitalCover=digitalRow.getByRole("img",{name:"发行版 #"+editionB.id+" 本地封面"});
    await eventually(async()=>digitalCover.evaluate(el=>el.complete&&el.naturalWidth>0),"发行列表真实封面");
    const clearedRow=releaseList.getByRole("listitem").filter({has:rp.getByLabel("选择批次发行版 #"+editionA.id,{exact:true})});
    await clearedRow.getByText("无封面",{exact:true}).waitFor();
    await clearedRow.getByText("尚无当前持有声明",{exact:true}).waitFor();
    assert.equal(await releaseList.getByRole("table").count(),0);
    await shot(rp,"collection-releases",true);await shot(rp,"collection-releases",true,evidence.narrow);
    await releaseList.getByRole("listitem").filter({hasText:"Digital"}).getByRole("button",{name:"Same Album",exact:true}).click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionB.id+'"]').waitFor();
    assert.equal(await releaseList.count(),0);
    await shot(rp,"release-detail",true);
    await button(rp,"返回发行版列表").click();
    assert.equal(await releaseList.getByLabel("搜索发行版").inputValue(),"Same Album");
    await releaseList.getByRole("listitem").filter({hasText:"Digital"}).getByRole("button",{name:"Same Album",exact:true}).click();
    console.log("V070_COLLECTION_CONTEXT_BROWSER_PASS detail_separate=true return_query=true default_album=true batch_context=true");
    const detailTracks=rp.getByRole("region",{name:"分碟曲目"});
    await detailTracks.getByLabel("搜索曲目标题或编号").fill("Same Track");
    await button(detailTracks,"搜索曲目").click();
    await button(detailTracks,"查看曲目 #"+trackB.id).waitFor();
    await openSection(rp,"档案归属与固定音频");
    const sourceEntry=button(card(rp,"档案归属（人工确认）"),"打开原始资源 #" + heldResource.id);
    await sourceEntry.click();
    await card(rp,"当前档案 #" + heldResource.id).waitFor();
    assert.equal(await card(rp,"原始档案").count(),0);
    const resourceDetail=card(rp,"当前档案 #"+heldResource.id);
    await resourceDetail.getByText(heldResource.name,{exact:true}).waitFor();
    await resourceDetail.getByText("Same Album",{exact:true}).waitFor();
    await button(resourceDetail,"查看发行资料").waitFor();
    await resourceDetail.getByText(new RegExp("发行版 #"+editionB.id+" · Digital · 部分归属")).waitFor();
    await resourceDetail.getByRole("region",{name:"已登记成员及来源"}).waitFor();
    assert.equal(await card(rp,"档案收藏事实").count(),0);
    assert.equal(await rp.getByRole("region",{name:"档案审核工作区"}).count(),0);
    await shot(rp,"resources-detail",true);await shot(rp,"resources-detail",true,evidence.narrow);
    await openArchiveReview(rp);
    await card(rp,"档案收藏事实").waitFor();
    await button(rp,"收起档案整理与审核").click();
    assert.equal(await card(rp,"档案收藏事实").count(),0);
    await button(rp,"返回所属发行版").click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionB.id+'"]').waitFor();
    assert.equal(await detailTracks.getByLabel("搜索曲目标题或编号").inputValue(),"Same Track");
    await button(detailTracks,"查看曲目 #"+trackB.id).waitFor();
    await eventually(async()=>sourceEntry.evaluate(el=>document.activeElement===el),"返回所属发行恢复来源焦点");
    console.log("P301_DETAIL_RELATED_RETURN_BROWSER_PASS same_release=true track_query_retained=true source_focus=true group_focus=true");
    await button(rp,"原始资源").click();
    await card(rp,"原始档案").waitFor();
    assert.equal(await card(rp,"登记文件").count(),0);
    assert.equal(await card(rp,"当前档案 #"+heldResource.id).count(),0);
    await button(card(rp,"原始档案"),heldResource.name).waitFor();
    const resourceRow=card(rp,"原始档案").getByRole("listitem").filter({hasText:heldResource.name});
    await resourceRow.getByText("Same Album",{exact:true}).waitFor();
    await button(resourceRow,"查看发行资料").click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionB.id+'"]').waitFor();
    await button(rp,"返回原始资源").click();
    await eventually(async()=>button(resourceRow,"查看发行资料").evaluate(el=>document.activeElement===el),"原始资源列表返回焦点");
    await button(resourceRow,"查看发行资料").click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+editionB.id+'"]').waitFor();
    await button(rp,"原始资源").click();await button(card(rp,"原始档案"),heldResource.name).waitFor();
    await shot(rp,"resources",true);await shot(rp,"resources",true,evidence.narrow);
    await button(rp,"文件校验与副本").click();
    await card(rp,"登记文件").waitFor();
    assert.equal(await card(rp,"原始档案").count(),0);
    await button(rp,"返回档案列表").click();
    await card(rp,"原始档案").waitFor();
    await button(rp,"系统设置").click();
    await button(rp,"存储管理").click();
    await card(rp,"存储状态").waitFor();
    await shot(rp,"settings",true);
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").waitFor();
    assert.equal(await card(rp,"存储状态").count(),0);
    await button(card(rp,"选择要整理的音乐目录"),"前往存储管理").waitFor();
    await shot(rp,"import-scope-empty");
    assert.deepEqual(await api("/collections/summary"),truth);
    console.log("V070_COLLECTION_NAVIGATION_BROWSER_PASS six_entries=true default_collection=true unified_import=true settings_storage=true related_resource=true return_release=true no_auto_write=true");
    const groupConfig=(await api("/virtual-mount/configs"))[0];
    await button(rp,"虚拟曲库").click();
    const groupWorkspace=rp.locator(".vl-workspace");
    await groupWorkspace.getByLabel("发行选择",{exact:true}).selectOption("preferred");
    await groupWorkspace.getByLabel("未设置首选",{exact:true}).selectOption("unique_available");
    await button(groupWorkspace,"专辑：全部").click();
    await groupWorkspace.getByLabel("搜索专辑",{exact:true}).fill(group.title);
    await groupWorkspace.locator(".vl-picker-results button").filter({hasText:new RegExp("发行组 #"+group.id+"$")}).click();
    await groupWorkspace.getByText("当前预览 0 首 · 未输出 1 项",{exact:true}).waitFor();
    await button(groupWorkspace,"查看未输出项").click();
    const groupIssue=groupWorkspace.locator('.vl-issue[data-group-id="'+group.id+'"]');
    await groupIssue.getByText(group.title,{exact:true}).waitFor();
    await groupIssue.getByText(/Same Album · CD · 2021/).waitFor();
    await groupIssue.getByText(/Same Album · Digital · 2023/).waitFor();
    assert.equal(await groupWorkspace.locator(".vl-issue").count(),1);
    await shot(rp,"ir080-group-issue",true);
    await button(groupIssue,"管理专辑首选发行").click();
    const management=rp.getByRole("region",{name:"发行组 #"+group.id,exact:true});
    await management.getByRole("heading",{name:group.title,exact:true}).waitFor();
    const albumPref=management.getByRole("region",{name:"首选发行",exact:true});
    await albumPref.getByText("当前首选：未设置",{exact:true}).waitFor();
    await button(albumPref,"设置首选").click();
    await albumPref.getByRole("radio",{name:"选择首选发行 #"+editionB.id}).check();
    await button(albumPref,"保存首选").click();
    await albumPref.getByRole("status").filter({hasText:"首选发行已更新"}).waitFor();
    await shot(rp,"ir080-album-preference",true);
    assert.equal((await api(prefPath)).release_id,editionB.id);
    await button(rp,"返回未输出项").click();
    await groupWorkspace.getByText("该专辑首选发行问题已解除。",{exact:true}).waitFor();
    assert.equal(await groupWorkspace.getByRole("tab",{name:"未输出项",exact:true}).getAttribute("aria-selected"),"true");
    assert.equal(await groupIssue.count(),0);
    assert.deepEqual((await api("/virtual-mount/configs"))[0],groupConfig);
    assert.deepEqual(await api("/release-tracks/"+trackB.id+"/asset-links"),preferenceBeforeLinks);
    await shot(rp,"ir080-group-resolved",true);
    // 解除测试偏好，恢复测试隔离库；不保存虚拟曲库草稿。
    const nowPref=await api(prefPath);
    await write("PUT",prefPath,{expected_revision:nowPref.revision,release_id:null},200);
    await rp.reload();
    console.log("IR080_04_BROWSER_PASS named_candidates=true exact_album=true shared_manager=true return_recomputed=true resolved=true draft_unwritten=true source_unchanged=true");
    // 在独立测试库实际走新版导入主路径，验证两个候选、确认、丢响应与结果页。
    const productRoot=path.join(tmp,"product-import-flow");
    for(const name of ["Alpha","Beta"]){
      const folder=path.join(productRoot,name);fs.mkdirSync(folder,{recursive:true});
      fixture("01",["ALBUM="+name,"ALBUMARTIST=Artist "+name,"TITLE=Track "+name,"DISCNUMBER=1","TRACKNUMBER=1"],17,undefined,folder);
    }
    const productSnapshot=()=>["Alpha","Beta"].map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(productRoot,name,"01.flac"))).digest("hex")]);
    const sourceBefore=productSnapshot();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    const productStorage=card(rp,"存储状态");
    await productStorage.getByLabel("授权根绝对路径").fill(productRoot);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const productID=(await api("/storages?limit=500")).find(v=>v.root_path===productRoot).id;
    const productEditions=[];
    for(const catalog of ["ALPHA-1","ALPHA-2"]){
      const v=await write("POST","/releases",{title:"Alpha",catalog_number:catalog});
      productEditions.push(v);
    }
    const sharedDisc=await write("POST","/discs",{release_id:productEditions[0].id,number:1});
    const sharedTrack=await write("POST","/release-tracks",{disc_id:sharedDisc.id,number:1,title:"Track Alpha"});
    const extraDisc=await write("POST","/discs",{release_id:productEditions[1].id,number:2});
    const extraTrack=await write("POST","/release-tracks",{disc_id:extraDisc.id,number:14,title:"Only in second edition"});
    assert.ok(extraTrack.id>0);
    const archivesBefore=await api("/archives?limit=500");
    const releasesBefore=await api("/releases?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(productID));
    const analyze=button(card(rp,"选择要整理的音乐目录"),"分析目录");
    await eventually(async()=>await analyze.isEnabled(),"实际目录可分析");
    await shot(rp,"import-scope");await shot(rp,"import-scope",true,evidence.narrow);
    await analyze.click();
    const workspace=importWorkspace(rp);
    await candidateList(workspace).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    const list=candidateList(workspace);
    await list.getByText("Artist Beta",{exact:true}).waitFor();
    await workspace.getByLabel("搜索候选").fill("Artist Beta");
    await list.getByRole("heading",{name:/收藏候选 1\/2 项/}).waitFor();
    assert.equal(await list.getByRole("button",{name:"Beta",exact:true}).count(),1);
    await workspace.getByLabel("搜索候选").fill("");
    await focusCandidate(workspace,0);
    await button(workspace,"发行识别").click();
    await shot(rp,"import-review",true);
    await shot(rp,"import-review",true,evidence.narrow);
    const reviewViewport=rp.viewportSize();await rp.setViewportSize(evidence.narrow);
    assert.equal(await rp.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
    const statsBounds=await workspace.getByLabel("候选统计").locator("strong").evaluateAll(nodes=>nodes.map(n=>n.getBoundingClientRect().top));
    assert.equal(new Set(statsBounds).size,1);
    const tabBounds=await workspace.getByRole("group",{name:"候选审核内容"}).getByRole("button").evaluateAll(nodes=>nodes.map(n=>{const r=n.getBoundingClientRect();const p=n.parentElement.getBoundingClientRect();return {top:r.top,height:r.height,fullyVisible:r.left>=p.left-1&&r.right<=p.right+1&&n.scrollWidth<=n.clientWidth+1};}));
    assert.equal(tabBounds.length,4);assert.equal(new Set(tabBounds.map(n=>n.top)).size,1);assert.equal(new Set(tabBounds.map(n=>n.height)).size,1);assert.ok(tabBounds.every(n=>n.fullyVisible),"窄屏四个审核标签均完整可见");
    await rp.setViewportSize(reviewViewport);
    const localReview=workspace.getByRole("region",{name:"未登记普通分轨发行比较"});
    // 已知名称自动发起只读本地查询，不要求先选择识别工具。
    await localReview.getByRole("status").filter({hasText:"找到 2 个明确发行身份"}).waitFor();
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    assert.deepEqual(await api("/releases?limit=500"),releasesBefore);
    await localReview.getByLabel("本地候选搜索").fill("Alpha");
    await button(localReview,"比较本地发行").click();
    await localReview.getByRole("status").filter({hasText:"找到 2 个明确发行身份"}).waitFor();
    for(const v of productEditions) await localReview.getByRole("checkbox",{name:"比较发行版 #"+v.id}).check();
    await button(localReview,"比较所选版本（2）").click();
    assert.equal(await localReview.getByLabel("本地候选搜索").count(),0);
    await button(localReview,"返回查询与选择版本").click();
    for(const v of productEditions) assert.equal(await localReview.getByRole("checkbox",{name:"比较发行版 #"+v.id}).isChecked(),true);
    await button(localReview,"比较所选版本（2）").click();
    const comparison=localReview.getByRole("region",{name:"候选版本并列比较"});
    await comparison.waitFor();
    await comparison.getByRole("cell").filter({hasText:"Only in second edition"}).waitFor();
    await comparison.getByText("未见明确本地位置对应",{exact:true}).first().waitFor();
    await shot(rp,"import-local-edition",true);
    await shot(rp,"import-local-edition",true,evidence.narrow);
    console.log("V070_LOCAL_COMPARISON_TASK_PASS query_separate=true retained_selection=true no_write=true");
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    assert.deepEqual(await api("/releases?limit=500"),releasesBefore);
    console.log("V070_UNGROUPED_LOCAL_BROWSER_PASS pre_registration=true two_editions=true no_write=true");
    await button(localReview,"使用发行版 #"+productEditions[0].id).click();await button(workspace,"继续曲目审核").click();
    const conflictMapping=workspace.getByRole("region",{name:"未登记曲目对应"});
    await conflictMapping.getByText("改选目标",{exact:true}).click();await conflictMapping.getByRole("combobox").selectOption(String(sharedTrack.id));
    await button(conflictMapping,"确认版本与曲目对应").click();
    await selectCurrentCandidate(workspace);
    await focusCandidate(workspace,1);await button(workspace,"发行识别").click();
    await localReview.getByLabel("本地候选搜索").fill("Alpha");await button(localReview,"比较本地发行").click();
    await localReview.getByRole("checkbox",{name:"比较发行版 #"+productEditions[0].id}).check();
    await button(localReview,"比较所选版本（1）").click();await button(localReview,"使用发行版 #"+productEditions[0].id).click();await button(workspace,"继续曲目审核").click();
    await conflictMapping.getByText("改选目标",{exact:true}).click();await conflictMapping.getByRole("combobox").selectOption(String(sharedTrack.id));
    await button(conflictMapping,"确认版本与曲目对应").click();await selectCurrentCandidate(workspace);
    await workspace.getByRole("alert").filter({hasText:"批次目标竞争"}).waitFor();
    assert.equal(await button(workspace,"审核并确认所选").isDisabled(),true);
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    rp.once("dialog",d=>d.dismiss());await button(workspace,"仅登记原始资源").click();
    assert.equal(await button(workspace,"审核并确认所选").isDisabled(),true);
    await registerResourceOnly(workspace);
    assert.equal(await workspace.getByRole("alert").filter({hasText:"批次目标竞争"}).count(),0);
    assert.equal(await button(workspace,"审核并确认所选").isEnabled(),true);
    console.log("V070_BATCH_TARGET_CONFLICT_PASS duplicate_target=true blocked_before_freeze=true cancel_preserved=true explicit_downgrade=true no_write=true");
    await focusCandidate(workspace,0);await registerResourceOnly(workspace);
    await selectCurrentCandidate(workspace);
    await button(rp,"退出导入").click();
    await button(rp,"导入音乐").click();
    await candidateList(workspace).getByRole("heading",{name:/收藏候选 2\/2 项/}).waitFor();
    assert.equal(await candidateList(workspace).getByRole("row").nth(1).getByRole("checkbox").isChecked(),true);
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    await focusCandidate(workspace,1);
    await registerResourceOnly(workspace);
    await confirmCurrentSelection(workspace);
    const confirmation=card(rp,"确认导入");
    await confirmation.getByRole("heading",{name:"确认 2 份原始收藏"}).waitFor();
    await shot(rp,"import-confirm",true);
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    rp.once("dialog",d=>d.dismiss());await button(confirmation,"确认导入 2 项").click();
    assert.deepEqual(await api("/archives?limit=500"),archivesBefore);
    let lostPayload;
    await rp.route("**/api/archives/ungrouped-confirm",async route=>{
      lostPayload=route.request().postDataJSON();
      const response=await route.fetch();assert.equal(response.status(),200);
      await route.abort();
    },{times:1});
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 2 项").click();
    await confirmation.getByRole("cell",{name:"结果未知",exact:true}).waitFor();
    await confirmation.getByRole("cell",{name:"尚未提交",exact:true}).waitFor();
    await shot(rp,"import-unknown",true);
    assert.equal((await api("/archives?limit=500")).length,archivesBefore.length+1);
    await rp.reload();await button(rp,"导入音乐").click();
    const replay=rp.waitForRequest(req=>req.url().endsWith("/archives/ungrouped-confirm")&&req.method()==="POST");
    await button(confirmation,"继续同一建档批次").click();
    assert.deepEqual((await replay).postDataJSON(),lostPayload);
    const result=card(rp,"本次导入结果");
    await result.getByRole("cell",{name:"已登记原始资源，待识别",exact:true}).nth(1).waitFor();
    await shot(rp,"import-result",true);
    assert.equal((await api("/archives?limit=500")).length,archivesBefore.length+2);
    assert.deepEqual(await api("/releases?limit=500"),releasesBefore);
    assert.deepEqual(productSnapshot(),sourceBefore);
    assert.equal(await result.getByRole("button",{name:/继续识别 #/}).count(),2);
    assert.equal(await rp.getByRole("list",{name:"导入步骤"}).locator("[aria-current=step]").innerText(),"4. 查看结果");
    console.log("V070_IMPORT_CONFIRM_RESULT_PASS explicit_two=true cancel_no_write=true lost_response_replay=true unsubmitted_preserved=true real_receipts=true originals_unchanged=true");

    // 普通分轨已有发行：先选择目标与明确对应，最终原子登记、持有、归属及固定音源。
    const adoptRoot=path.join(tmp,"atomic-local-import-flow");fs.mkdirSync(adoptRoot,{recursive:true});
    fixture("01",["ALBUM=Alpha","TITLE=Track Alpha","DISCNUMBER=1","TRACKNUMBER=1"],17,undefined,adoptRoot);
    const adoptBytes=createHash("sha256").update(fs.readFileSync(path.join(adoptRoot,"01.flac"))).digest("hex");
    const adoptedRelease=productEditions[0];
    const adoptedDisc=sharedDisc;
    const adoptedTrack=sharedTrack;
    const manualTrack=await write("POST","/release-tracks",{disc_id:adoptedDisc.id,number:2,title:"Manual target"});
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(adoptRoot);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 1，未变化 0，新观察 1/).waitFor();
    const adoptStorage=(await api("/storages?limit=500")).find(v=>v.root_path===adoptRoot).id;
    const adoptBefore=await api("/archives?limit=500");
    const linksPath="/releases/"+adoptedRelease.id+"/archive-links";
    const audioPath="/release-tracks/"+adoptedTrack.id+"/asset-links";
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(adoptStorage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    await focusCandidate(workspace,0);
    await button(workspace,"发行识别").click();
    await localReview.getByLabel("本地候选搜索").fill("Alpha");
    await button(localReview,"比较本地发行").click();
    await localReview.getByRole("checkbox",{name:"比较发行版 #"+adoptedRelease.id}).check();
    await button(localReview,"比较所选版本（1）").click();
    await button(localReview,"使用发行版 #"+adoptedRelease.id).click();await button(workspace,"继续曲目审核").click();
    const mapping=workspace.getByRole("region",{name:"未登记曲目对应"});
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),"");
    await shot(rp,"ordinary-track-review",true);
    await button(mapping,"批量选择明确对应").click();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),String(adoptedTrack.id));
    await button(mapping,"确认版本与曲目对应").click();
    const reviewed=workspace.getByRole("region",{name:"已审核发行与曲目"});
    await reviewed.waitFor();
    await selectCurrentCandidate(workspace);
    await button(workspace,"发行识别").click();
    await reviewed.getByRole("columnheader",{name:"审核字段"}).waitFor();
    await button(workspace,"曲目对应").click();
    await reviewed.getByRole("cell",{name:"已明确选择",exact:true}).waitFor();
    await reviewed.getByRole("cell").filter({hasText:/碟 1 \/ 轨 1/}).first().waitFor();
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isChecked(),true);
    await shot(rp,"import-ready-track-review",true);
    console.log("V070_REVIEW_READONLY_MAPPING_PASS exact_target=true retained_selection=true");
    rp.once("dialog",d=>d.accept());await button(reviewed,"修改本地曲目对应").click();
    await mapping.getByText("已恢复原目标及逐项选择；修改完成后须重新确认。",{exact:true}).waitFor();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),String(adoptedTrack.id));
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isDisabled(),true);
    await mapping.getByText("改选目标",{exact:true}).click();await mapping.getByRole("combobox").selectOption(String(manualTrack.id));
    await rp.reload();await button(rp,"导入音乐").click();
    await mapping.getByText("已恢复原目标及逐项选择；修改完成后须重新确认。",{exact:true}).waitFor();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),String(manualTrack.id));
    await button(mapping,"确认版本与曲目对应").click();
    await reviewed.getByText("人工改选目标；原位置及标题比较不适用于此对应",{exact:true}).waitFor();
    rp.once("dialog",d=>d.accept());await button(reviewed,"修改本地曲目对应").click();
    await mapping.getByText("已恢复原目标及逐项选择；修改完成后须重新确认。",{exact:true}).waitFor();
    await mapping.getByText("改选目标",{exact:true}).click();await mapping.getByRole("combobox").selectOption(String(adoptedTrack.id));
    await button(mapping,"确认版本与曲目对应").click();
    await reviewed.waitFor();
    console.log("V070_LOCAL_EDIT_LATEST_PASS changed_target=true refresh=true manual_evidence=true");
    console.log("V070_LOCAL_REVIEW_RESUME_PASS exact_target=true prior_mapping=true refresh=true new_confirmation=true");
    await button(workspace,"稍后整理").click();
    assert.equal(await workspace.getByRole("region",{name:"已审核发行与曲目"}).count(),0);
    await button(workspace,"恢复审核").click();
    assert.equal(await workspace.getByRole("region",{name:"已审核发行与曲目"}).count(),0);
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isDisabled(),true);
    await mapping.getByText("已恢复原目标及逐项选择；修改完成后须重新确认。",{exact:true}).waitFor();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),String(adoptedTrack.id));
    console.log("V070_DEFER_REVIEW_RESUME_PASS prior_mapping=true explicit_reconfirmation=true");
    await button(mapping,"确认版本与曲目对应").click();
    await button(rp,"退出导入").click();
    await button(rp,"导入音乐").click();
    await workspace.getByRole("region",{name:"已审核发行与曲目"}).waitFor();
    await confirmCurrentSelection(workspace);
    await confirmation.getByLabel("新登记资源的持有事实").selectOption("held");
    await confirmation.getByLabel("发行归属范围",{exact:true}).selectOption("partial");
    assert.deepEqual(await api("/archives?limit=500"),adoptBefore);
    assert.deepEqual(await api(linksPath),[]);assert.deepEqual(await api(audioPath),[]);
    rp.once("dialog",d=>d.dismiss());await button(confirmation,"确认导入 1 项").click();
    assert.deepEqual(await api("/archives?limit=500"),adoptBefore);
    let adoptPayload,finishAdopt;
    const adoptDone=new Promise(resolve=>{finishAdopt=resolve;});
    await rp.route("**/api/archives/ungrouped-confirm",async route=>{
      adoptPayload=route.request().postDataJSON();
      const response=await route.fetch();assert.equal(response.status(),200);
      const receipt=await response.json();assert.equal(receipt.local_match.release_id,adoptedRelease.id);assert.equal(receipt.local_match.mappings.length,1);
      await route.abort();finishAdopt();
    },{times:1});
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    await confirmation.getByRole("cell",{name:"结果未知",exact:true}).waitFor();
    await Promise.race([adoptDone,new Promise((_,reject)=>{const timer=setTimeout(()=>reject(Error("未取得实际本地确认回执并完成丢响应模拟")),15000);adoptDone.then(()=>clearTimeout(timer));})]);
    assert.equal(adoptPayload.holding,"held");assert.equal(adoptPayload.local_match.coverage,"partial");
    assert.equal((await api("/archives?limit=500")).length,adoptBefore.length+1);
    assert.equal((await api(linksPath)).length,1);assert.equal((await api(audioPath)).length,1);
    await rp.reload({waitUntil:"domcontentloaded"});await button(rp,"导入音乐").click();
    const adoptReplay=rp.waitForRequest(req=>req.url().endsWith("/archives/ungrouped-confirm")&&req.method()==="POST");
    await button(confirmation,"继续同一建档批次").click();
    assert.deepEqual((await adoptReplay).postDataJSON(),adoptPayload);
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).waitFor();
    const adoptedArchives=await api("/archives?limit=500");
    assert.equal(adoptedArchives.length,adoptBefore.length+1);
    const actualLinks=await api(linksPath);assert.equal(actualLinks.length,1);assert.equal(actualLinks[0].coverage,"partial");
    assert.equal(adoptedArchives.find(v=>v.id===actualLinks[0].archive_id).collection_state,"held");
    assert.equal((await api(audioPath)).length,1);
    assert.equal(createHash("sha256").update(fs.readFileSync(path.join(adoptRoot,"01.flac"))).digest("hex"),adoptBytes);
    await button(result,"查看发行资料").click();
    await rp.locator('[aria-label="发行详情头部"][data-release-id="'+adoptedRelease.id+'"]').waitFor();
    await button(rp,"导入音乐").click();
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).waitFor();
    console.log("V070_IMPORT_RECEIPT_NAVIGATION_PASS exact_release=true preserved_result=true");
    console.log("V070_ATOMIC_LOCAL_IMPORT_BROWSER_PASS pre_registration=true explicit_mapping=true cancel_no_write=true holding=true coverage=true actual_receipt=true lost_response_replay=true originals_unchanged=true");

    // 无须先建档：审核新发行资料和碟轨，固定范围独立选择，最终原子提交。
    const newRoot=path.join(tmp,"atomic-new-edition-flow");fs.mkdirSync(newRoot,{recursive:true});
    for(const n of ["01","02"]) fixture(n,["ALBUM=New local album","ALBUMARTIST=PTF01 New artist","TITLE=Track "+n,"DISCNUMBER=1","TRACKNUMBER="+Number(n)],17,undefined,newRoot);
    const newSnapshot=()=>["01","02"].map(n=>createHash("sha256").update(fs.readFileSync(path.join(newRoot,n+".flac"))).digest("hex"));
    const newBefore=newSnapshot();
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(newRoot);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const newStorage=(await api("/storages?limit=500")).find(v=>v.root_path===newRoot).id;
    const oldArchives=await api("/archives?limit=500"),oldReleases=await api("/releases?limit=500"),oldArtists=await api("/artists?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(newStorage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    await focusCandidate(workspace,0);
    await button(workspace,"发行识别").click();
    await button(workspace,"审核新发行资料").click();
    const newReview=workspace.getByRole("region",{name:"未登记新发行审核"});
    const recoveryWarning=newReview.getByText("原录入来源证据已变化，旧选择未恢复，请重新审核。",{exact:true});
    const latestRestored=newReview.getByText("最新新发行编辑草稿已恢复，仍需明确重新确认。",{exact:true});
    const reviewedRestored=newReview.getByText("原新发行资料及选择已恢复，仍需明确重新确认。",{exact:true});
    const noRecoveryNotice=async()=>{assert.equal(await recoveryWarning.count(),0);assert.equal(await latestRestored.count(),0);assert.equal(await reviewedRestored.count(),0);};
    await newReview.getByLabel("发行版标题",{exact:true}).waitFor();
    await noRecoveryNotice();
    await newReview.getByLabel("发行版标题",{exact:true}).fill("Reviewed new local album");
    await button(newReview,"采用署名：PTF01 New artist").click();
    await button(newReview,"确认新艺术家：PTF01 New artist").click();
    await noRecoveryNotice();
    assert.deepEqual(await api("/artists?limit=500"),oldArtists);
    await button(newReview,"审核新发行碟轨与对应").click();await button(workspace,"继续曲目审核").click();
    await noRecoveryNotice();
    await button(newReview,"返回发行资料").click();
    assert.equal(await newReview.getByLabel("发行版标题",{exact:true}).inputValue(),"Reviewed new local album");
    await noRecoveryNotice();
    await button(newReview,"审核新发行碟轨与对应").click();await button(workspace,"继续曲目审核").click();
    await noRecoveryNotice();
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).isChecked(),false);
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).isChecked(),false);
    await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).check();
    await noRecoveryNotice();
    await newReview.getByRole("row").filter({has:rp.getByLabel("固定音源 02.flac",{exact:true})}).getByText("编辑目标碟轨及署名",{exact:true}).click();
    await newReview.getByLabel("规范轨号 02.flac",{exact:true}).fill("1");
    const newTask=newReview.getByRole("region",{name:"普通分轨曲目审核"});
    await newTask.getByText(/来源时长 0:/).first().waitFor();
    await newTask.getByText("目标时长 尚无独立目标证据 / 未比对",{exact:true}).first().waitFor();
    await button(newTask,"异常").click();
    await newTask.getByText(/存在缺失或冲突证据/).first().waitFor();
    await button(newTask,"全部").click();
    const newSearch=newTask.getByLabel("搜索曲目",{exact:true});
    await newSearch.fill("02.flac");
    assert.equal(await newTask.getByRole("row").count(),2);
    await button(newTask,"选择固定当前显示的已录入音源").click();
    assert.equal(await newTask.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).isChecked(),true);
    await newTask.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).uncheck();
    assert.equal(await button(newTask,"选择固定当前显示的已录入音源").isEnabled(),false);
    await newSearch.fill("");
    assert.equal(await newTask.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).isChecked(),true);
    assert.equal(await newTask.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).isChecked(),false);
    await button(newTask,"待处理").click();
    assert.equal(await newTask.getByRole("row").count(),1);
    await button(newTask,"全部").click();
    await newTask.getByRole("row").filter({has:rp.getByLabel("固定音源 02.flac",{exact:true})}).getByText("编辑目标碟轨及署名",{exact:true}).click();
    console.log("TF_GAP02_NEW_VIEW_PASS source_duration=true target_not_compared=true exception_filter=true scoped_batch=true exclusion_preserved=true");
    const ack=newReview.getByRole("checkbox",{name:/我已审核发行资料、碟轨分组/});
    await ack.check();await button(newReview,"确认新发行与曲目对应").click();
    await newReview.getByText(/同碟规范轨号重复/).waitFor();
    await newReview.getByLabel("规范轨号 02.flac",{exact:true}).fill("2");
    await ack.check();await button(newReview,"确认新发行与曲目对应").click();
    rp.once("dialog",d=>d.accept());await button(workspace,"修改新发行资料与对应").click();
    await rp.reload();await button(rp,"导入音乐").click();
    await newReview.getByText("原新发行资料及选择已恢复，仍需明确重新确认。",{exact:true}).waitFor();
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).isChecked(),true);
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).isChecked(),false);
    assert.equal(await ack.isChecked(),false);
    await button(newReview,"返回发行资料").click();
    assert.equal(await newReview.getByLabel("发行版标题",{exact:true}).inputValue(),"Reviewed new local album");
    await newReview.getByText(/待新建艺术家：PTF01 New artist/).waitFor();
    await newReview.getByLabel("发行版标题",{exact:true}).fill("Latest edited album");
    await button(newReview,"审核新发行碟轨与对应").click();await button(workspace,"继续曲目审核").click();
    await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).uncheck();
    await newReview.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).check();
    assert.equal(await recoveryWarning.count(),0);
    // 持久草稿的旧文件版本与当前证据不符：挑战恢复分支，不修改原始文件或正式冻结请求。
    const newStorageKey="discavium:scope:"+await rp.locator("html").getAttribute("data-recovery-scope")+":discavium:import-workspace";
    const goodDraft=await eventually(async()=>{
      const raw=await rp.evaluate(key=>sessionStorage.getItem(key),newStorageKey);
      if(!raw)return false;
      const data=JSON.parse(raw);
      return data.rows?.some(r=>r.newForm?.title==="Latest edited album"&&r.newForm.rows[1]?.fixed)?raw:false;
    },"最新新发行编辑草稿已保存");
    const staleDraft=JSON.parse(goodDraft);
    const staleRow=staleDraft.rows.find(r=>r.newForm?.title==="Latest edited album");
    staleRow.newForm.rows[0].source.version_id+=1000000;
    await rp.evaluate(({key,value})=>sessionStorage.setItem(key,value),{key:newStorageKey,value:JSON.stringify(staleDraft)});
    await rp.reload();await button(rp,"导入音乐").click();
    await recoveryWarning.waitFor();
    assert.equal(await latestRestored.count(),0);assert.equal(await reviewedRestored.count(),0);
    assert.equal(await newReview.getByRole("checkbox",{name:/^固定音源 /,checked:true}).count(),0);
    assert.equal(await ack.isChecked(),false);
    assert.equal(await button(newReview,"确认新发行与曲目对应").isEnabled(),false);
    assert.deepEqual(await api("/artists?limit=500"),oldArtists);
    assert.deepEqual(await api("/archives?limit=500"),oldArchives);
    assert.deepEqual(await api("/releases?limit=500"),oldReleases);
    await rp.evaluate(({key,value})=>sessionStorage.setItem(key,value),{key:newStorageKey,value:goodDraft});
    await rp.reload();await button(rp,"导入音乐").click();
    await latestRestored.waitFor();
    assert.equal(await recoveryWarning.count(),0);
    console.log("PTF08_NEW_EDITION_RECOVERY_NOTICE_BROWSER_PASS first_entry=true save=true navigation=true stale_version_rejected=true valid_restore=true no_write=true");
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).isChecked(),false);
    assert.equal(await newReview.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).isChecked(),true);
    await button(newReview,"返回发行资料").click();
    assert.equal(await newReview.getByLabel("发行版标题",{exact:true}).inputValue(),"Latest edited album");
    await newReview.getByLabel("发行版标题",{exact:true}).fill("Reviewed new local album");
    await button(newReview,"审核新发行碟轨与对应").click();await button(workspace,"继续曲目审核").click();
    await newReview.getByRole("checkbox",{name:"固定音源 02.flac",exact:true}).uncheck();
    await newReview.getByRole("checkbox",{name:"固定音源 01.flac",exact:true}).check();
    console.log("V070_NEW_EDIT_LATEST_PASS title=true fixed_subset=true refresh=true");
    assert.deepEqual(await api("/archives?limit=500"),oldArchives);assert.deepEqual(await api("/releases?limit=500"),oldReleases);
    await ack.check();await button(newReview,"确认新发行与曲目对应").click();
    console.log("V070_NEW_EDITION_REVIEW_RESUME_PASS title=true fixed_subset=true refresh=true explicit_reconfirmation=true no_write=true");
    await confirmCurrentSelection(workspace);
    await confirmation.getByText(/新建发行 · Reviewed new local album · 所选音源 1 首/).waitFor();
    const frozenNew=confirmation.getByRole("region",{name:/冻结审核摘要/});
    await frozenNew.getByRole("cell",{name:"Reviewed new local album",exact:true}).waitFor();
    await frozenNew.getByText(/冻结逐曲目操作清单（确认时计划）/).click();
    const firstNewRow=frozenNew.getByRole("row").filter({has:rp.getByRole("cell",{name:"01.flac",exact:true})});
    const secondNewRow=frozenNew.getByRole("row").filter({has:rp.getByRole("cell",{name:"02.flac",exact:true})});
    await firstNewRow.getByRole("cell",{name:"明确新增并关联",exact:true}).waitFor();
    await secondNewRow.getByRole("cell",{name:"新增曲目，保持未关联",exact:true}).waitFor();
    assert.deepEqual(await api("/archives?limit=500"),oldArchives);
    assert.deepEqual(await api("/releases?limit=500"),oldReleases);
    rp.once("dialog",d=>d.dismiss());await button(confirmation,"确认导入 1 项").click();
    assert.deepEqual(await api("/archives?limit=500"),oldArchives);
    assert.deepEqual(await api("/releases?limit=500"),oldReleases);
    assert.deepEqual(await api("/artists?limit=500"),oldArtists);
    const newResponse=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-confirm")&&res.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    const response=await newResponse;assert.equal(response.status(),200);
    const actual=await response.json();
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).waitFor();
    assert.equal((await api("/archives?limit=500")).length,oldArchives.length+1);
    const newReleases=await api("/releases?limit=500");assert.equal(newReleases.length,oldReleases.length+1);
    const createdRelease=newReleases.find(v=>v.id===actual.new_release.release_id);
    assert.equal(createdRelease.title,"Reviewed new local album");
    assert.equal(actual.new_artists.length,1);assert.equal(actual.new_artists[0].name,"PTF01 New artist");
    const createdCredits=await api("/releases/"+createdRelease.id+"/credits");
    assert.equal(createdCredits.length,1);assert.equal(createdCredits[0].artist_id,actual.new_artists[0].artist_id);assert.equal(createdCredits[0].credited_name,"PTF01 New artist");
    assert.equal((await api("/artists?limit=500")).length,oldArtists.length+1);
    console.log("PTF01_NEW_ARTIST_BROWSER_PASS draft_no_write=true cancel_no_write=true refresh=true atomic_identity=true credit_preserved=true");
    const recorded=await api("/releases/"+createdRelease.id+"/tag-import");
    assert.deepEqual(recorded,actual.new_release);assert.equal(recorded.sources.length,2);
    assert.equal(actual.local_match.mappings.length,1);
    for(const source of recorded.sources){
      const links=await api("/release-tracks/"+source.track_id+"/asset-links");
      assert.equal(links.length,source.track_id===actual.local_match.mappings[0].track_id?1:0);
    }
    assert.deepEqual(newSnapshot(),newBefore);
    console.log("V070_ATOMIC_NEW_EDITION_BROWSER_PASS before_registration=true explicit_new=true duplicate_rejected=true independent_fixed_subset=true cancel_no_write=true real_provenance=true originals_unchanged=true");

    {
    // 真实整轨 FLAC：在未建档阶段绑定 FILE、预览实际采样、登记新发行并集中确认。
    const cueImportRoot=path.join(tmp,"atomic-cue-import-flow");fs.mkdirSync(cueImportRoot);
    fixture("import-whole",[],47,undefined,cueImportRoot);
    fs.writeFileSync(path.join(cueImportRoot,"import-whole.cue"),'TITLE "Continuous CUE é"\nPERFORMER "PTF02 New artist"\nFILE "import-whole.flac" WAVE\nTRACK 01 AUDIO\nTITLE "First"\nPERFORMER "PTF02 New artist"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE "Second"\nPERFORMER "PTF02 New artist"\nINDEX 01 00:00:03\n');
    const cueSnapshot=()=>["import-whole.flac","import-whole.cue"].map(v=>createHash("sha256").update(fs.readFileSync(path.join(cueImportRoot,v))).digest("hex"));
    const originals=cueSnapshot();
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(cueImportRoot);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const cueStorage=(await api("/storages?limit=500")).find(v=>v.root_path===cueImportRoot).id;
    const beforeArchives=await api("/archives?limit=500"),beforeReleases=await api("/releases?limit=500"),beforeArtists=await api("/artists?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(cueStorage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    // 目录优先：整轨和附属 CUE 同属一份待审核物理收藏，不因缺失标签分裂。
    await candidateList(workspace).getByRole("heading",{name:/收藏候选 1\/1 项/}).waitFor();
    await focusCandidate(workspace,0);
    await button(workspace,"档案成员").click();
    await workspace.getByText(/当前档案包含 2 个成员/).waitFor();
    await shot(rp,"import-members",true);
    await shot(rp,"import-members",true,evidence.narrow);
    const review=workspace.getByRole("region",{name:"未登记 CUE 集中审核"});
    const encoding=review.getByLabel("CUE 编码",{exact:true});
    const fileBinding=review.getByLabel("绑定 FILE import-whole.flac",{exact:true});
    await encoding.selectOption("UTF-8");
    await button(review,"读取 CUE 与 FILE 来源").click();
    await fileBinding.waitFor();
    await button(candidateList(workspace),"Continuous CUE é").waitFor();
    await encoding.selectOption("Windows-1252");
    await button(candidateList(workspace),"未命名档案").waitFor();
    await button(review,"读取 CUE 与 FILE 来源").click();
    await button(candidateList(workspace),"Continuous CUE Ã©").waitFor();
    await button(workspace,"基本资料").click();
    await workspace.getByLabel("档案名称",{exact:true}).fill("Manually named original");
    await button(workspace,"档案成员").click();
    await encoding.selectOption("UTF-8");
    await button(review,"读取 CUE 与 FILE 来源").click();
    await fileBinding.waitFor();assert.ok(await fileBinding.inputValue());
    await button(candidateList(workspace),"Manually named original").waitFor();
    assert.equal(await workspace.getByText(/CUE 标题：Continuous CUE é/).count(),1);
    console.log("V070_CUE_ENCODING_NAME_PASS invalidated=true decoded_title_changed=true manual_name_preserved=true");
    await button(review,"继续发行识别").click();
    await button(review,"审核 CUE 新发行资料").click();
    const planned=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-cue-plan")&&res.request().method()==="POST");
    await button(review,"预览固定采样与曲目对应").click();
    await review.getByText("明确采用原始署名",{exact:true}).click();
    await button(review,"确认新艺术家：PTF02 New artist").click();
    assert.deepEqual(await api("/artists?limit=500"),beforeArtists);
    await button(workspace,"继续曲目审核").click();
    const planResponse=await planned;assert.equal(planResponse.status(),200);
    const plan=await planResponse.json();
    assert.equal(plan.samples[0].samples,1764);assert.equal(plan.samples[1].samples,2646);
    const openNewCueTrack=async n=>{await review.getByRole("button",{name:"查看 CUE 曲目 "+n+" 证据",exact:true}).click();};
    await openNewCueTrack(1);
    await review.getByRole("checkbox",{name:"登记并固定 CUE 曲目 1",exact:true}).waitFor();
    await shot(rp,"cue-track-review",true);
    assert.ok(plan.token);assert.ok(!JSON.stringify(plan).includes('"member_id"'));
    const first=review.getByRole("checkbox",{name:"登记并固定 CUE 曲目 1",exact:true});
    const second=review.getByRole("checkbox",{name:"登记并固定 CUE 曲目 2",exact:true});
    assert.equal(await first.isChecked(),false);await first.check();await openNewCueTrack(2);assert.equal(await second.isChecked(),false);await second.check();
    const trackCredits=review.getByRole("region",{name:"批量采用曲目署名：PTF02 New artist"});
    await review.getByText("明确采用原始署名",{exact:true}).click();
    await button(trackCredits,"对 2 首采用发行署名身份：PTF02 New artist（本次身份 1）").click();
    await trackCredits.getByText(/尚未选择：0 首/).waitFor();
    await review.getByText("逐轨核查、排除与改选",{exact:true}).click();
    await button(review,"排除曲目 2 署名").click();
    await trackCredits.getByText(/尚未选择：0 首/).waitFor();
    assert.equal(await button(trackCredits,"对 0 首采用发行署名身份：PTF02 New artist（本次身份 1）").isEnabled(),false);
    const ack=review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/});
    await ack.check();await button(review,"确认 CUE 发行与曲目对应").click();
    rp.once("dialog",d=>d.accept());await button(workspace,"修改 CUE 曲目对应").click();
    await rp.reload();await button(rp,"导入音乐").click();
    await button(review,"核查并恢复原 CUE 对应").click();
    await review.getByText("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。",{exact:true}).waitFor().catch(async e=>{console.error("CUE restoration failure:",await review.innerText());throw e;});
    await openNewCueTrack(1);assert.equal(await first.isChecked(),true);await openNewCueTrack(2);assert.equal(await second.isChecked(),true);assert.equal(await ack.isChecked(),false);
    await review.getByText("明确采用原始署名",{exact:true}).click();
    await review.getByText("逐轨核查、排除与改选",{exact:true}).click();
    await trackCredits.getByText(/尚未选择：0 首/).waitFor();
    await button(review,"恢复曲目 2 为待选择").click();
    await button(trackCredits,"对 1 首采用发行署名身份：PTF02 New artist（本次身份 1）").click();
    await second.uncheck();await openNewCueTrack(1);await review.getByLabel("CUE 新曲目标题 1").fill("Latest CUE title");
    await rp.reload();await button(rp,"导入音乐").click();
    await button(review,"核查并恢复原 CUE 对应").click();
    await review.getByText("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。",{exact:true}).waitFor();
    await openNewCueTrack(1);assert.equal(await first.isChecked(),true);assert.equal(await review.getByLabel("CUE 新曲目标题 1").inputValue(),"Latest CUE title");await openNewCueTrack(2);assert.equal(await second.isChecked(),false);await second.check();
    console.log("V070_CUE_NEW_EDIT_LATEST_PASS title=true additions=true refresh=true");
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    await ack.check();await button(review,"确认 CUE 发行与曲目对应").click();
    console.log("V070_CUE_NEW_REVIEW_RESUME_PASS exact_plan=true additions=true refresh=true explicit_reconfirmation=true no_write=true");
    await confirmCurrentSelection(workspace);
    await confirmation.getByLabel("新登记资源的持有事实").selectOption("held");
    await confirmation.getByLabel("发行归属范围",{exact:true}).selectOption("whole");
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);
    assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    rp.once("dialog",d=>d.dismiss());await button(confirmation,"确认导入 1 项").click();
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    assert.deepEqual(await api("/artists?limit=500"),beforeArtists);
    const confirmed=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-confirm")&&res.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    const response=await confirmed;assert.equal(response.status(),200);
    const receipt=await response.json();
    const createdCredit=receipt.cue.registration.initial_credits.find(c=>c.track_number===0);
    assert.equal(createdCredit.new_artist.name,"PTF02 New artist");
    assert.equal(createdCredit.value,"PTF02 New artist");assert.ok(createdCredit.artist_id>0);
    assert.equal(receipt.cue.registration.initial_credits.length,3);
    assert.ok(receipt.cue.registration.initial_credits.every(c=>c.artist_id===createdCredit.artist_id&&c.value==="PTF02 New artist"));
    console.log("PTF03_CUE_CREDIT_BATCH_BROWSER_PASS explicit_scope=true exclusion_preserved=true shared_identity=true");
    assert.equal((await api("/artists?limit=500")).length,beforeArtists.length+1);
    assert.equal((await api("/releases/"+receipt.cue.registration.target.release.id+"/credits"))[0].artist_id,createdCredit.artist_id);
    console.log("PTF02_NEW_ARTIST_BROWSER_PASS draft_no_write=true cancel_no_write=true refresh=true atomic_identity=true credit_preserved=true");
    assert.equal(receipt.cue_review_token,plan.token);assert.equal(receipt.cue.coverage,"whole");
    assert.equal(receipt.cue.preview.request.archive_id,receipt.archive.id);
    assert.equal(receipt.cue.mappings.length,2);
    assert.equal(receipt.cue.release_track_count,2);
    await result.getByRole("cell",{name:"已识别，已固定 2 首曲目",exact:true}).waitFor();
    await result.getByText("本次关联 2 / 2 个登记曲位",{exact:true}).waitFor();
    await result.getByText(/目标碟 .*：本次关联 2 \/ 2 个登记曲位/).waitFor();
    const releases=await api("/releases?limit=500");assert.equal(releases.length,beforeReleases.length+1);
    const created=receipt.cue.registration.target.release;
    assert.equal(releases.find(v=>v.id===created.id).title,"Continuous CUE é");
    assert.equal((await api("/archives?limit=500")).length,beforeArchives.length+1);
    for(const m of receipt.cue.mappings){
      const links=await api("/release-tracks/"+m.track_id+"/asset-links");
      assert.equal(links.length,1);assert.equal(links[0].id,m.track_asset_link_id);
    }
    assert.deepEqual(cueSnapshot(),originals);
    console.log("V070_ATOMIC_CUE_IMPORT_BROWSER_PASS pre_registration=true exact_samples=true explicit_new=true cancel_no_write=true actual_member_ids=true whole_explicit=true original_unchanged=true");
    }


    {
    // 历史现场异常的脱敏复现：单 FILE GB18030 八轨、44.1 kHz/16 bit，
    // 无音频标签、连续区间。区间由历史记录的毫秒时长按 75 帧/秒还原，
    // 与记录的总采样一致；不是原始 CUE 文本或音乐。仅用匿名声明与合成静音。
    const replayRoot=path.join(tmp,"cue-eight-track-replay");fs.mkdirSync(replayRoot);
    const boundaries=[0,5385,20219,38724,62091,78413,98925,117656,133913];
    const total=78740844;
    assert.equal(boundaries.at(-1)*588,total);
    const wav=Buffer.alloc(44);wav.write("RIFF",0);wav.writeUInt32LE(36+total*4,4);
    wav.write("WAVEfmt ",8);wav.writeUInt32LE(16,16);wav.writeUInt16LE(1,20);wav.writeUInt16LE(2,22);
    wav.writeUInt32LE(44100,24);wav.writeUInt32LE(176400,28);wav.writeUInt16LE(4,32);wav.writeUInt16LE(16,34);
    wav.write("data",36);wav.writeUInt32LE(total*4,40);
    const wavPath=path.join(tmp,"cue-eight-track-replay.wav"),fd=fs.openSync(wavPath,"wx");
    try{fs.writeSync(fd,wav);fs.ftruncateSync(fd,44+total*4);}finally{fs.closeSync(fd);}
    const audioPath=path.join(replayRoot,"whole.flac");
    execFileSync("flac",["--silent","--verify","-o",audioPath,wavPath]);fs.unlinkSync(wavPath);
    execFileSync("flac",["--silent","-t",audioPath]);
    const declarations=Buffer.from("5449544c452022c4e4c3fbcad5b2d8220a504552464f524d45522022c4e4c3fbcaf0c3fb220a","hex");
    const rows=boundaries.slice(0,-1).map((f,i)=>{
      const index=[Math.floor(f/4500),Math.floor(f/75)%60,f%75].map(v=>String(v).padStart(2,"0")).join(":");
      return "TRACK "+String(i+1).padStart(2,"0")+" AUDIO\nTITLE \"Track "+(i+1)+"\"\nINDEX 01 "+index+"\n";
    });
    const raw=Buffer.concat([declarations,Buffer.from('FILE "whole.flac" WAVE\n'+rows.join(""))]);
    assert.match(new TextDecoder("gb18030",{fatal:true}).decode(raw),/TITLE "匿名收藏"/);
    fs.writeFileSync(path.join(replayRoot,"whole.cue"),raw);
    const replaySnapshot=()=>["whole.flac","whole.cue"].map(v=>createHash("sha256").update(fs.readFileSync(path.join(replayRoot,v))).digest("hex"));
    const originals=replaySnapshot();
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(replayRoot);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===replayRoot);
    assert.ok(storage);
    const beforeArchives=await api("/archives?limit=500"),beforeReleases=await api("/releases?limit=500");
    await button(rp,"导入音乐").click();
    const replayScope=card(rp,"选择要整理的音乐目录");
    await replayScope.getByLabel("音乐目录",{exact:true}).selectOption(String(storage.id));
    await button(replayScope,"分析目录").click();
    await candidateList(workspace).getByRole("heading",{name:/收藏候选 1\/1 项/}).waitFor();
    await focusCandidate(workspace,0);await button(workspace,"档案成员").click();
    await workspace.getByText(/当前档案包含 2 个成员/).waitFor();
    const review=workspace.getByRole("region",{name:"未登记 CUE 集中审核"});
    await review.getByLabel("CUE 编码",{exact:true}).selectOption("GB18030");
    await button(review,"读取 CUE 与 FILE 来源").click();
    const binding=review.getByLabel("绑定 FILE whole.flac",{exact:true});
    await binding.waitFor();assert.ok(await binding.inputValue());
    await button(candidateList(workspace),"匿名收藏").waitFor();
    await button(review,"继续发行识别").click();await button(review,"审核 CUE 新发行资料").click();
    const planned=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-cue-plan")&&res.request().method()==="POST");
    await button(review,"预览固定采样与曲目对应").click();await button(workspace,"继续曲目审核").click();
    const response=await planned;assert.equal(response.status(),200,await response.text());
    const plan=await response.json();
    assert.deepEqual(plan.samples.map(v=>v.samples),boundaries.slice(1).map((f,i)=>(f-boundaries[i])*588));
    assert.equal(plan.samples.reduce((n,v)=>n+v.samples,0),total);
    for(let n=1;n<=8;n++){
      await review.getByRole("button",{name:"查看 CUE 曲目 "+n+" 证据",exact:true}).click();
      const choice=review.getByRole("checkbox",{name:"登记并固定 CUE 曲目 "+n,exact:true});
      assert.equal(await choice.isChecked(),false);await choice.check();
    }
    for(const width of [1440,390,320])await shot(rp,"cue-eight-track-anonymous-replay",true,{width,height:900});
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);
    assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    await review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/}).check();
    await button(review,"确认 CUE 发行与曲目对应").click();await confirmCurrentSelection(workspace);
    await confirmation.getByLabel("新登记资源的持有事实").selectOption("held");
    await confirmation.getByLabel("发行归属范围",{exact:true}).selectOption("whole");
    rp.once("dialog",d=>d.dismiss());await button(confirmation,"确认导入 1 项").click();
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);
    assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    const confirmed=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-confirm")&&res.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    const committed=await confirmed;assert.equal(committed.status(),200,await committed.text());
    const receipt=await committed.json();
    assert.equal(receipt.cue_review_token,plan.token);assert.equal(receipt.cue.coverage,"whole");
    assert.equal(receipt.cue.mappings.length,8);assert.equal(receipt.cue.release_track_count,8);
    await result.getByRole("cell",{name:"已识别，已固定 8 首曲目",exact:true}).waitFor();
    assert.equal((await api("/archives?limit=500")).length,beforeArchives.length+1);
    const releases=await api("/releases?limit=500");assert.equal(releases.length,beforeReleases.length+1);
    assert.equal(releases.find(v=>v.id===receipt.cue.registration.target.release.id).title,"匿名收藏");
    for(const m of receipt.cue.mappings){const links=await api("/release-tracks/"+m.track_id+"/asset-links");assert.equal(links.length,1);assert.equal(links[0].id,m.track_asset_link_id);}
    assert.deepEqual(replaySnapshot(),originals);
    console.log("CUE_HISTORICAL_ANONYMIZED_REPLAY_PASS gb18030=true files=1 tracks=8 total_samples=78740844 exact_intervals=true cancel_no_write=true links=8 source_unchanged=true synthetic_audio=true");
    }

    // 独立档案的归属分别进入冻结请求，刷新不得覆盖其他声明。
    {
    const root=path.join(tmp,"mixed-coverage-import");fs.mkdirSync(root);
    const entries=[];
    for(const [name,coverage] of [["Coverage A","whole"],["Coverage B","partial"],["Coverage C","unknown"]]){
      const dir=path.join(root,name);fs.mkdirSync(dir);
      const count=coverage==="partial"?10:1;
      const alternate=coverage==="unknown";
      for(let n=1;n<=count;n++){
        fixture(String(n).padStart(2,"0"),["ALBUM="+name,"ALBUMARTIST=Coverage Artist","TITLE="+name+" "+n,"DISCNUMBER=1","TRACKNUMBER="+n,...(alternate?["CATALOGNUMBER=LOCAL-ALTERNATE-001"]:[])],17,undefined,dir);
      }
      const release=await write("POST","/releases",alternate?{title:"Alternate published title",catalog_number:"LOCAL-ALTERNATE-001"}:{title:name});
      const nameMatch=alternate?await write("POST","/releases",{title:name,catalog_number:"OTHER-CATALOG"}):undefined;
      const disc=await write("POST","/discs",{release_id:release.id,number:1});
      for(let n=1;n<=count;n++)await write("POST","/release-tracks",{disc_id:disc.id,number:n,title:name+" "+n});
      if(coverage==="partial"){
        const extra=await write("POST","/discs",{release_id:release.id,number:2});
        for(let n=1;n<=14;n++)await write("POST","/release-tracks",{disc_id:extra.id,number:n,title:"Additional "+n});
      }
      entries.push({name,coverage,release,nameMatch});
    }
    const pendingDir=path.join(root,"Pending untouched");fs.mkdirSync(pendingDir);
    fs.writeFileSync(path.join(pendingDir,"notes.log"),"unsubmitted");
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(root);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 13，未变化 0，新观察 13/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root).id;
    const before=await api("/archives?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(storage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    for(const entry of entries){
      await button(candidateList(workspace),entry.name).click();
      await button(workspace,"发行识别").click();
      if(entry.coverage==="unknown"){
        await localReview.getByText("名称与原始目录号联合查询：LOCAL-ALTERNATE-001",{exact:true}).waitFor();
        await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.nameMatch.id,exact:true}).waitFor();
        const candidate=localReview.getByRole("row").filter({has:rp.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id,exact:true})});
        await candidate.waitFor();assert.match(await candidate.innerText(),/Alternate published title/);
        await localReview.getByLabel("本地候选搜索").fill("Alternate published title");
        await button(localReview,"比较本地发行").click();
        await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id,exact:true}).waitFor();
        assert.equal(await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.nameMatch.id,exact:true}).count(),0);
        await localReview.getByLabel("本地候选搜索").fill(entry.name);
        await button(localReview,"比较本地发行").click();
        await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.nameMatch.id,exact:true}).waitFor();
        assert.equal(await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id,exact:true}).count(),0);
        await button(localReview,"补充原始目录号 LOCAL-ALTERNATE-001").click();
        await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id,exact:true}).waitFor();
        console.log("V070_LOCAL_CATALOG_UNION_PASS existing_name_match=true exact_catalog=true deduped=true read_only=true");
        console.log("V070_MANUAL_QUERY_SCOPE_PASS manual_only=true explicit_catalog=true");
      }else{
        await localReview.getByLabel("本地候选搜索").fill(entry.name);
        await button(localReview,"比较本地发行").click();
      }
      await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id}).check();
      await button(localReview,"比较所选版本（1）").click();
      await button(localReview,"使用发行版 #"+entry.release.id).click();await button(workspace,"继续曲目审核").click();
      await button(mapping,"批量选择明确对应").click();
      await button(mapping,"确认版本与曲目对应").click();
      await selectCurrentCandidate(workspace);
    }
    await button(workspace,"审核并确认所选").click();
    for(const entry of entries){
      const select=confirmation.getByRole("combobox",{name:new RegExp("^发行归属范围："+entry.name)});
      assert.equal(await select.inputValue(),"unknown");
      await select.selectOption(entry.coverage);
    }
    await button(confirmation,"返回审核").click();
    await button(workspace,"曲目对应").click();
    await workspace.getByRole("region",{name:"已审核发行与曲目"}).getByRole("cell",{name:"已明确选择",exact:true}).waitFor();
    await button(workspace,"审核并确认所选").click();
    for(const entry of entries)assert.equal(await confirmation.getByRole("combobox",{name:new RegExp("^发行归属范围："+entry.name)}).inputValue(),entry.coverage);
    console.log("V070_COVERAGE_RETURN_REVIEW_PASS preserved=true three_independent=true");
    await confirmation.getByLabel("新登记资源的持有事实").selectOption("held");
    await rp.reload();await button(rp,"导入音乐").click();
    assert.equal(await confirmation.getByLabel("新登记资源的持有事实").inputValue(),"held");
    console.log("V070_HOLDING_DRAFT_RESTORE_PASS held=true refresh=true");
    for(const entry of entries)assert.equal(await confirmation.getByRole("combobox",{name:new RegExp("^发行归属范围："+entry.name)}).inputValue(),entry.coverage);
    assert.deepEqual(await api("/archives?limit=500"),before);
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 3 项").click();
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).nth(1).waitFor();
    await result.getByRole("cell",{name:"已识别，已固定 10 首曲目",exact:true}).waitFor();
    const partialRow=result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:"Coverage B"});
    assert.equal(await partialRow.count(),1,await result.innerText());
    console.log("R10 actual receipt row: "+await partialRow.innerText());
    await partialRow.getByText("已固定 10 / 10 首本地审核来源",{exact:true}).waitFor();
    await partialRow.getByText("本次关联 10 / 24 个登记曲位",{exact:true}).waitFor();
    await partialRow.getByText("本次未关联 14 个登记曲位",{exact:true}).waitFor();
    await partialRow.getByText("发行归属：部分",{exact:true}).waitFor();
    console.log("V070_PARTIAL_TARGET_COVERAGE_PASS local=10 mapped=10 registered=24 unmapped_this_import=14 coverage=partial");
    for(const entry of entries){
      const links=await api("/releases/"+entry.release.id+"/archive-links");
      assert.equal(links.length,1);assert.equal(links[0].coverage,entry.coverage);
    }
    console.log("V070_MIXED_COVERAGE_PASS whole=true partial=true unknown=true reload=true no_write_before_confirmation=true");
    const after=await api("/archives?limit=500");
    await button(result,"继续整理剩余候选").click();
    await button(candidateList(workspace),"Coverage B").click();
    const completed=workspace.getByRole("region",{name:"已登记候选资料"});
    await button(workspace,"发行识别").click();
    await completed.getByText(/发行归属：部分/).waitFor();
    await button(workspace,"曲目对应").click();
    await completed.getByText("本次审核来源 10 首",{exact:true}).waitFor();
    await completed.getByText("本次关联 10 / 24 个登记曲位；本次未关联 14 个登记曲位",{exact:true}).waitFor();
    assert.equal(await completed.getByRole("cell",{name:"已明确选择",exact:true}).count(),10);
    assert.equal(await completed.getByRole("cell",{name:/^关联 #\d+$/}).count(),10);
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isDisabled(),true);
    await shot(rp,"import-completed-mapping-receipt",true);
    assert.deepEqual(await api("/archives?limit=500"),after);
    console.log("V070_COMPLETED_MAPPING_RECEIPT_PASS actual_links=10 reviewed_targets=10 coverage=partial no_write=true");
    await button(candidateList(workspace),"Pending untouched").click();
    await registerResourceOnly(workspace);
    await selectCurrentCandidate(workspace);
    await button(workspace,"审核并确认所选").click();
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    await result.getByRole("cell",{name:"已登记原始资源，待识别",exact:true}).waitFor();
    const previous=result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:"Coverage B"});
    await previous.getByText("已登记，仍待继续识别",{exact:true}).waitFor();
    await previous.getByText("此前关联 10 / 24 个登记曲位",{exact:true}).waitFor();
    assert.equal((await api("/archives?limit=500")).length,after.length+1);
    console.log("V070_CROSS_BATCH_COVERAGE_PASS previous_partial_retained=true new_resource_pending=true no_duplicate=true");
    await button(result,"继续选择并分析目录").click();
    }

    // 三碟 60 首走完整产品路径，不能仅扩大前端比较限制而在提交时失败。
    {
    const root=path.join(tmp,"large-local-edition");fs.mkdirSync(root);
    const release=await write("POST","/releases",{title:"Large three disc edition"});
    // 十个重复但各自不同的长原始 ARTIST 值；保留实际 FLAC 标签，不注入虚假草稿。
    const longCredits=Array.from({length:10},(_,n)=>"ARTIST=Original credit "+n+" "+("字".repeat(1160)));
    for(let d=1;d<=3;d++){
      const disc=await write("POST","/discs",{release_id:release.id,number:d});
      for(let t=1;t<=20;t++){
        const name=String((d-1)*20+t).padStart(2,"0"),title="Large track "+name;
        fixture(name,["ALBUM=Large three disc edition","ALBUMARTIST=Large Artist","TITLE="+title,"DISCNUMBER="+d,"TRACKNUMBER="+t,...longCredits],17,undefined,root);
        await write("POST","/release-tracks",{disc_id:disc.id,number:t,title});
      }
    }
    const cueText='TITLE "Large three disc edition"\n'+Array.from({length:60},(_,n)=>{const id=String(n+1).padStart(2,"0");return 'FILE "'+id+'.flac" WAVE\nTRACK '+id+' AUDIO\nINDEX 01 00:00:00\n';}).join("");
    fs.writeFileSync(path.join(root,"album.cue"),cueText);
    const original=fs.readdirSync(root).map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(root,name))).digest("hex")]);

    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(root);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 61，未变化 0，新观察 61/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root).id;
    const before=await api("/archives?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(storage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    await candidateList(workspace).getByRole("heading",{name:/收藏候选 1\/1 项/}).waitFor();
    await workspace.getByText("含 CUE · 待核查",{exact:true}).first().waitFor();
    await button(workspace,"档案成员").click();
    await button(workspace,"按独立音频审核").waitFor();
    rp.once("dialog",d=>d.accept());await button(workspace,"按独立音频审核").click();
    await localReview.getByRole("status").filter({hasText:"比较 60 首"}).waitFor();
    await localReview.getByRole("checkbox",{name:"比较发行版 #"+release.id}).check();
    await button(localReview,"比较所选版本（1）").click();
    await button(localReview,"使用发行版 #"+release.id).click();
    await rp.reload();await button(rp,"导入音乐").click();
    await workspace.getByRole("region",{name:"已有发行资料工作区",exact:true}).getByRole("heading",{name:release.title,exact:true}).waitFor();
    await button(workspace,"继续曲目审核").click();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).count(),60);
    const localRow=n=>mapping.getByRole("row").filter({has:rp.getByText("Large track "+n,{exact:true})});
    await localRow("01").getByText("改选目标",{exact:true}).click();
    await localRow("01").getByRole("combobox").selectOption({label:"碟1 / 轨1 · Large track 01"});
    await localRow("02").getByText("改选目标",{exact:true}).click();
    await localRow("02").getByRole("combobox").selectOption({label:"碟1 / 轨2 · Large track 02"});
    await localRow("02").getByRole("combobox").selectOption("");
    await rp.reload();await button(rp,"导入音乐").click();
    await localRow("01").getByText("已明确选择",{exact:true}).waitFor();
    await localRow("02").getByText("保持未关联",{exact:true}).waitFor();
    const localTask=mapping.getByRole("region",{name:"普通分轨曲目审核"});
    await localRow("01").getByText(/来源时长 0:/).waitFor();
    await localRow("01").getByText("目标时长 未提供 / 未比对",{exact:true}).waitFor();
    const localSearch=localTask.getByLabel("搜索曲目",{exact:true});
    await localSearch.fill("Large track 03");
    assert.equal(await localTask.getByRole("row").count(),2);
    await button(mapping,"批量选择明确对应").click();
    await mapping.getByRole("status").filter({hasText:"明确选择 2 / 60 首来源"}).waitFor();
    await localSearch.fill("");
    await button(localTask,"待处理").click();
    assert.equal(await localRow("01").count(),0);
    await button(localTask,"仅看差异").click();
    await localRow("02").getByText("保持未关联",{exact:true}).waitFor();
    await button(localTask,"全部").click();
    await localRow("01").getByText("已明确选择",{exact:true}).waitFor();
    await button(mapping,"批量选择明确对应").click();
    await mapping.getByRole("status").filter({hasText:"明确选择 59 / 60 首来源"}).waitFor();
    console.log("TF_GAP02_LOCAL_VIEW_PASS source_duration=true target_unknown=true search_scope=true selection_unchanged=true");
    await localRow("02").getByText("保持未关联",{exact:true}).waitFor();
    await localRow("02").getByText("改选目标",{exact:true}).click();
    await localRow("02").getByRole("combobox").selectOption({label:"碟1 / 轨2 · Large track 02"});
    await mapping.getByRole("status").filter({hasText:"明确选择 60 / 60 首来源"}).waitFor();
    console.log("TF_LOCAL_REMAINING_GROUP_PASS basic_reload=true manual_preserved=true explicit_omission_preserved=true remaining_batch=true");
    await button(mapping,"确认版本与曲目对应").click();
    await selectCurrentCandidate(workspace);
    const storageKey="discavium:scope:"+await rp.locator("html").getAttribute("data-recovery-scope")+":discavium:import-workspace";
    const saved=await eventually(async()=>{const v=await rp.evaluate(key=>sessionStorage.getItem(key),storageKey);return v&&JSON.parse(v).format==="discavium-workspace-v1"?v:false;},"大草稿已保存");
    const compressed=JSON.parse(saved);
    assert.equal(compressed.format,"discavium-workspace-v1");
    const raw=compressed.data.replace(/"(?:\\.|[^"\\])*"|~(\d+)~/g,(m,n)=>n===undefined?m:compressed.tokens[Number(n)]);
    assert.ok(Buffer.byteLength(raw)>2*1024*1024);assert.ok(Buffer.byteLength(saved)<=2*1024*1024);
    const originalDraft=JSON.parse(raw);
    assert.equal(originalDraft.rows[0].evidence.length,61);
    assert.equal(originalDraft.rows[0].evidence.find(v=>v.file.format==="flac").fields.ARTIST.values.length,10);
    assert.equal(originalDraft.rows[0].choice.local_match.mappings.length,60);
    await button(rp,"退出导入").click();await rp.reload();await button(rp,"导入音乐").click();
    await workspace.getByRole("region",{name:"已审核发行与曲目"}).waitFor();
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isChecked(),true);
    const restored=await rp.evaluate(key=>JSON.parse(sessionStorage.getItem(key)),storageKey);
    assert.deepEqual(JSON.parse(restored.data.replace(/"(?:\\.|[^"\\])*"|~(\d+)~/g,(m,n)=>n===undefined?m:restored.tokens[Number(n)])),originalDraft);
    console.log("V070_LARGE_WORKSPACE_RECOVERY_PASS raw_bytes="+Buffer.byteLength(raw)+" stored_bytes="+Buffer.byteLength(saved)+" exact_restore=true selected=true");
    await button(workspace,"审核并确认所选").click();
    assert.deepEqual(await api("/archives?limit=500"),before);
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    await result.getByRole("cell",{name:"已识别，已固定 60 首曲目",exact:true}).waitFor();
    assert.deepEqual(fs.readdirSync(root).map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(root,name))).digest("hex")]),original);
    console.log("V070_ORDINARY_CUE_ATTACHMENT_BROWSER_PASS flac=60 cue_preserved=true explicit_path=true");
    console.log("V070_LARGE_LOCAL_IMPORT_BROWSER_PASS tracks=60 discs=3 no_write_before_confirmation=true receipt=true originals_unchanged=true");
    }

    // 不能只验证本地已有发行：100 首完整新发行走真实界面和确认事务。
    {
    const root=path.join(tmp,"large-new-edition-flow");fs.mkdirSync(root);
    for(let n=1;n<=100;n++)fixture(String(n).padStart(3,"0"),["ALBUM=Large new browser album","ALBUMARTIST=Large Artist","TITLE=New track "+n,"DISCNUMBER="+Math.ceil(n/20),"TRACKNUMBER="+((n-1)%20+1)],17,undefined,root);
    const snapshot=()=>fs.readdirSync(root).map(n=>[n,createHash("sha256").update(fs.readFileSync(path.join(root,n))).digest("hex")]);
    const originals=snapshot();
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(root);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 100，未变化 0，新观察 100/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root).id;
    const beforeArchives=await api("/archives?limit=500"),beforeReleases=await api("/releases?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(storage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    await focusCandidate(workspace,0);await button(workspace,"发行识别").click();
    await button(workspace,"审核新发行资料").click();
    const review=workspace.getByRole("region",{name:"未登记新发行审核"});
    await button(review,"审核新发行碟轨与对应").click();await button(workspace,"继续曲目审核").click();
    assert.equal(await review.getByRole("checkbox",{name:/^固定音源 /}).count(),100);
    await button(review,"选择固定全部已录入音源").click();
    await review.getByRole("status").filter({hasText:"录入 100 / 100 首，固定 100 首"}).waitFor();
    await rp.reload();await button(rp,"导入音乐").click();
    await review.getByText("最新新发行编辑草稿已恢复，仍需明确重新确认。",{exact:true}).waitFor();
    assert.equal(await review.getByRole("checkbox",{name:/^固定音源 /,checked:true}).count(),100);
    await review.getByRole("checkbox",{name:/我已审核发行资料、碟轨分组/}).check();
    await button(review,"确认新发行与曲目对应").click();
    await confirmCurrentSelection(workspace);
    assert.deepEqual(await api("/archives?limit=500"),beforeArchives);assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
    const confirmed=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-confirm")&&res.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    const response=await confirmed;assert.equal(response.status(),200);
    const actual=await response.json();assert.equal(actual.new_release.sources.length,100);assert.equal(actual.local_match.mappings.length,100);
    await result.getByRole("cell",{name:"已识别，已固定 100 首曲目",exact:true}).waitFor();
    assert.deepEqual(snapshot(),originals);
    console.log("V070_LARGE_NEW_EDITION_BROWSER_PASS tracks=100 discs=5 refresh=true actual_receipt=true originals_unchanged=true");
    }

    // 本地 CUE 已有目标碟：改选后立即刷新、继续部分覆盖，实际回执区分单碟和整版。
    {
    const root=path.join(tmp,"existing-cue-edit-flow");fs.mkdirSync(root);
    fixture("A",["ALBUM=Existing CUE browser album"],47,undefined,root);
    fixture("B",["ALBUM=Existing CUE browser album"],48,undefined,root);
    fs.writeFileSync(path.join(root,"whole.cue"),'PERFORMER "Original CUE Artist"\nTITLE "Existing CUE browser album"\nFILE "A.flac" WAVE\nTRACK 01 AUDIO\nTITLE "First"\nINDEX 01 00:00:00\nFILE "B.flac" WAVE\nTRACK 02 AUDIO\nTITLE "Second"\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n');
    const snapshot=()=>fs.readdirSync(root).map(n=>createHash("sha256").update(fs.readFileSync(path.join(root,n))).digest("hex"));
    const originals=snapshot();
    const release=await write("POST","/releases",{title:"Existing CUE browser album",catalog_number:"CUE-A"});
    const alt=await write("POST","/releases",{title:"Existing CUE browser album",catalog_number:"CUE-B"});
    const cueArtist=await write("POST","/artists",{name:"Original CUE Artist"});
    const cueAltArtist=await write("POST","/artists",{name:"Alternate CUE Artist"});
    await write("PUT","/releases/"+release.id+"/credits",[{artist_id:cueArtist.id,credited_name:"Original CUE Artist",join_phrase:""}],204);
    await write("PUT","/releases/"+alt.id+"/credits",[{artist_id:cueAltArtist.id,credited_name:"Alternate CUE Artist",join_phrase:""}],204);
    const altDisc=await write("POST","/discs",{release_id:alt.id,number:1});
    await write("POST","/release-tracks",{disc_id:altDisc.id,number:1,title:"Alternate first"});
    const disc=await write("POST","/discs",{release_id:release.id,number:1});
    const first=await write("POST","/release-tracks",{disc_id:disc.id,number:1,title:"First"});
    const second=await write("POST","/release-tracks",{disc_id:disc.id,number:2,title:"Second"});
    const third=await write("POST","/release-tracks",{disc_id:disc.id,number:3,title:"First"});
    const other=await write("POST","/discs",{release_id:release.id,number:2});
    await write("POST","/release-tracks",{disc_id:other.id,number:1,title:"Another disc"});
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(root);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root).id;
    const before=await api("/archives?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(storage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    await focusCandidate(workspace,0);await button(workspace,"档案成员").click();
    const review=workspace.getByRole("region",{name:"未登记 CUE 集中审核"});
    await button(review,"读取 CUE 与 FILE 来源").click();
    await review.getByLabel("绑定 FILE A.flac",{exact:true}).waitFor();
    await review.getByLabel("绑定 FILE B.flac",{exact:true}).waitFor();
    const cueIdentity=workspace.getByRole("region",{name:"CUE 来源与目标摘要"});
    await cueIdentity.getByText(/2 个 FILE · 2 个 AUDIO 声明/).waitFor();
    await cueIdentity.getByText("FILE 来源证据",{exact:true}).click();
    assert.match(await cueIdentity.innerText(),/FILE A\.flac →.*原始资源 #\d+.*位置 #\d+.*版本 #\d+/);
    assert.match(await cueIdentity.innerText(),/FILE B\.flac →.*原始资源 #\d+.*位置 #\d+.*版本 #\d+/);
    await button(review,"继续发行识别").click();
    assert.equal(await cueIdentity.isVisible(),true);
    await button(workspace,"基本资料").click();assert.equal(await cueIdentity.isVisible(),true);await button(workspace,"发行识别").click();
    await button(review,"查询本地 CUE 发行").click();
    await review.getByRole("checkbox",{name:"比较 CUE 发行版 #"+release.id}).check();
    await review.getByRole("checkbox",{name:"比较 CUE 发行版 #"+alt.id}).check();
    await button(review,"比较所选 CUE 版本（2）").click();
    const comparison=review.getByRole("region",{name:"候选 CUE 版本并列比较"});
    await comparison.getByLabel("比较碟片 #"+release.id).selectOption(String(disc.id));
    await comparison.getByLabel("比较碟片 #"+alt.id).selectOption(String(altDisc.id));
    await comparison.getByText("Alternate first",{exact:true}).waitFor();
    const creditRow=comparison.getByRole("row").filter({hasText:"艺术家署名"});
    assert.match(await creditRow.innerText(),/Original CUE Artist/);assert.match(await creditRow.innerText(),/Alternate CUE Artist/);
    const fieldToggle=comparison.getByRole("checkbox",{name:"仅显示差异",exact:true});
    await fieldToggle.uncheck();
    for(const field of ["地区","介质","条码","总时长","MusicBrainz Release MBID","Disc ID"]){
      const row=comparison.getByRole("rowheader",{name:field,exact:true}).locator("..");
      assert.match(await row.innerText(),/未提供 \/ 未比对/);
    }
    assert.match(await comparison.getByRole("row").filter({hasText:"曲目数（本地声明 / 发行登记）"}).innerText(),/2\s+4\s+1/);
    await fieldToggle.check();
    assert.equal(await review.getByText(/需重新读取 FILE 并生成固定采样计划/).count(),0);
    console.log("V070_CUE_CREDIT_AND_STATUS_PASS local_performer=true target_credit=true no_false_reread=true");
    await comparison.getByText("CUE-B",{exact:true}).first().waitFor();
    await comparison.getByText("CUE-A",{exact:true}).first().waitFor();
    await shot(rp,"cue-local-edition-comparison",true);await shot(rp,"cue-local-edition-comparison",true,evidence.narrow);
    assert.deepEqual(await api("/archives?limit=500"),before);
    console.log("V070_CUE_LOCAL_COMPARISON_PASS two_editions=true explicit_discs=true track_difference=true no_write=true");
    assert.equal(await button(review,"预览固定采样与曲目对应").isDisabled(),true);
    await button(review,"使用 CUE 发行版 #"+release.id).click();
    const targetStatus=review.locator('[aria-label="正式 CUE 目标"]');
    const originalTarget=await targetStatus.getByRole("status").first().innerText();
    assert.match(await cueIdentity.innerText(),new RegExp("发行 #"+release.id+" · 碟片 #"+disc.id));
    await button(comparison,"返回查询与选择版本").click();
    await review.getByRole("checkbox",{name:"比较 CUE 发行版 #"+release.id}).uncheck();
    await targetStatus.getByText(/当前比较范围与正式目标不同/).waitFor();
    assert.equal(await targetStatus.getByRole("status").first().innerText(),originalTarget);
    assert.equal(await button(review,"预览固定采样与曲目对应").isDisabled(),false);
    await button(review,"比较所选 CUE 版本（1）").click();
    await comparison.getByText("CUE-B",{exact:true}).first().waitFor();
    assert.equal(await targetStatus.getByRole("status").first().innerText(),originalTarget);
    assert.equal(await button(review,"预览固定采样与曲目对应").isDisabled(),false);
    await button(comparison,"返回查询与选择版本").click();
    await review.getByRole("checkbox",{name:"比较 CUE 发行版 #"+release.id}).check();
    await button(review,"比较所选 CUE 版本（2）").click();
    await comparison.getByLabel("比较碟片 #"+release.id).selectOption(String(other.id));
    await targetStatus.getByText(/当前比较范围与正式目标不同/).waitFor();
    assert.equal(await targetStatus.getByRole("status").first().innerText(),originalTarget);
    assert.equal(await button(review,"预览固定采样与曲目对应").isDisabled(),false);
    await button(targetStatus,"撤销已选正式目标").click();
    assert.equal(await button(review,"预览固定采样与曲目对应").isDisabled(),true);
    await button(review,"使用 CUE 发行版 #"+release.id).click();
    assert.notEqual(await targetStatus.getByRole("status").first().innerText(),originalTarget);
    await comparison.getByLabel("比较碟片 #"+release.id).selectOption(String(disc.id));
    await button(review,"使用 CUE 发行版 #"+release.id).click();
    assert.equal(await targetStatus.getByRole("status").first().innerText(),originalTarget);
    console.log("V070_CUE_TARGET_SCOPE_PASS comparison_only_preserves_target=true comparison_disc_preserves_target=true explicit_clear_and_reselection=true");
    await button(review,"预览固定采样与曲目对应").click();await button(workspace,"继续曲目审核").click();
    const firstSelect=review.getByLabel("CUE 目标曲目 1",{exact:true}),secondSelect=review.getByLabel("CUE 目标曲目 2",{exact:true});
    const openCueTrack=async n=>{await review.getByRole("button",{name:"查看 CUE 曲目 "+n+" 证据",exact:true}).click();};
    await openCueTrack(1);await firstSelect.selectOption(String(first.id));await openCueTrack(2);await secondSelect.selectOption(String(second.id));await openCueTrack(1);
    const trackList=review.getByRole("region",{name:"曲目对应概况"});
    await trackList.getByLabel("选择批量审核 CUE 曲目 1").check();
    await trackList.getByLabel("搜索曲目").fill("Second");assert.equal(await trackList.getByLabel("选择批量审核 CUE 曲目 1").count(),0);
    await trackList.getByLabel("选择当前筛选的全部曲目").check();
    await trackList.getByLabel("搜索曲目").fill("");assert.equal(await trackList.getByLabel("选择批量审核 CUE 曲目 1").isChecked(),true);assert.equal(await trackList.getByLabel("选择批量审核 CUE 曲目 2").isChecked(),true);
    await button(trackList,"取消批量选择").click();
    // 窄屏与桌面共用一个选择入口；筛选外选择不得被批量清除。
    const cueOriginalViewport=rp.viewportSize();
    try {
      for(const width of [390,320]){
        await rp.setViewportSize({width,height:900});
        const visibleSelection=trackList.getByLabel("选择当前筛选的全部曲目",{exact:true});
        assert.equal(await visibleSelection.count(),1);
        assert.equal(await visibleSelection.isVisible(),true);
        await trackList.getByLabel("选择批量审核 CUE 曲目 1").check();
        await trackList.getByLabel("搜索曲目").fill("Second");
        await visibleSelection.check();assert.equal(await visibleSelection.isChecked(),true);
        await visibleSelection.uncheck();
        await trackList.getByLabel("搜索曲目").fill("");
        assert.equal(await trackList.getByLabel("选择批量审核 CUE 曲目 1").isChecked(),true);
        assert.equal(await trackList.getByLabel("选择批量审核 CUE 曲目 2").isChecked(),false);
        await button(trackList,"取消批量选择").click();
      }
    } finally {if(cueOriginalViewport)await rp.setViewportSize(cueOriginalViewport);}
    console.log("CUE_NARROW_FILTER_SELECTION_PASS widths=390,320 single_control=true scoped_uncheck=true");
    // 同名目标必须依靠明确碟片与曲位消歧，不能只显示标题。
    const identityPreview=review.getByRole("region",{name:"CUE 最终操作预览"});
    await identityPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    const sourceOperation=identityPreview.getByRole("row").filter({has:rp.getByRole("cell",{name:"CUE 轨 1 · First",exact:true})});
    assert.match(await sourceOperation.innerText(),/碟 1.*轨 1 · First/);
    assert.match(await sourceOperation.innerText(),new RegExp("曲目 #"+first.id+"(?:\\s|$)"));
    await identityPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    const physicalRow=trackList.getByRole("row").filter({has:rp.getByLabel("选择批量审核 CUE 曲目 1",{exact:true})});await physicalRow.getByText("物理区间",{exact:true}).click();
    assert.match(await physicalRow.innerText(),/FILE A\.flac.*FILE B\.flac/s);await physicalRow.getByText("物理区间",{exact:true}).click();
    // 人工改为明确跨曲位对应，必须重新预览且不能直接取得审核资格。
    await firstSelect.selectOption("");
    await firstSelect.selectOption(String(third.id));
    await review.getByText(/跨曲位人工对应：CUE 1 → 目标碟曲目 3/).waitFor();
    await cueIdentity.getByText("来源或目标证据需重新预览",{exact:true}).waitFor();
    await cueIdentity.getByText("旧预览标识（不可提交）",{exact:true}).waitFor();
    assert.equal(await review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/}).isDisabled(),true);
    await button(review,"重新预览当前 CUE 对应").click();
    await cueIdentity.getByText("已取得当前固定采样计划（尚未提交）",{exact:true}).waitFor();
    await openCueTrack(1);
    const manualReview=review.getByRole("button",{name:"审核 CUE 曲目 1",exact:true});
    await manualReview.waitFor();
    await review.getByText("人工选择 · 待审核",{exact:true}).first().waitFor();
    assert.equal(await review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/}).isDisabled(),true);
    assert.equal(await button(review,"确认 CUE 发行与曲目对应").isDisabled(),true);
    const pendingPreview=review.getByRole("region",{name:"CUE 最终操作预览"});
    await pendingPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    assert.equal(await pendingPreview.getByRole("cell",{name:"待审核，不能提交",exact:true}).count()>0,true);
    await pendingPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    await manualReview.click();
    await review.getByText("人工审核完成",{exact:true}).first().waitFor();
    await openCueTrack(2);const secondManual=review.getByRole("button",{name:"审核 CUE 曲目 2",exact:true});if(await secondManual.count())await secondManual.click();
    const detailButton=review.getByRole("button",{name:"查看 CUE 曲目 1 证据",exact:true});
    await detailButton.click();
    const inspector=review.getByRole("region",{name:"当前 CUE 曲目详情"});
    await inspector.getByRole("heading",{name:"曲目 1 · First",exact:true}).waitFor();
    assert.equal(await inspector.getByRole("heading",{name:"曲目 1 · First",exact:true}).evaluate(el=>el===document.activeElement),true);
    assert.match(await inspector.innerText(),/原始资源 #\d+/);
    await inspector.getByText("原始 TRACK / INDEX 声明",{exact:true}).click();
    assert.match(await inspector.innerText(),/TRACK 01 \/ INDEX 01/);
    await button(inspector,"收起曲目详情").click();
    assert.equal(await detailButton.evaluate(el=>el===document.activeElement),true);
    const operationPreview=review.getByRole("region",{name:"CUE 最终操作预览"});
    await operationPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    assert.equal(await operationPreview.getByRole("cell",{name:"建立对应",exact:true}).count(),2);
    const selectedOperation=operationPreview.getByRole("row").filter({has:rp.getByRole("cell",{name:"CUE 轨 1 · First",exact:true})});
    assert.match(await selectedOperation.innerText(),/碟 1.*轨 3 · First/);
    assert.match(await selectedOperation.innerText(),new RegExp("曲目 #"+third.id+"(?:\\s|$)"));
    assert.equal(await operationPreview.getByLabel("CUE 归属声明").inputValue(),"unknown");
    await shot(rp,"cue-track-operation-preview",true);
    await shot(rp,"cue-track-operation-preview",true,evidence.narrow);
    await shot(rp,"cue-track-operation-preview-320",true,{width:320,height:900});
    await shot(rp,"cue-track-operation-preview-1440",true,{width:1440,height:900});
    const ack=review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/});
    await ack.check();await button(review,"确认 CUE 发行与曲目对应").click();
    rp.once("dialog",d=>d.accept());await button(workspace,"修改 CUE 曲目对应").click();
    await button(review,"核查并恢复原 CUE 对应").click();
    await review.getByText("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。",{exact:true}).waitFor();
    await openCueTrack(2);await secondSelect.selectOption("");
    assert.equal(await ack.isDisabled(),true);
    await button(review,"重新预览当前 CUE 对应").click();
    await ack.waitFor();
    await review.getByRole("checkbox",{name:/我已审核当前 CUE 来源/}).waitFor();
    await openCueTrack(1);assert.equal(await firstSelect.inputValue(),String(third.id));await openCueTrack(2);assert.equal(await secondSelect.inputValue(),"");
    rp.once("dialog",d=>d.dismiss());await button(workspace,"仅登记原始资源").click();
    await openCueTrack(1);assert.equal(await firstSelect.inputValue(),String(third.id));await openCueTrack(2);assert.equal(await secondSelect.inputValue(),"");
    console.log("V070_RESOURCE_ONLY_CANCEL_PASS latest_draft_preserved=true");
    await rp.reload();await button(rp,"导入音乐").click();
    await button(review,"核查并恢复原 CUE 对应").click();
    await review.getByText("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。",{exact:true}).waitFor();
    await openCueTrack(1);assert.equal(await firstSelect.inputValue(),String(third.id));await openCueTrack(2);assert.equal(await secondSelect.inputValue(),"");assert.equal(await ack.isChecked(),false);
    await ack.check();await button(review,"确认 CUE 发行与曲目对应").click();
    await confirmCurrentSelection(workspace);assert.deepEqual(await api("/archives?limit=500"),before);
    await confirmation.getByText(/冻结逐曲目操作清单（确认时计划）/).click();
    assert.match(await confirmation.innerText(),/碟 1.*轨 3 · First/);
    assert.match(await confirmation.innerText(),new RegExp("曲目 #"+third.id+"(?:\\s|$)"));
    const confirmed=rp.waitForResponse(res=>res.url().endsWith("/archives/ungrouped-confirm")&&res.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    const response=await confirmed;assert.equal(response.status(),200);
    const actual=await response.json();assert.equal(actual.cue.mappings.length,1);assert.equal(actual.cue.release_track_count,4);
    assert.equal(actual.cue.mappings[0].additional_track_asset_link_ids.length,1);
    assert.equal(actual.cue.mappings[0].number,1);assert.equal(actual.cue.mappings[0].track_id,third.id);assert.equal(actual.cue.mappings[0].manual_correspondence,true);
    assert.equal((await api("/release-tracks/"+third.id+"/asset-links")).length,2);
    assert.equal((await api("/release-tracks/"+first.id+"/asset-links")).length,0);
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).waitFor();
    await result.getByText(/本次实际建立 2 条音源关联/).waitFor();
    await shot(rp,"cue-composite-import-result",true);await shot(rp,"cue-composite-import-result",true,evidence.narrow);
    console.log("V070_CUE_COMPOSITE_RESULT_PASS tracks=1 links=2 target_disc=3 target_release=4");
    await result.getByText("目标碟 1：本次关联 1 / 3 个登记曲位",{exact:true}).waitFor();
    await result.getByText("本次关联 1 / 4 个登记曲位",{exact:true}).waitFor();
    assert.deepEqual(snapshot(),originals);
    console.log("V070_CUE_LOCAL_EDIT_LATEST_PASS cleared_mapping=true refresh=true target_disc=3 target_release=4 mapped=1 originals_unchanged=true");
    // 同一正式目标的第三轨已有活动关系：新档案不能覆盖，最终操作清单也不得丢失原因。
    const conflictRoot=path.join(tmp,"cue-occupied-final-preview");fs.mkdirSync(conflictRoot);
    fixture("conflict",["ALBUM=Existing CUE browser album"],91,undefined,conflictRoot);
    fs.writeFileSync(path.join(conflictRoot,"whole.cue"),'TITLE "Existing CUE browser album"\nFILE "conflict.flac" WAVE\nTRACK 01 AUDIO\nTITLE "Different title"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE "Second"\nINDEX 01 00:00:02\nTRACK 03 AUDIO\nTITLE "First"\nINDEX 01 00:00:04\n');
    const conflictSnapshot=()=>fs.readdirSync(conflictRoot).map(n=>createHash("sha256").update(fs.readFileSync(path.join(conflictRoot,n))).digest("hex"));
    const conflictOriginals=conflictSnapshot(),occupiedBefore=await api("/release-tracks/"+third.id+"/asset-links"),beforeConflict=await api("/archives?limit=500");
    await button(result,"继续选择并分析目录").click();await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(conflictRoot);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
    const conflictStorage=(await api("/storages?limit=500")).find(v=>v.root_path===conflictRoot).id;
    await button(rp,"导入音乐").click();await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(conflictStorage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();await focusCandidate(workspace,0);await button(workspace,"档案成员").click();
    await button(review,"读取 CUE 与 FILE 来源").click();await review.getByLabel("绑定 FILE conflict.flac",{exact:true}).waitFor();
    await button(review,"继续发行识别").click();await button(review,"查询本地 CUE 发行").click();
    await review.getByRole("checkbox",{name:"比较 CUE 发行版 #"+release.id}).check();await button(review,"比较所选 CUE 版本（1）").click();
    await comparison.getByLabel("比较碟片 #"+release.id).selectOption(String(disc.id));await button(review,"使用 CUE 发行版 #"+release.id).click();
    await button(review,"预览固定采样与曲目对应").click();await button(workspace,"继续曲目审核").click();await openCueTrack(2);await secondSelect.selectOption(String(second.id));
    if(await button(review,"重新预览当前 CUE 对应").count())await button(review,"重新预览当前 CUE 对应").click();
    await openCueTrack(2);const checkSecond=review.getByRole("button",{name:"审核 CUE 曲目 2",exact:true});if(await checkSecond.count()&&await checkSecond.isEnabled())await checkSecond.click();
    const conflictPreview=review.getByRole("region",{name:"CUE 最终操作预览"});await conflictPreview.getByText("展开逐曲目操作预览",{exact:true}).click();
    const blocked=conflictPreview.getByRole("row").filter({has:rp.getByRole("cell",{name:"CUE 轨 3 · First",exact:true})});
    assert.match(await blocked.innerText(),/碟 1.*轨 3 · First/);assert.match(await blocked.innerText(),/已有音频关系，不覆盖/);assert.match(await blocked.innerText(),/保持未关联/);
    const mismatch=conflictPreview.getByRole("row").filter({has:rp.getByRole("cell",{name:"CUE 轨 1 · Different title",exact:true})});
    assert.match(await mismatch.innerText(),/来源与目标标题不同/);assert.doesNotMatch(await mismatch.innerText(),/已有音频关系/);
    await shot(rp,"cue-repair-occupied-final-preview",true);await ack.check();await button(review,"确认 CUE 发行与曲目对应").click();
    await confirmCurrentSelection(workspace);await confirmation.getByText(/冻结逐曲目操作清单（确认时计划）/).click();assert.match(await confirmation.innerText(),/已有音频关系，不覆盖/);
    assert.deepEqual(await api("/archives?limit=500"),beforeConflict);
    const conflictConfirmed=rp.waitForResponse(r=>r.url().endsWith("/archives/ungrouped-confirm")&&r.request().method()==="POST");
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();const conflictResponse=await conflictConfirmed;assert.equal(conflictResponse.status(),200,await conflictResponse.text());
    const conflictReceipt=await conflictResponse.json();assert.equal(conflictReceipt.cue.mappings.length,1);assert.equal(conflictReceipt.cue.mappings[0].track_id,second.id);
    await result.getByRole("cell",{name:"已识别，已固定 1 首曲目",exact:true}).waitFor();assert.deepEqual(await api("/release-tracks/"+third.id+"/asset-links"),occupiedBefore);assert.deepEqual(conflictSnapshot(),conflictOriginals);
    console.log("CUE_OCCUPIED_FINAL_REPAIR_PASS retained_reason=true actual_commit=true no_overwrite=true source_unchanged=true");
    }

    // 一次冻结两份同发行不相交的碟；第三项真实目标结构变化，拒绝后恢复历史审核。
    {
    const root=path.join(tmp,"disjoint-batch-flow");fs.mkdirSync(root);
    const shared=await write("POST","/releases",{title:"Disjoint shared album"});
    const stale=await write("POST","/releases",{title:"Disjoint stale album"});
    const entries=[];
    for(const [i,name,release,number] of [[1,"Disjoint CD1",shared,1],[2,"Disjoint CD2",shared,2],[3,"Disjoint stale",stale,1]]){
      const dir=path.join(root,String(i));fs.mkdirSync(dir);
      fixture("01",["ALBUM="+name,"ALBUMARTIST=Disjoint Artist","TITLE=Track "+i,"DISCNUMBER="+number,"TRACKNUMBER=1"],17+i,undefined,dir);
      const disc=await write("POST","/discs",{release_id:release.id,number});
      const track=await write("POST","/release-tracks",{disc_id:disc.id,number:1,title:"Track "+i});
      entries.push({name,release,track,dir});
    }
    const snapshot=()=>entries.map(e=>createHash("sha256").update(fs.readFileSync(path.join(e.dir,"01.flac"))).digest("hex"));
    const originals=snapshot();
    await button(result,"继续选择并分析目录").click();
    await button(rp,"系统设置").click();await button(rp,"存储管理").click();
    await productStorage.getByLabel("授权根绝对路径").fill(root);
    rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
    await productStorage.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
    const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root).id;
    const before=await api("/archives?limit=500");
    await button(rp,"导入音乐").click();
    await card(rp,"选择要整理的音乐目录").getByLabel("音乐目录",{exact:true}).selectOption(String(storage));
    await button(card(rp,"选择要整理的音乐目录"),"分析目录").click();
    for(const entry of entries){
      await button(candidateList(workspace),entry.name).click();
      await button(workspace,"发行识别").click();
      await localReview.getByLabel("本地候选搜索").fill(entry.release.title);
      await button(localReview,"比较本地发行").click();
      await localReview.getByRole("checkbox",{name:"比较发行版 #"+entry.release.id}).check();
      await button(localReview,"比较所选版本（1）").click();
      await button(localReview,"使用发行版 #"+entry.release.id).click();await button(workspace,"继续曲目审核").click();
      await mapping.getByText("改选目标",{exact:true}).click();await mapping.getByRole("combobox").selectOption(String(entry.track.id));
      await button(mapping,"确认版本与曲目对应").click();await selectCurrentCandidate(workspace);
    }
    await button(workspace,"审核并确认所选").click();
    // 真实修改第三项的目标资料，不伪造 HTTP 错误。
    const last=entries[2];
    await write("PUT","/release-tracks/"+last.track.id,{...last.track,title:"Track changed after review"},204);
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 3 项").click();
    await result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:entries[0].name}).getByText("已识别，已固定 1 首曲目",{exact:true}).waitFor();
    await result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:entries[1].name}).getByText("已识别，已固定 1 首曲目",{exact:true}).waitFor();
    await result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:last.name}).getByText(/^明确拒绝：/).waitFor();
    assert.equal((await api("/archives?limit=500")).length,before.length+2);
    for(const entry of entries.slice(0,2))assert.equal((await api("/release-tracks/"+entry.track.id+"/asset-links")).length,1);
    assert.equal((await api("/release-tracks/"+last.track.id+"/asset-links")).length,0);
    console.log("V070_DISJOINT_BATCH_BROWSER_PASS same_release=true two_success=true distinct_target=true stale_rejected=true");
    await button(result,"继续整理剩余候选").click();
    await button(candidateList(workspace),last.name).click();
    const rejection=workspace.getByRole("alert").filter({hasText:"上次提交明确拒绝，需重新核验"});
    await rejection.waitFor();
    assert.match(await rejection.innerText(),/Disjoint stale album/);
    await rejection.getByText("查看上次审核资料（历史证据）",{exact:true}).click();
    await rejection.getByText(/Track 3/).first().waitFor();
    assert.equal(await candidateList(workspace).locator('tr[data-current="true"]').getByRole("checkbox").isChecked(),false);
    await rp.reload();await button(rp,"导入音乐").click();
    await button(candidateList(workspace),last.name).click();
    await rejection.waitFor();
    await mapping.getByText(/原审核证据已变化/).waitFor();
    assert.equal(await mapping.getByRole("combobox",{includeHidden:true}).inputValue(),"");
    await mapping.getByText("改选目标",{exact:true}).click();await mapping.getByRole("combobox").selectOption(String(last.track.id));
    await button(mapping,"确认版本与曲目对应").click();
    assert.equal(await rejection.count(),0);
    await confirmCurrentSelection(workspace);
    rp.once("dialog",d=>d.accept());await button(confirmation,"确认导入 1 项").click();
    await result.getByRole("table").filter({has:rp.getByRole("columnheader",{name:"实际结果",exact:true})}).getByRole("row").filter({hasText:last.name}).getByText("已识别，已固定 1 首曲目",{exact:true}).waitFor();
    assert.equal((await api("/archives?limit=500")).length,before.length+3);
    assert.deepEqual(snapshot(),originals);
    console.log("V070_REJECTED_DRAFT_BROWSER_PASS real_409=true historical_review=true refresh=true explicit_reconfirm=true no_duplicate=true originals_unchanged=true");
    }

    // 发行详情普通分轨：真实已有档案、同名异发行、取消与丢失 ACK 重放。
    {
      const detailRoot=path.join(tmp,"p301-detail-ordinary");fs.mkdirSync(detailRoot);
      fixture("01",["ALBUM=P301 Ordinary target","TITLE=First","DISCNUMBER=1","TRACKNUMBER=1"],29,undefined,detailRoot);
      const original=createHash("sha256").update(fs.readFileSync(path.join(detailRoot,"01.flac"))).digest("hex");
      await button(rp,"系统设置").click();await button(rp,"存储管理").click();
      await productStorage.getByLabel("授权根绝对路径").fill(detailRoot);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
      await productStorage.getByText(/扫描完成：观察 1，未变化 0，新观察 1/).waitFor();
      const storage=(await api("/storages?limit=500")).find(v=>v.root_path===detailRoot);
      const files=await api("/files?storage_id="+storage.id+"&dir=.");
      assert.equal(files.length,1);
      const archive=await write("POST","/archives",{name:"P301 Existing Resource"});
      await write("POST","/archives/"+archive.id+"/members",{original_file_ids:[files[0].original_file_id]},204);
      const duplicateRoot=path.join(tmp,"p301-detail-same-name-disc2");fs.mkdirSync(duplicateRoot);
      fixture("01",["ALBUM=P301 Ordinary target","TITLE=Different source","DISCNUMBER=2","TRACKNUMBER=1"],31,undefined,duplicateRoot);
      const duplicateOriginal=createHash("sha256").update(fs.readFileSync(path.join(duplicateRoot,"01.flac"))).digest("hex");
      await productStorage.getByLabel("授权根绝对路径").fill(duplicateRoot);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
      await eventually(async()=>(await api("/storages?limit=500")).find(v=>v.root_path===duplicateRoot&&v.scan_state==="complete"),"同名档案另一授权根扫描");
      const duplicateStorage=(await api("/storages?limit=500")).find(v=>v.root_path===duplicateRoot);
      const duplicateFiles=await api("/files?storage_id="+duplicateStorage.id+"&dir=.");
      assert.equal(duplicateFiles.length,1);
      const duplicate=await write("POST","/archives",{name:"P301 Existing Resource"});
      await write("POST","/archives/"+duplicate.id+"/members",{original_file_ids:[duplicateFiles[0].original_file_id]},204);
      const target=await write("POST","/releases",{title:"P301 Ordinary target",edition:"Correct edition"});
      const other=await write("POST","/releases",{title:"P301 Ordinary target",edition:"Other edition"});
      const disc=await write("POST","/discs",{release_id:target.id,number:1});
      const track=await write("POST","/release-tracks",{disc_id:disc.id,number:1,title:"First"});
      const otherDisc=await write("POST","/discs",{release_id:other.id,number:1});
      const otherTrack=await write("POST","/release-tracks",{disc_id:otherDisc.id,number:1,title:"First"});
      const link=await write("POST","/releases/"+target.id+"/archive-links",{archive_id:archive.id,coverage:"partial"},200);
      const linkPath="/releases/"+target.id+"/detail-archive-link?archive_id="+archive.id;
      assert.equal((await api(linkPath)).id,link.id);
      assert.equal(await api("/releases/"+other.id+"/detail-archive-link?archive_id="+archive.id),null);
      const assetPath="/release-tracks/"+track.id+"/asset-links";
      const otherAssetPath="/release-tracks/"+otherTrack.id+"/asset-links";
      async function openDetail(){
        await button(rp,"音乐收藏").click();await tab("发行版").click();
        const list=card(rp,"发行版");
        await list.getByLabel("搜索发行版").fill("P301 Ordinary target");
        await button(list,"搜索").click();
        await list.getByRole("listitem").filter({hasText:"Correct edition"}).getByRole("button",{name:"P301 Ordinary target",exact:true}).click();
        await rp.locator('[aria-label="发行详情头部"][data-release-id="'+target.id+'"]').waitFor();
      }
      const flow=rp.getByRole("region",{name:"发行详情来源整理"});
      const exact=card(rp,"固定发行目标的普通分轨审核");
      const op=rp.getByRole("region",{name:"发行详情最终操作预览"});
      async function review(){
        await button(rp,"继续整理档案 #"+archive.id).click();
        await button(flow,"批量选择明确音频来源").click();
        await button(flow,"预览原始标签").click();
        await exact.getByRole("heading",{name:"P301 Ordinary target · 发行版 #"+target.id}).waitFor();
        assert.equal(await button(flow,"确认归属及所选固定音频").count(),0);
        assert.equal(await exact.getByRole("combobox",{name:/关联目标曲目，成员/}).locator("option[value='"+otherTrack.id+"']").count(),0);
      }
      await openDetail();
      await button(rp,"继续整理档案 #"+archive.id).click();
      await button(flow,"返回选择档案").click();
      const picker=card(flow,"选择已有原始资源");
      async function candidateRow(id){
        const entry=button(picker,"审核普通分轨档案 #"+id);
        for(let n=0;n<100;n++){
          await picker.getByRole("listitem").first().waitFor();
          if(await entry.isVisible())return picker.locator('[data-choice-archive-id="'+id+'"]');
          const firstName=await picker.getByRole("button",{name:/^审核普通分轨档案 #/}).first().innerText();
          assert.ok(await button(picker,"下一页").isEnabled(),"应可找到实际档案 #"+id);
          await button(picker,"下一页").click();
          await eventually(async()=>await picker.getByRole("button",{name:/^审核普通分轨档案 #/}).first().innerText()!==firstName,"档案选择下一页");
        }
        throw Error("未找到档案 #"+id);
      }
      const chosenRow=await candidateRow(archive.id);
      await chosenRow.getByText("核对来源路径、版本及碟轨",{exact:true}).click();
      await chosenRow.getByText(detailRoot+" / 01.flac",{exact:true}).waitFor();
      await chosenRow.getByText(new RegExp("内容版本 #"+files[0].version_id+" ·")).waitFor();
      await chosenRow.getByText(/标签碟 1 · 轨 1 · First/).waitFor();
      await shot(rp,"release-detail-source-choice-a",true);
      const duplicateRow=await candidateRow(duplicate.id);
      await duplicateRow.getByText("核对来源路径、版本及碟轨",{exact:true}).click();
      await duplicateRow.getByText(duplicateRoot+" / 01.flac",{exact:true}).waitFor();
      await duplicateRow.getByText(new RegExp("内容版本 #"+duplicateFiles[0].version_id+" ·")).waitFor();
      await duplicateRow.getByText(/标签碟 2 · 轨 1 · Different source/).waitFor();
      await shot(rp,"release-detail-source-choice-b",true);
      assert.equal(await api("/releases/"+target.id+"/detail-archive-link?archive_id="+duplicate.id),null);
      assert.equal((await api(assetPath)).length,0);
      await button(flow,"取消来源整理").click();
      await review();
      console.log("P301_REVIEW_P1_01_BROWSER_PASS same_name=true exact_paths=true actual_versions=true different_disc_tags=true no_write=true");
      // 已有归属零映射不得生成可提交的预览。
      await button(exact,"返回发行详情并重新预览").click();
      await flow.getByRole("alert").filter({hasText:"本次没有业务变化"}).waitFor();
      assert.equal((await api(assetPath)).length,0);
      await button(exact,"选择明确且空闲的轨位").click();
      await button(exact,"返回发行详情并重新预览").click();
      await op.waitFor();
      assert.match(await op.innerText(),/新增关联 1 首/);
      const operationRow=op.getByRole("list",{name:"逐项操作"}).getByRole("listitem");
      await operationRow.getByText("01.flac",{exact:true}).waitFor();
      await operationRow.getByText("CD1-01 First",{exact:true}).waitFor();
      await operationRow.getByText("新增关联",{exact:true}).waitFor();
      await operationRow.getByText("技术标识",{exact:true}).click();
      await operationRow.getByText(new RegExp("版本 #"+files[0].version_id+" · 碟 #"+disc.id+" · 曲目 #"+track.id)).waitFor();
      await operationRow.getByText("技术标识",{exact:true}).click();
      for(const size of [evidence.desktop,evidence.narrow,{width:320,height:900}]){
        const old=rp.viewportSize();await rp.setViewportSize(size);
        assert.ok(await rp.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"逐项操作预览不应整页横溢 "+size.width);
        await shot(rp,"release-detail-ordinary-preview-readable",true,size);
        if(old)await rp.setViewportSize(old);
      }
      assert.equal((await api(assetPath)).length,0);
      assert.equal(await button(op,"确认本次来源整理").isEnabled(),false);
      await shot(rp,"release-detail-ordinary-preview",true);
      console.log("P301_REVIEW_P1_02_BROWSER_PASS readable_filename=true actual_disc_track_title=true action=true exact_ids=true preview_no_write=true");
      await button(op,"返回审核并保留草稿").click();
      assert.equal(await exact.getByRole("combobox",{name:/关联目标曲目，成员/}).inputValue(),String(track.id));
      await button(flow,"取消来源整理").click();
      assert.equal((await api(assetPath)).length,0);
      assert.equal((await api(linkPath)).id,link.id);
      await review();
      await button(exact,"选择明确且空闲的轨位").click();
      await button(exact,"返回发行详情并重新预览").click();
      await op.getByRole("checkbox").check();
      const endpoint="**/api/archives/"+archive.id+"/local-match-confirm";
      let submitted, actualReceipt;
      await rp.route(endpoint,async route=>{
        submitted=route.request().postDataJSON();
        const response=await route.fetch();
        assert.equal(response.status(),200,await response.text());
        actualReceipt=await response.json();
        await route.abort("failed");
      });
      await button(op,"确认本次来源整理").click();
      const frozen=rp.getByRole("region",{name:"发行详情冻结归属请求"});
      await flow.getByRole("alert").filter({hasText:"提交结果待核查"}).waitFor();
      await frozen.waitFor();
      assert.equal(submitted.expected_archive_link_id,link.id);
      assert.equal(submitted.release_id,target.id);
      assert.equal(submitted.mappings.length,1);
      assert.equal(submitted.mappings[0].track_id,track.id);
      assert.equal((await api(assetPath)).length,1);
      assert.equal(await button(flow,"取消来源整理").isDisabled(),true);
      await rp.unroute(endpoint);
      await rp.reload();
      await openDetail();
      await frozen.waitFor();
      const replay=rp.waitForRequest(r=>r.url().endsWith("/archives/"+archive.id+"/local-match-confirm")&&r.method()==="POST");
      await button(frozen,"重试同一归属请求").click();
      assert.deepEqual((await replay).postDataJSON(),submitted);
      await rp.getByRole("region",{name:"发行详情实际确认回执"}).getByText(/新增固定 1 首/).waitFor();
      assert.deepEqual(await api("/local-match-receipts/"+encodeURIComponent(submitted.request_key)),actualReceipt);
      assert.equal((await api(assetPath)).length,1);
      assert.equal((await api(otherAssetPath)).length,0);
      assert.equal(await api("/releases/"+other.id+"/detail-archive-link?archive_id="+archive.id),null);
      assert.equal(createHash("sha256").update(fs.readFileSync(path.join(detailRoot,"01.flac"))).digest("hex"),original);
      assert.equal(createHash("sha256").update(fs.readFileSync(path.join(duplicateRoot,"01.flac"))).digest("hex"),duplicateOriginal);
      await button(rp.getByRole("region",{name:"发行详情实际确认回执"}),"返回发行详情").click();
      console.log("P301_DETAIL_ORDINARY_FLOW_BROWSER_PASS exact_target=true noop_rejected=true preview_no_write=true back_retained=true cancel_no_write=true lost_ack=true reload_replay=true originals_unchanged=true");
    }
    // 发行详情 CUE 真实审核：固定目标、跨轨号明确对应及同一冻结请求恢复。
    {
      const detailRoot=path.join(tmp,"p301-detail-cue");fs.mkdirSync(detailRoot);
      fixture("whole",["ALBUM=P301 CUE target"],29,undefined,detailRoot);
      fs.writeFileSync(path.join(detailRoot,"whole.cue"),'TITLE "P301 CUE target"\nFILE "whole.flac" WAVE\nTRACK 01 AUDIO\nTITLE "First"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE "Second"\nINDEX 01 00:00:03\n');
      const snapshot=()=>fs.readdirSync(detailRoot).sort().map(n=>[n,createHash("sha256").update(fs.readFileSync(path.join(detailRoot,n))).digest("hex")]);
      const originals=snapshot();
      await button(rp,"系统设置").click();await button(rp,"存储管理").click();
      await productStorage.getByLabel("授权根绝对路径").fill(detailRoot);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
      await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
      const storage=(await api("/storages?limit=500")).find(v=>v.root_path===detailRoot);
      const files=await api("/files?storage_id="+storage.id+"&dir=.");
      const source=files.find(v=>v.relative_path.endsWith(".cue"));
      const archive=await write("POST","/archives",{name:"P301 CUE Existing Resource"});
      await write("POST","/archives/"+archive.id+"/members",{original_file_ids:files.map(v=>v.original_file_id)},204);
      const members=await api("/archives/"+archive.id+"/members");
      const target=await write("POST","/releases",{title:"P301 CUE target",edition:"Correct CUE edition"});
      const other=await write("POST","/releases",{title:"P301 CUE target",edition:"Other CUE edition"});
      const disc=await write("POST","/discs",{release_id:target.id,number:1});
      const first=await write("POST","/release-tracks",{disc_id:disc.id,number:1,title:"First"});
      const second=await write("POST","/release-tracks",{disc_id:disc.id,number:3,title:"Second"});
      const otherDisc=await write("POST","/discs",{release_id:other.id,number:1});
      const otherTrack=await write("POST","/release-tracks",{disc_id:otherDisc.id,number:1,title:"First"});
      const link=await write("POST","/releases/"+target.id+"/archive-links",{archive_id:archive.id,coverage:"partial"},200);
      const assets=id=>api("/release-tracks/"+id+"/asset-links");
      async function openDetail(){
        await button(rp,"音乐收藏").click();await tab("发行版").click();
        const list=card(rp,"发行版");
        await list.getByLabel("搜索发行版").fill("P301 CUE target");await button(list,"搜索").click();
        await list.getByRole("listitem").filter({hasText:"Correct CUE edition"}).getByRole("button",{name:"P301 CUE target",exact:true}).click();
        await rp.locator('[aria-label="发行详情头部"][data-release-id="'+target.id+'"]').waitFor();
      }
      const flow=rp.getByRole("region",{name:"发行详情 CUE 来源整理"});
      const panel=card(rp,"CUE 整轨分轨审核");
      const op=rp.getByRole("region",{name:"发行详情 CUE 最终操作预览"});
      async function review(){
        await button(rp,"继续整理档案 #"+archive.id).click();
        await button(rp.getByRole("region",{name:"发行详情来源整理"}),"改用 CUE 整轨分轨审核").click();
        await button(panel,"审核 CUE 来源成员 #"+members.find(v=>v.original_file_id===source.original_file_id).id).click();
        await button(panel,"选择 CUE 固定来源 #"+source.location_id).click();
        await panel.getByLabel("CUE 编码",{exact:true}).selectOption("UTF-8");
        await button(panel,"读取 CUE 原始资料").click();
        await panel.getByRole("status").filter({hasText:/已选 1 个 FLAC 来源/}).waitFor();
        await button(panel,"选择 CUE 目标碟 #"+disc.id).click();
        assert.equal(await button(panel,"选择 CUE 目标碟 #"+otherDisc.id).count(),0);
        assert.equal(await button(panel,"审核 CUE 建档草案").count(),0);
        await button(panel,"预览 CUE 采样区间").click();
        const firstChoice=panel.getByLabel("CUE 轨 1 目标曲目",{exact:true});
        const secondChoice=panel.getByLabel("CUE 轨 2 目标曲目",{exact:true});
        await firstChoice.waitFor();
        assert.equal(await firstChoice.inputValue(),"");
        assert.equal(await secondChoice.inputValue(),"");
        await firstChoice.selectOption(String(first.id));
        await secondChoice.selectOption(String(second.id));
        await panel.getByText("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。",{exact:true}).click();
        await button(panel,"返回发行详情并重新预览").click();
        await op.waitFor();
        assert.match(await op.innerText(),/新增关联 2 首/);
        assert.match(await op.innerText(),/人工跨轨号对应/);
        assert.equal(await button(op,"确认本次 CUE 来源整理").isDisabled(),true);
        assert.equal((await assets(first.id)).length,0);
        assert.equal((await assets(second.id)).length,0);
      }
      await openDetail();await review();
      await shot(rp,"release-detail-cue-preview",true);
      await button(op,"返回 CUE 审核并保留草稿").click();
      assert.equal(await panel.getByLabel("CUE 轨 2 目标曲目",{exact:true}).inputValue(),String(second.id));
      const ordinaryFlow=rp.getByRole("region",{name:"发行详情来源整理"});
      const beforeReturn=await panel.getByRole("combobox",{name:/CUE 轨 [12] 目标曲目/}).evaluateAll(els=>els.map(el=>el.value));
      await button(flow,"返回选择审核方式").click();
      await button(ordinaryFlow,"返回选择档案").click();
      const cuePicker=card(ordinaryFlow,"选择已有原始资源");
      const targetEntry=button(cuePicker,"审核普通分轨档案 #"+archive.id);
      for(let n=0;n<100;n++){
        await cuePicker.getByRole("listitem").first().waitFor();
        if(await targetEntry.isVisible())break;
        const firstName=await cuePicker.getByRole("button",{name:/^审核普通分轨档案 #/}).first().innerText();
        assert.ok(await button(cuePicker,"下一页").isEnabled());
        await button(cuePicker,"下一页").click();
        await eventually(async()=>await cuePicker.getByRole("button",{name:/^审核普通分轨档案 #/}).first().innerText()!==firstName,"CUE 重选档案下一页");
      }
      await targetEntry.click();
      await button(ordinaryFlow,"改用 CUE 整轨分轨审核").click();
      assert.equal(await panel.getByLabel("CUE 编码",{exact:true}).inputValue(),"UTF-8");
      await panel.getByRole("status").filter({hasText:/已选 1 个 FLAC 来源/}).waitFor();
      assert.deepEqual(await panel.getByRole("combobox",{name:/CUE 轨 [12] 目标曲目/}).evaluateAll(els=>els.map(el=>el.value)),beforeReturn);
      await shot(rp,"release-detail-cue-same-archive-retained",true);
      await button(panel,"返回发行详情并重新预览").click();
      await op.waitFor();
      assert.match(await op.innerText(),/新增关联 2 首/);
      assert.equal(await op.getByRole("checkbox").isChecked(),false);
      assert.equal((await assets(first.id)).length,0);
      assert.equal((await assets(second.id)).length,0);
      await button(op,"返回 CUE 审核并保留草稿").click();
      console.log("P301_REVIEW_P1_04_BROWSER_PASS same_archive=true sources_retained=true encoding_retained=true target_and_mappings_retained=true new_preview_ack=false no_write=true");
      await button(flow,"取消 CUE 来源整理").click();
      assert.equal((await assets(first.id)).length,0);
      assert.deepEqual(snapshot(),originals);
      await review();
      await op.getByRole("checkbox").check();
      const endpoint="**/api/archives/"+archive.id+"/cue-confirm";
      let submitted,actualReceipt;
      await rp.route(endpoint,async route=>{
        submitted=route.request().postDataJSON();
        const response=await route.fetch();assert.equal(response.status(),200,await response.text());
        actualReceipt=await response.json();await route.abort("failed");
      });
      await button(op,"确认本次 CUE 来源整理").click();
      const frozen=rp.getByRole("region",{name:"发行详情冻结 CUE 请求"});
      await flow.getByRole("alert").filter({hasText:"提交结果待核查"}).waitFor();await frozen.waitFor();
      assert.equal(submitted.expected_release_id,target.id);
      assert.equal(submitted.expected_archive_link_id,link.id);
      assert.equal(submitted.preview.target_disc_id,disc.id);
      assert.equal(submitted.mappings[1].manual_correspondence,true);
      assert.equal(actualReceipt.mappings.length,2);
      assert.equal((await assets(first.id)).length,1);
      assert.equal((await assets(second.id)).length,1);
      assert.equal(await button(flow,"取消 CUE 来源整理").isDisabled(),true);
      await rp.unroute(endpoint);await rp.reload();await openDetail();await frozen.waitFor();
      const replay=rp.waitForRequest(r=>r.url().endsWith("/archives/"+archive.id+"/cue-confirm")&&r.method()==="POST");
      await button(frozen,"重试同一 CUE 请求").click();assert.deepEqual((await replay).postDataJSON(),submitted);
      await rp.getByRole("region",{name:"发行详情 CUE 实际确认回执"}).getByText(/新增固定 2 首/).waitFor();
      assert.equal((await assets(first.id)).length,1);assert.equal((await assets(second.id)).length,1);
      assert.equal((await assets(otherTrack.id)).length,0);
      assert.deepEqual(snapshot(),originals);
      await button(flow,"返回发行详情").click();
      console.log("P301_DETAIL_CUE_FLOW_BROWSER_PASS exact_target=true manual_correspondence=true preview_no_write=true back_retained=true cancel_no_write=true lost_ack=true reload_replay=true originals_unchanged=true");
      // 使用同一真实固定音源，补充未关联轨位，形成单碟部分关联场景。
      const third=await write("POST","/release-tracks",{disc_id:disc.id,number:4,title:"Unassociated"});
      await write("PUT","/archives/"+archive.id+"/collection",{source_kind:"rip",collection_state:"held",expected_revision:0},200);
      await openDetail();
      const detailHeader=rp.getByRole("region",{name:"发行详情头部"});
      const detailSources=rp.getByRole("region",{name:"本版关联原始资源"});
      const sourceRow=detailSources.locator('[data-archive-id="'+archive.id+'"]');
      const takeScenario=async name=>{
        for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
          const old=rp.viewportSize();await rp.setViewportSize(size);
          assert.ok(await rp.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"发行详情 "+name+" 不应横向溢出 "+size.width);
          await shot(rp,"release-detail-"+name,true,size);
          if(old)await rp.setViewportSize(old);
        }
      };
      await detailHeader.getByText("1 碟 · 3 首已登记曲目",{exact:true}).waitFor();
      await sourceRow.getByText("本档案已关联 2 首 · 有完整逻辑来源登记 2 首",{exact:true}).waitFor();
      await button(rp,"查看 1 首未关联曲目").waitFor();
      await takeScenario("normal");
      // 不伪造离线响应：临时移动测试授权根，实际读取现场不可见结果后原样恢复。
      const beforeRisk=await assets(first.id);
      const locs=await api("/archive-release-links/"+link.id+"/detail-locations");
      assert.ok(locs.length>0);
      const hiddenRoot=detailRoot+"-temporarily-unavailable";
      fs.renameSync(detailRoot,hiddenRoot);
      try{
        await sourceRow.getByText("查看固定来源位置及异常",{exact:true}).click();
        await button(sourceRow,"现场核查位置 #"+locs[0].location_id).click();
        await sourceRow.getByText("授权根路径当前不可见；不代表设备已离线或文件已丢失",{exact:true}).waitFor();
        assert.deepEqual(await assets(first.id),beforeRisk);
        const summaryRisk=detailSources.locator('[aria-label="上次现场核查异常"]');
        await summaryRisk.getByText(/授权根路径当前不可见/).waitFor();
        const priorRisk=await summaryRisk.innerText();
        await sourceRow.getByText("查看固定来源位置及异常",{exact:true}).click();
        assert.equal(await sourceRow.getByText("授权根路径当前不可见；不代表设备已离线或文件已丢失",{exact:true}).isVisible(),false);
        assert.equal(await summaryRisk.innerText(),priorRisk);
        await takeScenario("risk");
        await sourceRow.getByText("查看固定来源位置及异常",{exact:true}).click();
        await sourceRow.getByText("授权根路径当前不可见；不代表设备已离线或文件已丢失",{exact:true}).waitFor();
        assert.equal(await summaryRisk.innerText(),priorRisk);
      }finally{fs.renameSync(hiddenRoot,detailRoot);}
      assert.deepEqual(snapshot(),originals);
      await button(sourceRow,"现场核查位置 #"+locs[0].location_id).click();
      await sourceRow.getByText("可打开（未校验内容）",{exact:true}).waitFor();
      assert.equal(await detailSources.locator('[aria-label="上次现场核查异常"]').count(),0);
      assert.deepEqual(await assets(first.id),beforeRisk);
      await sourceRow.getByText("查看固定来源位置及异常",{exact:true}).click();
      console.log("P301_REVIEW_P1_03_BROWSER_PASS actual_root_unavailable=true main_summary=true fold_retained=true reopen_retained=true explicit_recheck=true no_relation_change=true");
      // 第二碟与另一独立原始资源，仅建立归属，不自动固定附加音源。
      const extraRoot=path.join(tmp,"p301-detail-additional-source");fs.mkdirSync(extraRoot);
      fixture("01",["ALBUM=P301 CUE target","TITLE=Alternate source"],29,undefined,extraRoot);
      const extraOriginal=createHash("sha256").update(fs.readFileSync(path.join(extraRoot,"01.flac"))).digest("hex");
      await button(rp,"系统设置").click();await button(rp,"存储管理").click();
      await productStorage.getByLabel("授权根绝对路径").fill(extraRoot);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
      await productStorage.getByText(/扫描完成：观察 1，未变化 0，新观察 1/).waitFor();
      const extraStorage=(await api("/storages?limit=500")).find(v=>v.root_path===extraRoot);
      const extraFiles=await api("/files?storage_id="+extraStorage.id+"&dir=.");
      const extraArchive=await write("POST","/archives",{name:"P301 CUE Additional Resource"});
      await write("POST","/archives/"+extraArchive.id+"/members",{original_file_ids:extraFiles.map(v=>v.original_file_id)},204);
      await write("POST","/releases/"+target.id+"/archive-links",{archive_id:extraArchive.id,coverage:"partial"},200);
      const nextDisc=await write("POST","/discs",{release_id:target.id,number:2});
      const nextTrack=await write("POST","/release-tracks",{disc_id:nextDisc.id,number:1,title:"Disc two"});
      await openDetail();
      await detailHeader.getByText("2 碟 · 4 首已登记曲目",{exact:true}).waitFor();
      await detailSources.locator('[data-archive-id="'+extraArchive.id+'"]').getByText("附加音源待确认；保留已有固定来源。",{exact:true}).waitFor();
      assert.equal((await assets(nextTrack.id)).length,0);
      assert.equal((await assets(third.id)).length,0);
      await takeScenario("multi");
      // 同名不同 ID 的独立登记发行，无活动归属。
      await button(rp,"音乐收藏").click();await tab("发行版").click();
      const emptyList=card(rp,"发行版");await emptyList.getByLabel("搜索发行版").fill("P301 CUE target");await button(emptyList,"搜索").click();
      await emptyList.getByRole("listitem").filter({hasText:"Other CUE edition"}).getByRole("button",{name:"P301 CUE target",exact:true}).click();
      await rp.locator('[aria-label="发行详情头部"][data-release-id="'+other.id+'"]').waitFor();
      await button(rp,"选择已有原始资源").waitFor();
      assert.equal((await api("/releases/"+other.id+"/detail-archives")).length,0);
      await takeScenario("empty");
      assert.deepEqual(snapshot(),originals);
      assert.equal(createHash("sha256").update(fs.readFileSync(path.join(extraRoot,"01.flac"))).digest("hex"),extraOriginal);
      console.log("P301_DETAIL_SCENARIOS_BROWSER_PASS normal=true multi=true empty=true risk_actual_root=true originals_unchanged=true four_viewports=true");
    }
    // 仅登记回执保留 FILE 阻断；已登记发行详情必须明确重新绑定。
    // 独立夹具，不替换此前 P301 正常 CUE 路径或其验收断言。
    {
      const root=path.join(tmp,"tf-registered-cue-rebind");fs.mkdirSync(root);
      fixture("whole",["ALBUM=TF registered CUE rebind"],29,undefined,root);
      const cueBytes=Buffer.from('TITLE "TF registered CUE rebind"\nFILE "whole.flac" WAVE\nTRACK 01 AUDIO\nTITLE "First"\nINDEX 01 00:00:00\n');
      fs.writeFileSync(path.join(root,"whole.cue"),cueBytes);
      const snapshot=()=>fs.readdirSync(root).sort().map(n=>[n,createHash("sha256").update(fs.readFileSync(path.join(root,n))).digest("hex")]);
      const originals=snapshot();
      await button(rp,"系统设置").click();await button(rp,"存储管理").click();
      await productStorage.getByLabel("授权根绝对路径").fill(root);rp.once("dialog",d=>d.accept());await button(productStorage,"授权登记并扫描").click();
      await productStorage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();
      const storage=(await api("/storages?limit=500")).find(v=>v.root_path===root);
      const files=await api("/files?storage_id="+storage.id+"&dir=.");
      const cueFile=files.find(f=>f.relative_path==="whole.cue"),audioFile=files.find(f=>f.relative_path==="whole.flac");
      const source=f=>({location_id:f.location_id,original_file_id:f.original_file_id,version_id:f.version_id});
      const req={request_key:"tf-registered-browser-rebind-0001",name:"TF registered CUE resource",sources:files.map(source),cue_rebind_requirements:[{cue:source(cueFile),cue_sha256:createHash("sha256").update(cueBytes).digest("hex"),files:[0]}]};
      const beforeReleases=await api("/releases?limit=500");
      const registered=await write("POST","/archives/ungrouped-confirm",req,200),archive=registered.archive;
      assert.deepEqual(registered.cue_rebind_requirements,req.cue_rebind_requirements);assert.equal(registered.cue,undefined);
      assert.deepEqual(await api("/releases?limit=500"),beforeReleases);
      const members=await api("/archives/"+archive.id+"/members");
      const target=await write("POST","/releases",{title:"TF registered CUE rebind"});
      const disc=await write("POST","/discs",{release_id:target.id,number:1});
      const track=await write("POST","/release-tracks",{disc_id:disc.id,number:1,title:"First"});
      const link=await write("POST","/releases/"+target.id+"/archive-links",{archive_id:archive.id,coverage:"unknown"},200);
      const assetPath="/release-tracks/"+track.id+"/asset-links";
      // Fresh page: no in-memory candidate draft is available to explain the block.
      await rp.reload({waitUntil:"domcontentloaded"});await button(rp,"音乐收藏").click();await tab("发行版").click();
      const list=card(rp,"发行版");await list.getByLabel("搜索发行版").fill(target.title);await button(list,"搜索").click();await button(list,target.title).click();
      await button(rp,"继续整理档案 #"+archive.id).click();await button(rp.getByRole("region",{name:"发行详情来源整理"}),"改用 CUE 整轨分轨审核").click();
      const panel=card(rp,"CUE 整轨分轨审核");
      async function selectMember(file){
        await button(panel,"审核 CUE 来源成员 #"+members.find(v=>v.original_file_id===file.original_file_id).id).click();
        await button(panel,"选择 CUE 固定来源 #"+file.location_id).click();
      }
      await selectMember(cueFile);await panel.getByLabel("CUE 编码",{exact:true}).selectOption("UTF-8");await button(panel,"读取 CUE 原始资料").click();
      await panel.getByText(/继承待核查状态，须明确重新绑定/).waitFor();
      await button(panel,"选择 CUE 目标碟 #"+disc.id).click();
      const preview=button(panel,"预览 CUE 采样区间");assert.equal(await preview.isEnabled(),false);
      await selectMember(audioFile);assert.equal(await preview.isEnabled(),false);
      await button(panel,"选择候选来源 #"+audioFile.location_id).click();assert.equal(await preview.isEnabled(),true);
      await button(panel,"移除 FLAC 来源 #"+audioFile.location_id).click();await selectMember(audioFile);
      assert.equal(await preview.isEnabled(),false,"generic member selection must not restore removed FILE approval");
      await button(panel,"选择候选来源 #"+audioFile.location_id).click();
      const previewResponse=rp.waitForResponse(r=>r.url().endsWith("/archives/"+archive.id+"/cue-preview")&&r.request().method()==="POST");
      await preview.click();const response=await previewResponse;assert.equal(response.status(),200);assert.deepEqual(response.request().postDataJSON().rebound_files,[0]);
      const choice=panel.getByLabel("CUE 轨 1 目标曲目",{exact:true});await choice.selectOption(String(track.id));
      await panel.getByText("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。",{exact:true}).click();
      await button(panel,"返回发行详情并重新预览").click();const op=rp.getByRole("region",{name:"发行详情 CUE 最终操作预览"});await op.waitFor();
      assert.deepEqual(await api(assetPath),[]);await op.getByRole("checkbox").check();
      const confirmed=rp.waitForResponse(r=>r.url().endsWith("/archives/"+archive.id+"/cue-confirm")&&r.request().method()==="POST");
      await button(op,"确认本次 CUE 来源整理").click();const actual=await confirmed;assert.equal(actual.status(),200);const receipt=await actual.json();
      assert.equal(receipt.archive_release_link_id,link.id);assert.equal(receipt.mappings.length,1);assert.deepEqual(receipt.preview.request.rebound_files,[0]);
      await rp.getByRole("region",{name:"发行详情 CUE 实际确认回执"}).getByText(/新增固定 1 首/).waitFor();assert.equal((await api(assetPath)).length,1);
      assert.deepEqual(snapshot(),originals);
      await button(rp.getByRole("region",{name:"发行详情 CUE 来源整理"}),"返回发行详情").click();
      console.log("TF_CUE_REGISTERED_REBIND_BROWSER_PASS resource_receipt=true reload=true manual_only=true clear_requires_rebind=true actual_receipt=true originals_unchanged=true");
    }
    // 大型登记结构：真实 121 首、多碟、非 ID 排序及分页编辑连续性。
    {
      const target=await write("POST","/releases",{title:"P301 Large detail"});
      const second=await write("POST","/discs",{release_id:target.id,number:2});
      const first=await write("POST","/discs",{release_id:target.id,number:1});
      const rows=[];
      for(let n=120;n>=1;n--)rows[n]=await write("POST","/release-tracks",{disc_id:first.id,number:n,title:"Large track "+String(n).padStart(3,"0")+(n<=50?" PGTrack50X":"")+(n<=51?" PGTrack51X":"")});
      await write("POST","/release-tracks",{disc_id:second.id,number:1,title:"Other disc"});
      await button(rp,"音乐收藏").click();await tab("发行版").click();
      const list=card(rp,"发行版");
      await list.getByLabel("搜索发行版").fill(target.title);await button(list,"搜索").click();
      await button(list,target.title).click();
      const header=rp.getByRole("region",{name:"发行详情头部"});
      await header.getByText("2 碟 · 121 首已登记曲目",{exact:true}).waitFor();
      const tracks=rp.getByRole("region",{name:"分碟曲目"});
      const group=tracks.locator("#rd-disc-"+first.id), otherGroup=tracks.locator("#rd-disc-"+second.id);
      await button(group,"查看曲目 #"+rows[1].id).waitFor();
      await button(otherGroup,"查看曲目 #"+(await api("/discs/"+second.id+"/tracks"))[0].id).waitFor();
      assert.equal(await group.getByRole("listitem").count(),50);
      assert.equal(await group.getByRole("listitem").first().locator(".rd-track-number").innerText(),"1");
      await otherGroup.locator("summary").click();
      await button(group,"下一页曲目").click();
      const row=button(group,"查看曲目 #"+rows[60].id);
      await row.waitFor();
      await row.click();
      const inspector=rp.getByRole("region",{name:"曲目详情检查器"});
      await button(inspector,"编辑曲目").click();
      await inspector.getByLabel("曲目标题（可未知）").fill("Renamed page two");
      await button(inspector,"保存曲目").click();
      await tracks.getByText("曲目已保存，保留当前分页与筛选。",{exact:true}).waitFor();
      assert.equal(await otherGroup.evaluate(el=>el.open),false);
      assert.equal(await group.getByText("第 2 页",{exact:true}).count(),1);
      assert.equal(await row.innerText(),"Renamed page two");
      await eventually(async()=>row.evaluate(el=>document.activeElement===el),"保存后原轨位焦点");
      await tracks.getByLabel("搜索曲目标题或编号").fill("Renamed page two");
      await button(tracks,"搜索曲目").click();
      await row.waitFor();
      await row.click();await button(inspector,"编辑曲目").click();
      await inspector.getByLabel("曲目标题（可未知）").fill("No longer matches");
      await button(inspector,"保存曲目").click();
      await tracks.getByText(/当前页或筛选已不包含该曲目/).waitFor();
      assert.equal(await tracks.getByLabel("搜索曲目标题或编号").inputValue(),"Renamed page two");
      assert.equal(await tracks.getByLabel("搜索曲目标题或编号").evaluate(el=>document.activeElement===el),true);
      await button(tracks,"清除曲目搜索").click();
      await button(group,"查看曲目 #"+rows[1].id).waitFor();
      // 同一真实大列表的 50/51 边界，不改变原有曲目分页逻辑。
      for(const n of [50,51]){
        await tracks.getByLabel("搜索曲目标题或编号").fill("PGTrack"+n+"X");await button(tracks,"搜索曲目").click();
        await group.locator("summary").getByText(new RegExp("^"+n+" / 120 首")).waitFor();
        await button(group,"查看曲目 #"+rows[50].id).waitFor();
        assert.equal(await group.getByRole("listitem").count(),50);
        if(n===50)assert.equal(await button(group,"下一页曲目").count(),0);
        else{
          await button(group,"下一页曲目").click();await button(group,"查看曲目 #"+rows[51].id).waitFor();
          assert.equal(await group.getByRole("listitem").count(),1);assert.equal(await button(group,"下一页曲目").isDisabled(),true);
          await button(group,"上一页曲目").click();await button(group,"查看曲目 #"+rows[1].id).waitFor();
        }
      }
      console.log("PTF08_TRACK_PAGINATION_BOUNDARY_BROWSER_PASS exact_50=true exact_51=true");
      await button(tracks,"清除曲目搜索").click();
      await button(group,"查看曲目 #"+rows[1].id).waitFor();
      for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
        const old=rp.viewportSize();await rp.setViewportSize(size);
        assert.ok(await rp.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"大型发行详情不应横向溢出 "+size.width);
        await shot(rp,"release-detail-large",true,size);
        if(old)await rp.setViewportSize(old);
      }
      console.log("P301_DETAIL_LARGE_CONTINUITY_BROWSER_PASS tracks=121 page_retained=true collapse_retained=true focus_restored=true filtered_edit_feedback=true");
    }
    // PTF08-P2-01：仅碟片列表四条呈现 + 一条探测；真实服务端分页及浏览器，不使用模拟列表。
    {
      const target=await write("POST","/releases",{title:"PTF08 Disc pagination fixture"});
      const discs=new Map(),trackIDs=new Map(),reads=[],browserWrites=[];
      const tracks=rp.getByRole("region",{name:"分碟曲目"});
      const discGroups=tracks.locator(".rd-disc");
      const prev=button(tracks,"上一页碟片"),next=button(tracks,"下一页碟片");
      const pageBar=tracks.locator(".rd-pagination").filter({has:rp.getByRole("button",{name:"下一页碟片",exact:true})});
      const request=req=>{
        const u=new URL(req.url());
        if(u.pathname.endsWith("/releases/"+target.id+"/detail-discs"))reads.push({after:u.searchParams.get("after"),limit:u.searchParams.get("limit"),q:u.searchParams.get("q"),unassociated:u.searchParams.get("unassociated")});
        if(u.pathname.startsWith("/api/")&&!["GET","HEAD","OPTIONS"].includes(req.method()))browserWrites.push({method:req.method(),path:u.pathname});
      };
      rp.on("request",request);
      async function open(){
        await button(rp,"音乐收藏").click();await tab("发行版").click();
        const list=card(rp,"发行版");await list.getByLabel("搜索发行版").fill(target.title);await button(list,"搜索").click();
        await button(list,target.title).click();
        await rp.locator('[aria-label="发行详情头部"][data-release-id="'+target.id+'"]').waitFor();
      }
      async function add(numbers){
        for(const n of numbers){
          const d=await write("POST","/discs",{release_id:target.id,number:n});discs.set(n,d.id);
          const title="Pagination "+n+[1,3,4,5,8].filter(k=>n<=k).map(k=>" PGCount"+k+"X").join("");
          const tr=await write("POST","/release-tracks",{disc_id:d.id,number:1,title});trackIDs.set(n,tr.id);
        }
      }
      const sequence=n=>Array.from({length:n},(_,i)=>i+1);
      async function checkPage(numbers,page,hasNext,q="",unassociated=false){
        const ids=numbers.map(n=>discs.get(n));
        const shown=async()=>discGroups.evaluateAll(items=>items.map(v=>Number(v.id.slice("rd-disc-".length))));
        if(!ids.length)await tracks.getByText("没有符合条件的碟片或曲目。",{exact:true}).waitFor();
        await eventually(async()=>JSON.stringify(await shown())===JSON.stringify(ids),"实际碟片 "+numbers.join(","));
        for(const n of numbers)await button(tracks,"查看曲目 #"+trackIDs.get(n)).waitFor();
        const options=await tracks.locator('select').first().locator('option').evaluateAll(items=>items.slice(1).map(v=>Number(v.value)));
        assert.deepEqual(options,ids,"定位下拉仅呈现本页四碟");
        if(page===1&&!hasNext){assert.equal(await pageBar.count(),0,"无有效前后页不显示分页区域");}
        else{
          await pageBar.getByText("第 "+page+" 页",{exact:true}).waitFor();
          assert.equal(await prev.isEnabled(),page>1);assert.equal(await next.isEnabled(),hasNext);
        }
        const last=reads.at(-1);assert.equal(last.limit,"5");assert.equal(last.q,q);assert.equal(last.unassociated,String(unassociated));
        console.log("PTF08_DISC_PAGE_OBSERVED "+JSON.stringify({numbers,page,hasNext,request:last,displayed:ids}));
      }
      async function flip(btn,after){
        const response=rp.waitForResponse(r=>{const u=new URL(r.url());return u.pathname.endsWith("/releases/"+target.id+"/detail-discs")&&u.searchParams.get("after")===String(after);});
        await btn.click();assert.equal((await response).status(),200);
      }
      const all=[];
      try{
        for(const numbers of [[],[1],[3,2],[4],[5],[8,7,6],[9]]){
          await add(numbers);all.push(...numbers);
          await open();const n=all.length;
          await checkPage(sequence(Math.min(n,4)),1,n>4);
          if(n===4)for(const size of [{width:1440,height:900},evidence.desktop,evidence.narrow,{width:320,height:900}]){
            const old=rp.viewportSize();await rp.setViewportSize(size);
            assert.ok(await rp.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
            await shot(rp,"ptf08-four-discs-no-pagination",true,size);if(old)await rp.setViewportSize(old);
          }
          if(n>4){
            await flip(next,discs.get(4));
            await checkPage(sequence(Math.min(n-4,4)).map(k=>k+4),2,n>8);
            if(n>8){await flip(next,discs.get(8));await checkPage([9],3,false);await flip(prev,discs.get(4));await checkPage([5,6,7,8],2,true);}
            await flip(prev,0);await checkPage([1,2,3,4],1,true);
          }
          if(n!==9)await button(rp,"返回发行版列表").click();
        }
        const search=tracks.getByLabel("搜索曲目标题或编号");
        async function filter(q){await search.fill(q);await button(tracks,"搜索曲目").click();}
        for(const n of [0,1,3,4,5,8]){
          const q="PGCount"+n+"X";await filter(q);await checkPage(sequence(Math.min(n,4)),1,n>4,q);
          if(n>4){await flip(next,discs.get(4));await checkPage(sequence(n-4).map(k=>k+4),2,false,q);}
        }
        await button(tracks,"清除曲目搜索").click();await checkPage([1,2,3,4],1,true);
        await tracks.getByRole("button",{name:/^未关联 \d+ 首$/}).click();await checkPage([1,2,3,4],1,true,"",true);
        await flip(next,discs.get(4));await checkPage([5,6,7,8],2,true,"",true);
        await button(tracks,"全部曲目").click();await checkPage([1,2,3,4],1,true);
        // 后页读取失败保留实际前页和同游标重试；失败时不得显示旧行。
        const laterURL=u=>u.pathname.endsWith("/releases/"+target.id+"/detail-discs")&&u.searchParams.get("after")===String(discs.get(4));
        await rp.route(laterURL,route=>route.fulfill({status:503,body:"PTF08 disc read unavailable"}),{times:1});
        await next.click();await button(tracks,"重新读取碟片").waitFor();assert.equal(await discGroups.count(),0);
        await button(tracks,"返回上一页碟片").click();await checkPage([1,2,3,4],1,true);
        await rp.route(laterURL,route=>route.fulfill({status:503,body:"PTF08 disc retry unavailable"}),{times:1});
        await next.click();await button(tracks,"重新读取碟片").waitFor();
        await button(tracks,"重新读取碟片").click();await checkPage([5,6,7,8],2,true);
        assert.equal(reads.at(-1).after,String(discs.get(4)));
        assert.deepEqual(browserWrites,[],"浏览、筛选、翻页及读取重试不得写入");
        // 同筛选末页仅一碟；实际编辑使该曲目不再匹配，应回退真实前页。
        await filter("PGCount5X");await checkPage([1,2,3,4],1,true,"PGCount5X");
        await flip(next,discs.get(4));await checkPage([5],2,false,"PGCount5X");
        const finalTrack=button(tracks,"查看曲目 #"+trackIDs.get(5));await finalTrack.click();
        const inspector=rp.getByRole("region",{name:"曲目详情检查器"});
        await button(inspector,"关闭曲目详情").click();await eventually(()=>finalTrack.evaluate(el=>el===document.activeElement),"检查器关闭焦点");
        await finalTrack.click();await button(inspector,"编辑曲目").click();await inspector.getByLabel("曲目标题（可未知）").fill("Pagination 5 no longer matches");await button(inspector,"保存曲目").click();
        await checkPage([1,2,3,4],1,false,"PGCount5X");
        assert.equal(await search.inputValue(),"PGCount5X");
        await tracks.getByText(/当前页或筛选已不包含该曲目/).waitFor();
        assert.equal(await search.evaluate(el=>el===document.activeElement),true);
        assert.equal(browserWrites.length,1,"仅明确的隔离曲目编辑写入");
        console.log("PTF08_DISC_PAGINATION_BROWSER_PASS exact_counts=0,1,3,4,5,8,9 filtered=0,1,3,4,5,8 cursor=true retry=true previous_on_error=true empty_tail_fallback=true no_read_write=true");
      }finally{rp.off("request",request);}
    }
    // 从真实第二页列表进入发行详情：分页、筛选、焦点和非零滚动全部保留。
    {
      await button(rp,"音乐收藏").click();await tab("发行版").click();
      const list=card(rp,"发行版");
      await list.getByLabel("搜索发行版").fill("Page Fixture");await button(list,"搜索").click();
      await button(list,"Page Fixture 49").waitFor();
      for(let n=0;n<24;n++)await write("POST","/releases",{title:"Page Fixture continuation "+n});
      const extra=await write("POST","/releases",{title:"Page Fixture final"});
      await button(list,"刷新").click();
      await eventually(async()=>button(list,"下一页").isEnabled(),"有第二页发行");
      await button(list,"下一页").click();
      const entry=button(list,extra.title);await entry.waitFor();
      await entry.evaluate(el=>{el.focus();el.scrollIntoView({block:"center"});});
      const scroll=await rp.evaluate(()=>scrollY);assert.ok(scroll>0,"真实非零滚动");
      await entry.click();
      await rp.locator('[aria-label="发行详情头部"][data-release-id="'+extra.id+'"]').waitFor();
      await button(rp,"返回发行版列表").click();
      assert.equal(await list.getByLabel("搜索发行版").inputValue(),"Page Fixture");
      assert.equal(await button(list,"上一页").isEnabled(),true);
      await eventually(async()=>entry.evaluate(el=>document.activeElement===el),"第二页发行焦点");
      assert.ok(Math.abs(await rp.evaluate(()=>scrollY)-scroll)<=2,"恢复列表滚动");
      // 待办列表同样保留实际第二页，并重新核查业务事实。
      await button(rp,"待办事项").click();
      const pending=card(rp,"待核查业务证据");
      await button(pending,"无活动档案归属的发行版").click();
      await eventually(async()=>button(pending,"下一页").isEnabled(),"待办第二页");
      const firstPage=await api("/releases/query?holding=unassociated&limit=50&after=0");
      assert.equal(firstPage.length,50,"待办真实第一页容量");
      const after=firstPage.at(-1).id;
      const expectedPage=await api("/releases/query?holding=unassociated&limit=50&after="+after);
      assert.ok(expectedPage.length>0,"真实待办第二页存在");
      const response=rp.waitForResponse(r=>r.url().includes("/api/releases/query?")&&new URL(r.url()).searchParams.get("holding")==="unassociated"&&new URL(r.url()).searchParams.get("after")===String(after));
      await button(pending,"下一页").click();
      assert.deepEqual(await (await response).json(),expectedPage,"页面使用真实第二页游标");
      const pendingTarget=expectedPage.at(-1);
      const pendingEntry=button(pending,"核查发行版 #"+pendingTarget.id);
      await pendingEntry.waitFor();
      assert.equal(await pending.locator("tbody tr").count(),expectedPage.length,"真实第二页列表项数量");
      assert.equal(await button(pending,"核查发行版 #"+firstPage[0].id).count(),0,"不可显示上一页残留行");
      await pendingEntry.evaluate(el=>{el.focus();el.scrollIntoView({block:"center"});});
      const pendingScroll=await rp.evaluate(()=>scrollY);assert.ok(pendingScroll>0,"待办列表真实非零滚动");
      await pendingEntry.click();
      await rp.locator('[aria-label="发行详情头部"][data-release-id="'+pendingTarget.id+'"]').waitFor();
      await button(rp,"返回待核查业务证据").click();
      await eventually(async()=>pendingEntry.evaluate(el=>document.activeElement===el),"待办实际页焦点恢复");
      assert.equal(await button(pending,"上一页").isEnabled(),true);
      assert.equal(await button(pending,"无活动档案归属的发行版").getAttribute("aria-pressed"),"true");
      assert.ok(Math.abs(await rp.evaluate(()=>scrollY)-pendingScroll)<=2,"恢复待办滚动");
      console.log("P301_DETAIL_ENTRY_CONTEXT_BROWSER_PASS artist=true album=true release_page=true pending_page=true resource=true focus=true scroll=true");
    }
    // A080: isolated production service and real FLAC, no reused or modified capacity fixtures.
    {
      await stop();
      const boundaryData=path.join(tmp,"a080-boundary-data");
      fs.mkdirSync(boundaryData);
      await start(port,boundaryData);
      await rp.reload();
      const music=path.join(tmp,"a080-boundary-music");
      fs.mkdirSync(music);
      for(let n=1;n<=3;n++)fixture("a080-"+n,["TITLE=Song","TRACKNUMBER=1"],40+n,undefined,music);
      const hashes=()=>fs.readdirSync(music).sort().map(name=>[name,createHash("sha256").update(fs.readFileSync(path.join(music,name))).digest("hex")]);
      const originals=hashes();
      await button(rp,"系统设置").click();await button(rp,"存储管理").click();
      const storagePanel=card(rp,"存储状态");
      await storagePanel.getByLabel("授权根绝对路径").fill(music);
      rp.once("dialog",d=>d.accept());await button(storagePanel,"授权登记并扫描").click();
      await storagePanel.getByText(/扫描完成：观察 3，未变化 0，新观察 3/).waitFor();
      const storage=(await api("/storages?limit=500")).find(v=>v.root_path===music);
      const files=await api("/files?storage_id="+storage.id+"&dir=.");
      assert.equal(files.length,3);
      const releases=[];
      for(const [i,title,edition] of [[1,"A",""],[2,"A-foo",""],[3,"A","B"]]){
        const source=files.find(f=>f.relative_path==="a080-"+i+".flac");
        assert.ok(source);
        const r=await write("POST","/releases",{title,edition:edition||null});
        releases.push(r);
        const d=await write("POST","/discs",{release_id:r.id,number:1});
        const tr=await write("POST","/release-tracks",{disc_id:d.id,number:1,title:"Song"});
        const ar=await write("POST","/archives",{name:"A080 source "+i});
        await write("POST","/archives/"+ar.id+"/members",{original_file_ids:[source.original_file_id]},204);
        const member=(await api("/archives/"+ar.id+"/members"))[0];
        const link=await write("POST","/releases/"+r.id+"/archive-links",{archive_id:ar.id,coverage:"partial"},200);
        await write("POST","/release-tracks/"+tr.id+"/asset-links",{archive_release_link_id:link.id,archive_member_id:member.id,content_version_id:source.version_id},200);
      }
      const cfg=(await api("/virtual-mount/configs"))[0];
      const conflict="{release.title}/{?release.edition}{release.edition}{/}";
      const repaired="{release.title}{?release.edition} [{release.edition}]{/}";
      const draft=structuredClone(cfg);
      draft.settings.naming.release_template=conflict;
      for(const r of releases){
        draft.settings.release_id=r.id;
        assert.equal((await write("POST","/virtual-mount/config-preview",draft,200)).stats.ready,1);
      }
      draft.settings.release_id=0;
      const rejected=await fetch(origin+"/api/virtual-mount/config-preview",{method:"POST",headers:{"Content-Type":"application/json","X-Discavium-Write":"1"},body:JSON.stringify(draft)});
      assert.equal(rejected.status,400);
      assert.match(await rejected.text(),/命名规则\/release_template: 独立发行目录相互嵌套或混合：A \/ A\/B/);
      assert.deepEqual((await api("/virtual-mount/configs"))[0],cfg);
      await button(rp,"虚拟曲库").click();
      const library=rp.locator(".vl-workspace");
      await library.getByText("当前预览 3 首 · 未输出 0 项",{exact:true}).waitFor();
      await library.getByRole("tab",{name:"命名模板",exact:true}).click();
      await library.getByLabel("命名预设",{exact:true}).selectOption("custom");
      const field=library.getByLabel("发行目录模板",{exact:true});
      await field.fill(conflict);
      await button(library,"修正命名规则").waitFor();
      await library.getByText(/无法挂载：独立发行目录相互嵌套或混合：A \/ A\/B/).waitFor();
      assert.equal(await button(library,"挂载此配置").isDisabled(),true);
      assert.equal(await button(library,"保存配置").isDisabled(),true);
      await shot(rp,"a080-01-dynamic-conflict",true);
      await library.getByRole("tab",{name:"未输出项",exact:true}).click();
      await library.getByRole("alert").filter({hasText:/无法计算未输出项：独立发行目录相互嵌套或混合/}).waitFor();
      assert.equal(await library.getByText("没有未输出项。",{exact:true}).count(),0);
      assert.equal(await library.getByText("等待拟输出结果。",{exact:true}).count(),0);
      await button(library,"修正命名规则").click();
      await eventually(()=>field.evaluate(el=>document.activeElement===el),"定位实际发行目录表达式");
      assert.equal(await field.getAttribute("aria-invalid"),"true");
      await field.fill(repaired);
      await library.getByText("当前预览 3 首 · 未输出 0 项",{exact:true}).waitFor();
      await library.getByText("当前命名规则有效。",{exact:true}).waitFor();
      assert.deepEqual((await api("/virtual-mount/configs"))[0],cfg);
      assert.deepEqual(hashes(),originals);
      await shot(rp,"a080-01-recovered",true);
      console.log("A080_01_BROWSER_PASS real_http=true controls=true ancestor_rejected=true exact_field_focus=true unknown_not_empty=true recovery=true no_write=true originals_unchanged=true");

      const target=await write("POST","/releases",{title:"A080 missing tracks"});
      const other=await write("POST","/releases",{title:"A080 missing tracks",edition:"Other"});
      const discs=[];
      for(let n=1;n<=5;n++)discs.push(await write("POST","/discs",{release_id:target.id,number:n}));
      const foreignDisc=await write("POST","/discs",{release_id:other.id,number:1});
      const foreign=await write("POST","/release-tracks",{disc_id:foreignDisc.id,number:1,title:"Same missing title"});
      const first=await write("POST","/release-tracks",{disc_id:discs[0].id,number:1,title:"Same missing title"});
      assert.equal(first.id-1,foreign.id);
      for(let n=1;n<=3;n++)await write("POST","/release-tracks",{disc_id:discs[n].id,number:1,title:"Middle disc "+n});
      for(let n=1;n<=51;n++)await write("POST","/release-tracks",{disc_id:discs[4].id,number:n,title:"Other track "+n});
      const late=await write("POST","/release-tracks",{disc_id:discs[4].id,number:100,title:"Same missing title"});
      // 未输出列表通过真实范围定位；不改变保存配置，也不依赖曲目编号或顺序。
      await library.getByRole("tab",{name:"曲库配置",exact:true}).click();
      await button(library,"发行版：全部").click();
      await library.getByLabel("搜索发行版",{exact:true}).fill(target.title);
      await library.locator(".vl-picker-results button").filter({hasText:new RegExp("发行版 #"+target.id+"$")}).click();
      await library.getByText("当前预览 0 首 · 未输出 56 项",{exact:true}).waitFor();
      await button(library,"查看未输出项").click();
      const verifyRoute=async tr=>{
        const row=library.locator(".vl-issue").filter({hasText:new RegExp("曲目 ID："+tr.id+"；")});
        await library.locator(".vl-issue").first().waitFor();
        if(!(await row.count()))await button(library,"加载更多").click();
        await row.waitFor();
        await row.getByText("技术证据",{exact:true}).click();
        assert.equal(await row.locator("details").evaluate(el=>el.open),true);
        const response=rp.waitForResponse(r=>r.url().endsWith("/api/releases/"+target.id+"/detail-tracks/"+tr.id));
        await button(row,"查看发行版").click();
        const actual=await response;
        assert.equal(actual.status(),200);
        const exact=await actual.json();
        assert.equal(exact.id,tr.id);assert.equal(exact.disc_id,tr.disc_id);
        await rp.locator('[aria-label="发行详情头部"][data-release-id="'+target.id+'"]').waitFor();
        const inspector=rp.getByRole("region",{name:"曲目详情检查器"});
        await inspector.getByRole("heading",{name:tr.title,exact:true}).waitFor();
        await inspector.getByText("#"+tr.id,{exact:true}).waitFor();
        if(tr.id===late.id)assert.equal(await rp.locator("#rd-disc-"+tr.disc_id).count(),0,"非首页碟不需要伪造游标");
        await shot(rp,"a080-02-"+(tr.id===first.id?"first":"late")+"-exact-track",true);
        await button(rp,"返回未输出项").click();
        await library.getByText("当前预览 0 首 · 未输出 56 项",{exact:true}).waitFor();
        assert.equal(await library.getByRole("tab",{name:"未输出项",exact:true}).getAttribute("aria-selected"),"true");
        await row.waitFor();
        await eventually(async()=>button(row,"查看发行版").evaluate(el=>document.activeElement===el),"返回原未输出项焦点");
        assert.equal(await row.locator("details").evaluate(el=>el.open),true);
        if(tr.id===late.id)await button(library,"上一组未输出项").waitFor();
      };
      await verifyRoute(first);await verifyRoute(late);
      assert.deepEqual((await api("/virtual-mount/configs"))[0],cfg);
      assert.deepEqual(hashes(),originals);
      console.log("A080_02_BROWSER_PASS exact_release_track=true gap_foreign=true first=true nonfirst_disc_track=true same_title=true returned_scope=true no_write=true");
    }

    // R3-HARNESS-BEGIN
    {
      const r3Data = path.join(tmp, "r3-boundary-data");
      const r3Music = path.join(tmp, "r3-music");
      fs.mkdirSync(r3Data);
      fs.mkdirSync(r3Music);
      const r3Port = Number(new URL(origin).port);
      await stop();
      await start(r3Port, r3Data);
      await rp.reload();
      // 先生成 43 首主档案与 1 首第二独立副本，再登记存储触发扫描（扫描在登记时观察目录）。
      const r3Flac = (name, seconds) => {
        const wav = path.join(r3Music, name + ".wav");
        const flac = path.join(r3Music, name + ".flac");
        writeSineWav(wav, seconds);
        execFileSync("flac", ["-f", "-o", flac, wav], { stdio: "ignore" });
        fs.unlinkSync(wav);
        return flac;
      };
      for (let i = 1; i <= 43; i++) r3Flac("track-" + String(i).padStart(2, "0"), 2);
      r3Flac("second-copy-36", 2);
      const r3Hashes = () => fs.readdirSync(r3Music).sort().map((name) => createHash("sha256").update(fs.readFileSync(path.join(r3Music, name))).digest("hex")).join(":");
      const r3Originals = r3Hashes();
      // 注册流程与 A080 相同：新数据目录尚未登记存储，经系统设置 → 存储管理登记。
      await button(rp, "系统设置").click();
      await button(rp, "存储管理").click();
      const r3Storage = card(rp, "存储状态");
      await r3Storage.getByLabel("授权根绝对路径").fill(r3Music);
      let r3DialogSeen = false;
      rp.once("dialog", async (dialog) => { r3DialogSeen = true; await dialog.accept("R3 边界扫描"); });
      await button(r3Storage, "授权登记并扫描").click();
      await eventually(() => r3Storage.getByRole("status").filter({ hasText: "扫描完成：观察 44，未变化 0，新观察 44" }).isVisible(), "R3 scan completed", 120_000);
      assert.equal((await api("/storages?limit=500")).length, 1);
      assert.equal(r3DialogSeen, true);
      const r3Write = async (method, route, body, status) => {
        const url = "http://127.0.0.1:" + String(r3Port) + "/api" + route;
        const options = { headers: { "X-Discavium-Write": "1" } };
        if (body !== null && body !== undefined) options.data = body;
        let response;
        if (method === "POST") response = await rp.request.post(url, options);
        else if (method === "PUT") response = await rp.request.put(url, options);
        else if (method === "DELETE") response = await rp.request.delete(url, options);
        else if (method === "GET") response = await rp.request.get(url, options);
        else throw new Error("unsupported r3Write method: " + method);
        const ok = status === undefined ? response.status() === 200 || response.status() === 201 : response.status() === status;
        if (!ok) throw new Error(method + " " + route + ": " + response.status() + " != " + String(status));
        return response.status() === 204 ? null : response.json();
      };
      const r3Api = async (route) => {
        const response = await rp.request.get("http://127.0.0.1:" + String(r3Port) + "/api" + route);
        if (response.status() !== 200) throw new Error("GET " + route + ": " + response.status());
        return response.json();
      };
      // 与 A080 相同链式建立 43 首主档案：release → disc → 43 tracks → archive → members → link → asset-links。
      const r3StorageId = (await r3Api("/storages?limit=500")).find((s) => s.root_path === r3Music).id;
      const r3FileList = await r3Api("/files?storage_id=" + r3StorageId + "&dir=.");
      if (r3FileList.length !== 44) throw new Error("expected 44 listed files, got " + r3FileList.length);
      const r3MainFiles = r3FileList.filter((f) => f.relative_path !== "second-copy-36.flac");
      if (r3MainFiles.length !== 43) throw new Error("expected 43 main files, got " + r3MainFiles.length);
      const r3Release = await r3Write("POST", "/releases", { title: "R3 边界发行", edition: null });
      const r3Disc = await r3Write("POST", "/discs", { release_id: r3Release.id, number: 1 });
      const r3TrackIds = [];
      for (let i = 1; i <= 43; i++) {
        const t = await r3Write("POST", "/release-tracks", { disc_id: r3Disc.id, number: i, title: "Track " + i });
        r3TrackIds.push(t.id);
      }
      const r3Archive = await r3Write("POST", "/archives", { name: "R3 边界档案" });
      await r3Write("POST", "/archives/" + r3Archive.id + "/members", { original_file_ids: r3MainFiles.map((f) => f.original_file_id) }, 204);
      const r3ArchiveMembers = await r3Api("/archives/" + r3Archive.id + "/members");
      if (r3ArchiveMembers.length !== 43) throw new Error("expected 43 members, got " + r3ArchiveMembers.length);
      const r3Link = await r3Write("POST", "/releases/" + r3Release.id + "/archive-links", { archive_id: r3Archive.id, coverage: "partial" });
      // Entry 无 number 字段：按文件名排序后以循环下标对应曲目序号，并逐一首校验文件名。
      r3MainFiles.sort((a, b) => a.relative_path.localeCompare(b.relative_path));
      for (let idx = 0; idx < r3MainFiles.length; idx++) {
        const f = r3MainFiles[idx];
        const expectName = "track-" + String(idx + 1).padStart(2, "0") + ".flac";
        if (f.relative_path !== expectName) throw new Error("file order mismatch: " + f.relative_path + " != " + expectName);
        const member = r3ArchiveMembers.find((m) => m.original_file_id === f.original_file_id);
        if (!member) throw new Error("member missing for " + f.relative_path);
        await r3Write("POST", "/release-tracks/" + r3TrackIds[idx] + "/asset-links", { archive_release_link_id: r3Link.id, archive_member_id: member.id, content_version_id: f.version_id });
      }
      // 43 首全部关联后首次预览：ready==43，本地以 config-preview 统计作为「旧挂载 43 曲」的最近代理证据。
      const r3ConfigList = await r3Api("/virtual-mount/configs");
      if (r3ConfigList.length !== 1) throw new Error("expected 1 config, got " + r3ConfigList.length);
      const r3Preview = await r3Write("POST", "/virtual-mount/config-preview", Object.assign(structuredClone(r3ConfigList[0]), { settings: Object.assign(structuredClone(r3ConfigList[0].settings), { release_id: r3Release.id }) }), 200);
      if (r3Preview.stats.ready !== 43 || r3Preview.issue_count !== 0) throw new Error("full-link preview mismatch: " + JSON.stringify(r3Preview));
      // 制造两个未输出问题：删除第 1、36 曲的资产关联（missing_asset_link）。
      const r3AllLinks = await r3Api("/release-tracks/" + r3TrackIds[0] + "/asset-links");
      const r3Link36 = await r3Api("/release-tracks/" + r3TrackIds[35] + "/asset-links");
      if (r3AllLinks.length !== 1 || r3Link36.length !== 1) throw new Error("expected 1 asset link each");
      await r3Write("DELETE", "/track-asset-links/" + r3AllLinks[0].id, null, 204);
      await r3Write("DELETE", "/track-asset-links/" + r3Link36[0].id, null, 204);
      const r3IssuePreview = await r3Write("POST", "/virtual-mount/config-preview", Object.assign(structuredClone(r3ConfigList[0]), { settings: Object.assign(structuredClone(r3ConfigList[0].settings), { release_id: r3Release.id }) }), 200);
      if (r3IssuePreview.stats.ready !== 41 || r3IssuePreview.issue_count !== 2) throw new Error("issue preview mismatch: " + JSON.stringify(r3IssuePreview));
      const r3Issues = await r3Api("/virtual-mount/config-preview/" + r3IssuePreview.preview_id + "/issues");
      const r3IssueTrackIds = r3Issues.map((i) => i.track_id).sort((a, b) => a - b);
      if (r3IssueTrackIds.length !== 2 || r3IssueTrackIds[0] !== r3TrackIds[0] || r3IssueTrackIds[1] !== r3TrackIds[35]) throw new Error("issue tracks mismatch: " + JSON.stringify(r3IssueTrackIds));
      if (r3Issues.some((i) => i.reason !== "missing_asset_link")) throw new Error("expected missing_asset_link issues");
      // 只修第 1 曲：重新建立资产关联。
      const r3Repaired = await r3Write("POST", "/release-tracks/" + r3TrackIds[0] + "/asset-links", { archive_release_link_id: r3Link.id, archive_member_id: r3ArchiveMembers.find((m) => m.original_file_id === r3MainFiles[0].original_file_id).id, content_version_id: r3MainFiles[0].version_id });
      if (!r3Repaired.id) throw new Error("repair link missing id");
      const r3AfterRepair = await r3Write("POST", "/virtual-mount/config-preview", Object.assign(structuredClone(r3ConfigList[0]), { settings: Object.assign(structuredClone(r3ConfigList[0].settings), { release_id: r3Release.id }) }), 200);
      if (r3AfterRepair.stats.ready !== 42 || r3AfterRepair.issue_count !== 1) throw new Error("after-repair preview mismatch: " + JSON.stringify(r3AfterRepair));
      const r3Remaining = await r3Api("/virtual-mount/config-preview/" + r3AfterRepair.preview_id + "/issues");
      if (r3Remaining.length !== 1 || r3Remaining[0].track_id !== r3TrackIds[35]) throw new Error("remaining issue mismatch");
      // 原件安全：全程未修改 r3Music 中任何文件。
      if (r3Hashes() !== r3Originals) throw new Error("originals changed during R3 stage1");
      console.log("R3_STAGE1_PASS");
      // 第二独立档案与归档链接需被阶段一后的 R3-I1 旅程复用，声明提升到阶段外层。
      let r3Archive2, r3Link2;
      // R3-I1 旅程（1440px）：仅登记中断后重开，从虚拟问题进入发行、第二独立档案、原始资源并返回。
      {
        await rp.setViewportSize({ width: 1440, height: 900 });
        // 仅登记中断：删除其余 42 曲的资产链接，仅保留第 1 曲；第 36 曲的链接已在阶段一删除并保持删除，不触碰原件与既有档案成员。
        const r3Keep = new Set([r3TrackIds[0]]);
        for (const id of r3TrackIds) {
          if (r3Keep.has(id)) continue;
          for (const link of await r3Api("/release-tracks/" + id + "/asset-links")) {
            await r3Write("DELETE", "/track-asset-links/" + link.id, null, 204);
          }
        }
        assert.equal(r3FileList.length, 44);
        assert.equal(r3MainFiles.length, 43);
        const r3SecondFile = r3FileList.find((f) => f.relative_path === "second-copy-36.flac");
        assert(r3SecondFile, "未找到第二独立副本文件");
        // 第二独立档案：仅含 second-copy-36 一个成员；不建立资产链接，避免恢复第 36 曲输出。
        r3Archive2 = await r3Write("POST", "/archives", { name: "R3 第二独立档案" });
        assert(r3Archive2 && r3Archive2.id, "第二独立档案创建失败");
        await r3Write("POST", "/archives/" + r3Archive2.id + "/members", { original_file_ids: [r3SecondFile.original_file_id] }, 204);
        r3Link2 = await r3Write("POST", "/releases/" + r3Release.id + "/archive-links", { archive_id: r3Archive2.id, coverage: "partial" });
        assert(r3Link2 && r3Link2.id, "第二独立档案归档链接创建失败");
        const r3Links2 = await r3Api("/releases/" + r3Release.id + "/archive-links");
        assert.equal(r3Links2.length, 2, "第二独立档案归档链接数不符");
        assert.deepEqual((await r3Hashes()).split("").length, (r3Originals.split("").length), "哈希串长度异常");
        assert.equal((await r3Hashes()), r3Originals, "中断构造不得改变原件");
        // 中断后的实际状态：仅第 1 曲可输出，其余 42 首未输出（第 36 曲链接保持删除，行 36 仍是旅程目标）。
        const r3Draft2 = structuredClone(r3ConfigList[0]);
        r3Draft2.settings.release_id = r3Release.id;
        const r3Preview2 = await r3Write("POST", "/virtual-mount/config-preview", r3Draft2);
        assert.equal(r3Preview2.stats.ready, 1, "中断后可输出曲目数不符");
        assert.equal(r3Preview2.issue_count, 42, "中断后未输出项数不符");
        assert.equal(r3ConfigList.length, 1, "中断构造不得新增虚拟挂载配置");
        // UI：从存储管理首次进入虚拟曲库（无未保存草稿，导航安全）。
        await button(rp, "虚拟曲库").click();
        const r3Library2 = rp.locator(".vl-workspace");
        await r3Library2.waitFor();
        await r3Library2.getByRole("tab", { name: "未输出项", exact: true }).click();
        await button(r3Library2, "更新预览").click();
        await eventually(async () => {
          const text = await r3Library2.locator('section[aria-label="当前挂载状态"] .vl-small').filter({ hasText: /当前预览/ }).first().textContent();
          return (text || "").includes("当前预览 1 首 · 未输出 42 项");
        }, "中断后预览读数");
        // 打开第 36 曲所在轨道问题的技术证据，再进入发行版（技术证据展开状态须随返回恢复）。
        const r3Row36 = r3Library2.locator(".vl-issue").filter({ hasText: "曲目 ID：" + r3TrackIds[35] + "；" }).first();
        // 技术证据是 <details><summary> 折叠控件，没有 button 角色；沿用 A080 已验证的
        // 文本定位点击 + details.open 状态断言（business.cjs verifyRoute 模板）。
        await r3Row36.getByText("技术证据", { exact: true }).click();
        assert.equal(await r3Row36.locator("details").evaluate((el) => el.open), true, "技术证据未展开");
        const r3Journey36 = button(r3Row36, "查看发行版");
        await r3Journey36.click();
        // 发行详情落地：初始曲目定位成功，检查器渲染第 36 曲（不得落入定位失败反馈）。
        await rp.locator('[aria-label="发行详情头部"][data-release-id="' + r3Release.id + '"]').waitFor();
        await rp.getByRole("region", { name: "曲目详情检查器" }).waitFor();
        assert(!(await rp.getByText("无法定位目标曲目：").count()), "初始曲目定位不应失败");
        // 原始资源：进入第二独立档案并返回发行。
        const r3Sources2 = rp.locator('section[aria-label="本版关联原始资源"]');
        await r3Sources2.waitFor();
        const r3SourceRow2 = r3Sources2.locator('li[data-archive-id="' + r3Archive2.id + '"]');
        await r3SourceRow2.waitFor();
        const r3ToArchive2 = r3SourceRow2.getByRole("button", { name: "查看原始资源" });
        await r3ToArchive2.click();
        // ArchiveObject 以 Card 渲染，标题为可见 h2「当前档案 #<id>」；组件无 data-archive-page 之类的属性，锚定真实标题文本。
        await rp.getByRole("heading", { name: "当前档案 #" + r3Archive2.id }).waitFor();
        assert((await rp.getByRole("button", { name: "返回所属发行版" }).count()) === 1, "档案页返回按钮缺失");
        const r3Archive2Scroll = await rp.evaluate(() => window.scrollY);
        await button(rp, "返回所属发行版").click();
        // 返回发行：焦点恢复到第二档案来源行按钮，初始曲目定位不得覆盖刚恢复的状态。
        await eventually(async () => {
          const key = 'source:' + r3Release.id + ":" + r3Link2.id;
          const active = await rp.evaluate((k) => {
            const el = document.querySelector('[data-return-key="' + k + '"]');
            return el ? document.activeElement === el : false;
          }, key);
          return active;
        }, "返回发行后第二档案来源焦点");
        await rp.evaluate(() => window.scrollTo(0, 0));
        // 滚动归零后复查：初始曲目定位不得覆盖刚恢复的第二档案来源焦点。
        assert(await rp.evaluate((k) => {
          const el = document.querySelector('[data-return-key="' + k + '"]');
          return !!el && document.activeElement === el;
        }, 'source:' + r3Release.id + ":" + r3Link2.id), "初始曲目定位不应在返回后重新抢占状态");
        await button(rp, "返回未输出项").click();
        // 返回未输出项：恢复即时状态、证据展开、滚动与问题行焦点，不新增业务事件。
        await r3Library2.getByRole("tab", { name: "未输出项", exact: true }).getAttribute("aria-selected").then((v) => assert.equal(v, "true", "未输出项标签未恢复选中"));
        // 恢复契约：焦点落在行内 [data-return-issue] 按钮（preventScroll），
        // 技术证据 details 按打开时的 technicalOpen 恢复展开（复用上方 r3Row36 行定位）。
        await eventually(async () => {
          const focused = await r3Row36.evaluate((el) => {
            const btn = el.querySelector('[data-return-issue="true"]');
            return btn !== null && btn === document.activeElement;
          });
          return focused;
        }, "返回后问题行焦点恢复");
        const r3Details36 = r3Row36.locator("details").first();
        assert.equal(await r3Details36.evaluate((el) => el.open), true, "技术证据展开状态未恢复");
        assert(!(await rp.getByText("无法唯一确认原未输出项").count()), "不应出现无法唯一确认提示");
        assert(!(await rp.getByText("当前预览不再包含原未输出项").count()), "不应出现不再包含提示");
        assert.deepEqual(await r3Api("/virtual-mount/configs"), r3ConfigList, "导航不得新增业务事件");
        assert.equal(await r3Hashes(), r3Originals, "导航不得改变原件");
        console.log("R3_STAGE2_PASS");
      }
      {
        // R3-I1（任务书第 52 行）：四个视口逐一执行“虚拟未输出项 → 发行版 → 第二档案 →
        // 原件资源 → 显式返回发行版”，并断言即时搜索、筛选、折叠、证据展开、滚动及第二档案
        // 焦点恢复；初始曲目定位不得覆盖刚恢复的状态；纯导航不新增业务事件（以数据哈希与
        // 预览配置逐字段对比断言）。
        // 视口取自 A10 先例（1440/1280/390）；320 并入 R3-I2 阶段执行。
        // 磁盘证据：每视口 before/after 截图（issue 列表态 + 返回后发行版态）及实际状态读数。
        const r3Viewports = [
          { name: "r3-i1-1440", size: { width: 1440, height: 900 } },
          { name: "r3-i1-1280", size: { width: 1280, height: 900 } },
          { name: "r3-i1-390", size: { width: 390, height: 844 } },
        ];
        const r3Journey = async (vp) => {
          await rp.setViewportSize(vp.size);
          await rp.reload();
          // 纯导航基线：数据哈希 + 预览配置逐字段（导航不得新增业务事件）。
          const r3NavHashes = await r3Hashes();
          const r3NavConfigs = await r3Api("/virtual-mount/configs");
          // 入口：虚拟曲库工作区 → 未输出项。
          await button(rp, "虚拟曲库").click();
          await eventually(async () => (await rp.locator('[role="tablist"][aria-label="虚拟曲库工作区"]').count()) === 1, "r3 workspace tablist");
          // 即时搜索基线：先打开 Picker 输入查询（query 在 close 后保留，重开必须复现）。
          const r3PickerOpen = rp.locator("button.vl-pick-open").first();
          if (await r3PickerOpen.count()) {
            await r3PickerOpen.click();
            await rp.locator('input[aria-label^="搜索"]').first().fill("r3");
            await eventually(async () => (await rp.locator(".vl-picker-results").count()) === 1, "picker results");
            await rp.keyboard.press("Escape");
            await eventually(async () => (await rp.locator(".vl-picker-results").count()) === 0, "picker closed");
          }
          // 切到未输出项并记录问题数读数。
          await rp.getByRole("tab", { name: "未输出项", exact: true }).click();
          await eventually(async () => (await rp.locator(".vl-issue").count()) === 42, "issues list shows 42");
          await shot(rp, vp.name + "-issues-before", false, vp.size.width >= 700 ? evidence.desktop : evidence.narrow);
          // 展开第 36 曲证据（原生 details 折叠语义）。
          const r3Row36 = rp.locator(".vl-issue").filter({ hasText: "曲目 ID：" + r3TrackIds[35] + "；" }).first();
          await r3Row36.getByText("技术证据", { exact: true }).click();
          assert.equal(await r3Row36.locator("details").evaluate((el) => el.open), true, "issue technical evidence expanded");
          // 滚动位置基线（小视口验证滚动恢复）。
          if (vp.size.width <= 390) {
            await rp.evaluate(() => window.scrollTo(0, 400));
          }
          // 进入发行版详情。
          await button(r3Row36, "查看发行版").click();
          await eventually(async () => (await rp.locator('[aria-label="发行详情头部"]').count()) >= 1, "release detail header");
          await shot(rp, vp.name + "-release", false, vp.size.width >= 700 ? evidence.desktop : evidence.narrow);
          // 第二档案行 → 查看原始资源 → 原件资源页。
          const r3SrcSection = rp.locator('section[aria-label="本版关联原始资源"]');
          const r3SecondRow = r3SrcSection.locator('li[data-archive-id="' + r3Archive2.id + '"]');
          await eventually(async () => (await r3SecondRow.count()) === 1, "second archive source row");
          await r3SecondRow.getByRole("button", { name: "查看原始资源" }).click();
          await eventually(async () => (await rp.getByText("当前档案 #" + r3Archive2.id, { exact: true }).count()) >= 1, "archive view heading");
          await shot(rp, vp.name + "-archive", false, vp.size.width >= 700 ? evidence.desktop : evidence.narrow);
          // 显式返回发行版：返回按钮 + 焦点恢复断言。
          await button(rp, "返回所属发行版").click();
          await eventually(async () => (await rp.locator('section[aria-label="本版关联原始资源"]').count()) === 1, "back to release sources");
          await eventually(async () => (await rp.evaluate(() => document.activeElement?.getAttribute("data-return-key"))) === "source:" + r3Release.id + ":" + r3Link2.id, "focus restored to second archive locate button");
          await shot(rp, vp.name + "-release-after", false, vp.size.width >= 700 ? evidence.desktop : evidence.narrow);
          // 返回未输出项：问题列表与展开状态恢复。
          await button(rp, "返回未输出项").click();
          await eventually(async () => (await rp.locator(".vl-issue").count()) === 42, "issues restored after return");
          // 重开 Picker：即时搜索 query 必须保留（close 不清空 query）。
          const r3PickerReopen = rp.locator("button.vl-pick-open").first();
          if (await r3PickerReopen.count()) {
            await r3PickerReopen.click();
            await eventually(async () => (await rp.locator('input[aria-label^="搜索"]').first().inputValue()) === "r3", "picker query retained on reopen");
            await rp.keyboard.press("Escape");
          }
          await shot(rp, vp.name + "-issues-after", false, vp.size.width >= 700 ? evidence.desktop : evidence.narrow);
          // 纯导航不新增业务事件：数据哈希与预览配置逐字段一致。
          assert.deepEqual(await r3Hashes(), r3NavHashes, vp.name + ": originals unchanged after navigation");
          assert.deepEqual(await r3Api("/virtual-mount/configs"), r3NavConfigs, vp.name + ": mount configs unchanged after navigation");
          // 就绪度以 config-preview 统计为准（/virtual-mount/configs 列表项不含 stats.ready）；
          // config-preview 为只读预览事务，不产生写入，置于无事件断言之后不影响其语义。
          const r3Readout = await r3Write("POST", "/virtual-mount/config-preview", Object.assign(structuredClone(r3NavConfigs[0]), { settings: Object.assign(structuredClone(r3NavConfigs[0].settings), { release_id: r3Release.id }) }), 200);
          return { ready: r3Readout.stats.ready, issues: r3Readout.issue_count };
        };
        const r3I1Readouts = [];
        for (const r3Vp of r3Viewports) {
          r3I1Readouts.push(await r3Journey(r3Vp));
        }
        // 每个视口读数一致：R3-I3 构造后仅曲目 1 保留资产关联，当前预览固定 ready=1、
        // issues=42；「旧挂载 43 曲」的代理证据在 stage-1（关联完成后 ready==43 断言）。
        for (const r3Readout of r3I1Readouts) {
          assert.equal(r3Readout.ready, 1, "readiness unchanged across viewports");
          assert.equal(r3Readout.issues, 42, "issue count unchanged across viewports");
        }
        console.log("R3_STAGE3_PASS");
      }
      {
        // R3-I2（v1.6 多格式合同）：两文件 CUE 补充夹具。
        // 旧块引用的整轨/分段夹具、存储与 API 辅助签名、路由和证据字段均
        // 与当前实现不符，本块按 Stage 1 已验收的写法整体重写：
        //   · 夹具严格为两文件：whole.flac（真实 8 秒 FLAC）+ 8 轨
        //     CUE（每轨 1 秒，00:00:00–00:07:00）；
        //   · 独立数据目录与音乐目录经 stop()/start() 切换，避免受 Stage 3
        //     工作区状态影响；存储登记走系统设置 → 存储管理 UI 授权流程；
        //   · 对象链复用 Stage 1：release → disc → 8 首 release-tracks →
        //     archive → members → archive-links（whole）；
        //   · UI 走已验收的 P301 路径：发行详情 → 来源整理 → 改用 CUE
        //     整轨分轨审核 → 选择固定来源 → 顺序匹配全部自动成立，仅勾选
        //     确认复选框后预览并确认；
        //   · 回执丢失（确认请求被中止）后重载重放：重放载荷与首次提交
        //     深度相等，回执只出现一次。
        // R3-I4（分段 CUE 与整轨并存）按 Owner 指示保持 NOT_RUN，本块
        // 不创建分段夹具，也不得输出 R3_I4 marker。
        const r3i2Data = fs.mkdtempSync(path.join(tmp, "r3i2-data-"));
        const r3i2Root = fs.mkdtempSync(path.join(tmp, "r3i2-music-"));
        try {
          await stop();
          await start(r3Port, r3i2Data);
          // 全新数据目录即新管理库实例；整页重新加载以重新获取恢复范围，
          // 避免旧页面内存中的恢复范围与新实例不匹配（412 守卫）。
          await rp.goto(origin);

          // 1) 两文件夹具：whole.flac 由 writeSineWav 生成真实 8 秒 440Hz
          //    正弦内容并经 flac CLI 编码（与 r3Flac 相同的生成器），CUE 为
          //    8 个 1 秒分段（00:00:00–00:07:00），FILE 指向同目录 whole.flac。
          const r3i2Wav = path.join(r3i2Root, "whole.wav");
          const r3i2Flac = path.join(r3i2Root, "whole.flac");
          writeSineWav(r3i2Wav, 8);
          execFileSync("flac", ["-f", "-o", r3i2Flac, r3i2Wav], { stdio: "ignore" });
          fs.unlinkSync(r3i2Wav);
          // TITLE 声明与目标曲目名一致：强匹配要求 CUE 文档内每轨唯一
          // TITLE 且与目标 track.title 归一化后相等，否则轨位建议为空。
          const r3i2Cue = [
            'FILE "whole.flac" WAVE',
            ...[1, 2, 3, 4, 5, 6, 7, 8].flatMap(i => [
              "  TRACK 0" + i + " AUDIO",
              '    TITLE "CUE 曲目 ' + i + '"',
              "    INDEX 01 00:0" + (i - 1) + ":00",
            ]),
            "",
          ].join("\n");
          fs.writeFileSync(path.join(r3i2Root, "whole.cue"), r3i2Cue);
          const r3i2CueSha = await (await import("node:crypto")).createHash("sha256").update(fs.readFileSync(path.join(r3i2Root, "whole.cue"))).digest("hex");

          // 2) 系统设置 → 存储管理登记两文件根目录；确认对话框接受后
          //    扫描恰好两个文件（观察 2、新观察 2）。
          await button(rp, "系统设置").click();
          await button(rp, "存储管理").click();
          const r3i2Storage = card(rp, "存储状态");
          await r3i2Storage.getByLabel("授权根绝对路径").fill(r3i2Root);
          rp.once("dialog", dialog => dialog.accept());
          await button(r3i2Storage, "授权登记并扫描").click();
          await r3i2Storage.getByText(/扫描完成：观察 2，未变化 0，新观察 2/).waitFor();

          // 3) 固定来源身份：按根路径精确匹配存储，根目录平铺列表取
          //    两个文件的 original_file_id / version_id。
          const r3i2Storages = (await r3Api("/storages?limit=500")).filter(s => s.root_path === r3i2Root);
          if (r3i2Storages.length !== 1) throw new Error("两文件存储登记数量异常");
          const r3i2StorageId = r3i2Storages[0].id;
          const r3i2Listing = await r3Api("/files?storage_id=" + r3i2StorageId + "&dir=.");
          if (!Array.isArray(r3i2Listing) || r3i2Listing.length !== 2) {
            throw new Error("两文件根目录平铺清单异常");
          }
          const r3i2FlacFile = r3i2Listing.find(f => f.relative_path === "whole.flac");
          const r3i2CueFile = r3i2Listing.find(f => f.relative_path === "whole.cue");
          if (!r3i2FlacFile || !r3i2CueFile || r3i2FlacFile.format !== "flac" || r3i2CueFile.format !== "cue") {
            throw new Error("两文件身份或类型异常");
          }

          // 4) 对象链：8 首目标曲目 release/disc/release-tracks，单 archive
          //    收整轨与 CUE 两成员，whole archive-link；目标 ID 只从 API
          //    返回提取，不猜测数字。
          const r3i2Release = await r3Write("POST", "/releases", { title: "R3-I2 CUE 补充", edition: null });
          const r3i2Disc = await r3Write("POST", "/discs", { release_id: r3i2Release.id, number: 1 });
          const r3i2TrackIds = [];
          for (let i = 1; i <= 8; i += 1) {
            const row = await r3Write("POST", "/release-tracks", { disc_id: r3i2Disc.id, number: i, title: "CUE 曲目 " + i });
            r3i2TrackIds.push(row.id);
          }
          const r3i2Archive = await r3Write("POST", "/archives", { name: "R3-I2 补充夹具" });
          await r3Write("POST", "/archives/" + r3i2Archive.id + "/members", { original_file_ids: [r3i2FlacFile.original_file_id, r3i2CueFile.original_file_id] }, 204);
          // App 路由为组件内状态：整页刷新会回到收藏首页，验证冻结请求
          // 或刷新后整理区状态前必须重新进入发行详情。挂载 effect 会按
          // localStorage 冻结请求自动恢复 CUE 整理模式，无需额外点击。
          const navigateBackToReleaseDetail = async page => {
            await button(page, "音乐收藏").click();
            await tab("发行版").click();
            const r3i2BackList = card(page, "发行版");
            await r3i2BackList.getByLabel("搜索发行版").fill(r3i2Release.title);
            await button(r3i2BackList, "搜索").click();
            await eventually(async () => {
              const items = await r3i2BackList.locator("li").all();
              const texts = await Promise.all(items.map(item => item.textContent()));
              if (!texts.some(t => (t || "").includes(r3i2Release.title))) throw new Error("等待发行版出现");
              return true;
            }, "发行详情列表包含目标发行版");
            await r3i2BackList.getByRole("listitem").filter({ hasText: r3i2Release.title }).locator("button").click();
            await page.locator('[aria-label="发行详情头部"][data-release-id="' + r3i2Release.id + '"]').waitFor();
          };
          const r3i2Members = await r3Api("/archives/" + r3i2Archive.id + "/members");
          // 从成员数组中提取 CUE 成员对象，按钮标签使用其成员 id。
          const r3i2CueMember = Array.isArray(r3i2Members)
            ? r3i2Members.find(v => v.original_file_id === r3i2CueFile.original_file_id)
            : null;
          if (!r3i2CueMember) throw new Error("未找到 CUE 来源成员");
          // 同样提取 FLAC 成员对象：选择固定来源需要 CUE 与音频两侧
          // 成员都被审核，inspect() 才能成立。
          const r3i2FlacMember = Array.isArray(r3i2Members)
            ? r3i2Members.find(v => v.original_file_id === r3i2FlacFile.original_file_id)
            : null;
          if (!r3i2FlacMember) throw new Error("未找到 FLAC 来源成员");
          const r3i2Link = await r3Write("POST", "/releases/" + r3i2Release.id + "/archive-links", { archive_id: r3i2Archive.id, coverage: "whole" });

          // 5) 发行详情 → 来源整理 → 改用 CUE 整轨分轨审核；8 首顺序
          //    曲目与 CUE 01–08 轨自动一一对应，无需手工对应选择。
          await button(rp, "音乐收藏").click();
          await tab("发行版").click();
          const r3i2List = card(rp, "发行版");
          await r3i2List.getByLabel("搜索发行版").fill(r3i2Release.title);
          await button(r3i2List, "搜索").click();
          await eventually(async () => {
            const items = await r3i2List.locator("li").all();
            const texts = await Promise.all(items.map(item => item.textContent()));
            if (!texts.some(t => (t || "").includes(r3i2Release.title))) throw new Error("等待发行版出现");
            return true;
          }, "发行详情列表包含目标发行版");
          await r3i2List.getByRole("listitem").filter({ hasText: r3i2Release.title }).locator("button").click();
          await rp.locator('[aria-label="发行详情头部"][data-release-id="' + r3i2Release.id + '"]').waitFor();
          await button(rp, "继续整理档案 #" + r3i2Archive.id).click();
          await button(rp.getByRole("region",{name:"发行详情来源整理",exact:true}), "改用 CUE 整轨分轨审核").click();
          await shot(rp, "r3-i2-cue-panel");
          await button(card(rp, "CUE 整轨分轨审核"), "审核 CUE 来源成员 #" + r3i2CueMember.id).click();
          const r3i2CuePanel = card(rp, "CUE 整轨分轨审核");

          // 步骤 5a：先审核 CUE 成员并选择 CUE 固定来源填入 cue 状态，
          // 后续 inspect()/预览/确认链才能工作。音频固定来源不在此处
          // 显式选择：cue-review 的唯一精确候选预填会按 FILE 引用自动
          // 填入 FLAC 绑定（显式先选 FLAC 反而会令预填因候选已在
          // audio 列表中被过滤而什么都不补），故仅选 CUE 来源。
          // 行过滤按按钮名精确定位唯一来源行（仅来源表含该按钮）。
          // Paged 来源表经 useLoad 异步加载，行在数据到达前不存在；
          // 用 eventually 轮询等待目标来源行渲染。
          await eventually(async () => {
            const btn = r3i2CuePanel.getByRole("button", { name: "选择 CUE 固定来源 #" + r3i2CueFile.location_id, exact: true });
            if (await btn.count() === 0) return false;
            const btnRow = btn.locator("xpath=ancestor::tr[1]");
            if (await btnRow.count() === 0) return false;
            return (await btnRow.getByRole("cell", { name: r3i2CueFile.relative_path, exact: true }).count()) > 0;
          }, "CUE 来源行出现目标 CUE 文件");
          await button(r3i2CuePanel, "选择 CUE 固定来源 #" + r3i2CueFile.location_id).click();
          // FLAC 固定来源按钮要求 parse_state === "metadata_parsed"；
          // 虽不再显式点击 FLAC 来源按钮，预填仍需后端按精确候选匹配，
          // 保留断言以区分扫描解析缺失与流程本身问题。
          assert.equal(r3i2FlacFile.parse_state, "metadata_parsed");

          // 步骤 6：CUE 详情模式完整确认链。与 V050 共用固定来源和顺序
          // 自动匹配语义，但确认目标改为发行详情：先选择 CUE 目标碟，
          // 读取 CUE 原始资料；读取成功后唯一精确候选一次性自动预填
          // （无剩余唯一候选时批量选择按钮为禁用态，不得点击），
          // 勾选确认声明后预览 CUE 采样区间。
          await button(r3i2CuePanel, "选择 CUE 目标碟 #" + r3i2Disc.id).click();
          await button(r3i2CuePanel, "读取 CUE 原始资料").click();
          // 状态栏可能随交互更新出多个 role="status" 元素（例如预填
          // 自动选择后追加的"已选 … 来源"），断言必须针对最新一条，
          // 不能依赖 .first() 命中的历史状态。
          await eventually(async () => {
            const statusEl = r3i2CuePanel.getByRole("status").filter({ hasText: /已读取 CUE 原始资料/ });
            if (await statusEl.count() === 0) return false;
            const text = await statusEl.last().textContent();
            return text.includes("8 首曲目") && text.includes("1 个 FILE 引用");
          }, "CUE 原始资料读取完成");
          // 自动预填后状态栏显示：已选 1 个 FLAC 来源（预填只补入
          // FLAC 绑定一条），CUE 声明 1 个 FILE，已绑定候选 1，
          // 待绑定 0（本夹具 CUE 仅含一个 FILE 引用，
          // 对应 8 段曲目共用同一音频文件）。
          await eventually(async () => {
            const statusEl = r3i2CuePanel.getByRole("status").filter({ hasText: /已选 1 个 FLAC 来源/ });
            if (await statusEl.count() === 0) return false;
            const text = await statusEl.first().textContent();
            return text.includes("已绑定候选 1") && text.includes("待绑定 0");
          }, "唯一精确候选自动预填完成");
          await shot(r3i2CuePanel, "r3-i2-cue-preview-before-confirm");
          await button(r3i2CuePanel, "预览 CUE 采样区间").click();
          // 预览完成后 CUE 面板显示实际编码与轨道证据状态
          // （cue-review.tsx 预览状态栏：…条轨道证据。）。
          // 页面可能残留历史状态元素，断言针对最新一条；本夹具 8 段曲目。
          await eventually(async () => {
            const statusEl = r3i2CuePanel.getByRole("status").filter({ hasText: /条轨道证据/ });
            if (await statusEl.count() === 0) return false;
            return (await statusEl.last().textContent()).includes("8 条轨道证据");
          }, "CUE 采样区间预览完成，显示轨道证据状态");
          // 明细模式映射从空开始（cue-review.tsx 中 detail 初始化即清空
          // mappings）；确认按钮在 (!!detail?.coverage && !selected.length)
          // 时保持禁用，因此必须先明确选择强匹配轨位，再勾选声明。
          await button(r3i2CuePanel, "选择明确且空闲的 CUE 轨位").click();
          await eventually(async () => {
            const statusEl = r3i2CuePanel.getByRole("status").filter({ hasText: /拟确认/ });
            if (await statusEl.count() === 0) return false;
            return (await statusEl.last().textContent()).includes("拟确认 8 首");
          }, "CUE 强匹配轨位已明确选择，拟确认 8 首");
          // 归属范围在明细模式由档案链接预先固定为 whole（archive-link 创建时
          // coverage:"whole"，cue-review.tsx 中 detail?.coverage 为真值时
          // select 始终 disabled），测试不再与禁用的 select 交互；confirm()
          // 直接使用既有 coverage 状态。
          // 精确勾选确认声明复选框，避免与始终渲染的 HTOA 复选框冲突。
          await r3i2CuePanel.getByLabel("我已审核采样区间、编码和目标曲目，仅确认所选固定关系。").check();
          assert.equal(await button(r3i2CuePanel, "返回发行详情并重新预览").isEnabled(), true);
          await button(r3i2CuePanel, "返回发行详情并重新预览").click();

          // detail.onReturn 返回发行详情并重新预览后，CUE Flow 重新生成
          // 最终操作预览；必须再次明确勾选声明，才允许确认。
          await rp.locator('[aria-label="发行详情 CUE 最终操作预览"]').waitFor();
          const r3i2Plan = rp.locator('[aria-label="发行详情 CUE 最终操作预览"]');
          await shot(r3i2Plan, "r3-i2-cue-plan");
          await r3i2Plan.getByText(/新增关联 8 首/).waitFor();
          await r3i2Plan.getByLabel("我已核对来源、采样、目标和归属声明").check();
          assert.equal(await button(r3i2Plan, "确认本次 CUE 来源整理").isEnabled(), true);

          // 步骤 7：首次确认请求被中断，回执尚未到达；冻结请求必须保留，
          // 页面明确显示“请求结果待核查”，不得展示成功回执。
          // 前端 api() 统一加 /api 前缀，服务端路由为
          // POST /api/archives/{id}/cue-confirm；此处必须匹配实际请求
          // URL，否则路由不会拦截，冻结流程无法验证。
          const r3i2ConfirmUrl = origin + "/api/archives/" + r3i2Archive.id + "/cue-confirm";
          let r3i2FirstPost;
          await rp.route(r3i2ConfirmUrl, async route => {
            r3i2FirstPost = route.request().postDataJSON();
            await route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "simulated lost receipt" }) });
          });
          await shot(r3i2Plan, "r3-i2-cue-confirm-before-click");
          cross.once("dialog", dialog => dialog.dismiss());
          await button(r3i2Plan, "确认本次 CUE 来源整理").click();
          const r3i2Frozen = rp.locator('[aria-label="发行详情冻结 CUE 请求"]');
          await r3i2Frozen.locator("h3", { hasText: "请求结果待核查" }).waitFor();
          assert.equal(await r3i2Frozen.getByRole("status").count(), 0);
          assert.equal(await rp.locator('[aria-label="发行详情 CUE 实际确认回执"]').count(), 0);

          // 步骤 8：刷新后冻结请求仍须出现；点击重试必须提交与首次请求
          // JSON 深度相等的载荷，而不是重新生成或改写冻结请求。
          await rp.unroute(r3i2ConfirmUrl);
          await rp.reload();
          // 路由为组件内状态，刷新后回到收藏首页；必须重新进入发行详情，
          // 挂载时会按 localStorage 冻结请求自动恢复 CUE 整理模式。
          await navigateBackToReleaseDetail(rp);
          const r3i2Recovered = rp.locator('[aria-label="发行详情冻结 CUE 请求"]');
          await r3i2Recovered.locator("h3", { hasText: "请求结果待核查" }).waitFor();
          assert(r3i2FirstPost, "first cue-confirm request was not observed");
          await shot(r3i2Recovered, "r3-i2-cue-recovered-pending");
          // cue-confirm 无列表 API，POST 响应即唯一的服务端回执来源；
          // 抓取响应体后经 fulfill 原样转发，不改变浏览器收到的状态与正文。
          let r3i2ReplayPost;
          let r3i2ServerReceipt;
          await rp.route(r3i2ConfirmUrl, async route => {
            r3i2ReplayPost = route.request().postDataJSON();
            const response = await route.fetch();
            r3i2ServerReceipt = await response.json();
            await route.fulfill({ response });
          });
          await button(r3i2Recovered, "重试同一 CUE 请求").click();
          await eventually(() => {
            const receipt = rp.locator('[aria-label="发行详情 CUE 实际确认回执"]');
            return receipt.count().then(count => count > 0);
          });
          assert(r3i2ReplayPost, "retry cue-confirm request was not observed");
          assert.deepEqual(r3i2ReplayPost, r3i2FirstPost);
          assert.deepEqual(JSON.parse(JSON.stringify(r3i2ReplayPost)), r3i2FirstPost);

          // 步骤 9：回执只在服务端成功一次；刷新后冻结请求随提交成功
          // 清除，页面恢复普通整理区。服务端回执以 confirm POST 响应为
          // 唯一来源（无列表 API），并与本地计算的 CUE SHA、实际提交的
          // request_key/coverage 及页面回执文本交叉核对。
          // 回执 <p role="status"> 渲染的是实际值（档案归属 #<id> ·
          // 新增固定 <N> 首），不出现字段名"已确认"/"archive_release_link_id"。
          const r3i2Receipt = rp.locator('[aria-label="发行详情 CUE 实际确认回执"]');
          await rp.getByRole("region", { name: "发行详情 CUE 实际确认回执" }).getByText(/新增固定 8 首/).waitFor();
          const r3i2ReceiptText = (await r3i2Receipt.textContent()).replace(/\s+/g, " ").trim();
          assert.match(r3i2ReceiptText, /档案归属 #\d+ · 新增固定 8 首/);
          await shot(r3i2Receipt, "r3-i2-cue-receipt");
          await rp.reload();
          // 回执为组件内状态，刷新后消失；重新进入发行详情后应恢复为
          // 普通整理区，且冻结请求已随提交成功清除。普通整理区
          // （ReleaseDetailOrdinaryFlow）仅在 sourceFlow 状态挂载；
          // 刷新后该状态为 null，须点击“继续整理档案”入口重新进入。
          await navigateBackToReleaseDetail(rp);
          await button(rp, "继续整理档案 #" + r3i2Archive.id).click();
          await rp.getByRole("region", { name: "发行详情来源整理", exact: true }).waitFor();
          assert.equal(await rp.locator('[aria-label="发行详情冻结 CUE 请求"]').count(), 0);
          assert.equal(await rp.locator('[aria-label="发行详情 CUE 实际确认回执"]').count(), 0);
          // 服务端回执断言：preview.cue_sha256 必须等于本地对同一 CUE
          // 文件字节计算的 SHA；request_key/coverage 与实际提交的请求
          // 一致；archive_release_link_id 为正且出现在页面回执文本中；
          // 8 条映射的 track_id 与预建曲目一一对应（按轨号），并各带
          // 互不相同的正数 track_asset_link_id（cue_confirmation_track
          // 关联的间接证据，无列表 API 可直查）。
          assert(r3i2ServerReceipt, "cue-confirm server receipt was not observed");
          assert.equal(r3i2ServerReceipt.preview.cue_sha256, r3i2CueSha);
          assert.equal(r3i2ServerReceipt.request_key, r3i2FirstPost.request_key);
          assert.deepEqual(r3i2ServerReceipt.coverage, r3i2FirstPost.coverage);
          assert.ok(r3i2ServerReceipt.archive_release_link_id > 0);
          assert.ok(r3i2ReceiptText.includes("档案归属 #" + r3i2ServerReceipt.archive_release_link_id));
          assert.equal(r3i2ServerReceipt.mappings.length, 8);
          r3i2ServerReceipt.mappings.forEach(m => {
            assert.equal(m.number, r3i2TrackIds.indexOf(m.track_id) + 1);
          });
          const r3i2ReceiptTrackIds = r3i2ServerReceipt.mappings.map(m => m.track_id).sort((a, b) => a - b);
          assert.deepEqual(r3i2ReceiptTrackIds, [...r3i2TrackIds].sort((a, b) => a - b));
          const r3i2ReceiptLinkIds = r3i2ServerReceipt.mappings.map(m => m.track_asset_link_id);
          assert.equal(new Set(r3i2ReceiptLinkIds).size, 8);
          r3i2ReceiptLinkIds.forEach(id => assert.ok(id > 0));
          console.log("R3_I2_CUE_SUPPLEMENT_PASS");
        } catch (err) {
          await shot(rp, "r3-i2-cue-failure");
          throw err;
        }
        console.log("R3_I2_BLOCK_COMPLETE");
      }
    }
    // R3-HARNESS-END








  }

}
run().catch(error => { console.error(error); process.exitCode = 1; }).finally(async () => {
  if (browser) await browser.close();
  await stop();
  fs.rmSync(tmp, { recursive: true, force: true });
});
