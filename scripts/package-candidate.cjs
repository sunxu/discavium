// 复用 CI 已构建的单文件程序，不重新编译，不读取用户数据。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const net = require("node:net");
const { createHash } = require("node:crypto");
const { execFileSync, spawn } = require("node:child_process");

const input = path.resolve(process.argv[2]);
const output = path.resolve(process.argv[3]);
const expected = process.env.GITHUB_SHA;
assert.match(expected ?? "", /^[0-9a-f]{40}$/);
const go = key => execFileSync("go", ["env", key], { encoding: "utf8" }).trim();
const platform = go("GOOS"), arch = go("GOARCH");
const filename = platform === "windows" ? "discavium.exe" : "discavium";
fs.mkdirSync(output);
const binary = path.join(output, filename);
fs.copyFileSync(input, binary, fs.constants.COPYFILE_EXCL);
if (platform !== "windows") fs.chmodSync(binary, 0o755);
const cli = (...args) => JSON.parse(execFileSync(binary, args, { encoding: "utf8" }));
const version = cli("-version");
assert.equal(version.revision, expected);
assert.equal(version.modified, false);
assert.equal(version.os, platform);
assert.equal(version.arch, arch);
assert.equal(version.cgo_enabled, "0");
assert.equal(version.embedded_web, true);
const bytes = fs.readFileSync(binary);
const apeFilename = platform === "windows" ? "discavium-ape.exe" : "discavium-ape";
assert.ok(path.isAbsolute(process.env.APE_PACKAGE_HELPER ?? ""), "缺少同一原生构建的 APE 组件");
const apeBinary = path.join(output, apeFilename);
fs.copyFileSync(process.env.APE_PACKAGE_HELPER, apeBinary, fs.constants.COPYFILE_EXCL);
if (platform !== "windows") fs.chmodSync(apeBinary, 0o755);
const apeBytes = fs.readFileSync(apeBinary);
const apeComponent = { filename: apeFilename, sdk: "13.61", bytes: apeBytes.length, sha256: createHash("sha256").update(apeBytes).digest("hex") };
assert.equal(apeComponent.sha256, process.env.APE_HELPER_SHA256, "组件实际摘要必须与主程序构建输入一致");
assert.equal(apeComponent.sha256, version.ape_helper_sha256, "组件实际摘要必须与候选主程序运行时报告的构建身份一致");
const manifest = { ...version, filename, bytes: bytes.length, sha256: createHash("sha256").update(bytes).digest("hex"), components: [apeComponent] };
fs.writeFileSync(path.join(output, "manifest.json"), JSON.stringify(manifest, null, 2) + "\n", { flag: "wx" });
fs.copyFileSync("docs/INSTALL_UPGRADE.md", path.join(output, "INSTALL_UPGRADE.md"), fs.constants.COPYFILE_EXCL);
require("./package-notices.cjs")(binary, output);
const temp = fs.mkdtempSync(path.join(os.tmpdir(), "discavium-delivery-"));
const data = path.join(temp, "data");
fs.mkdirSync(data);
let child, origin;
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
async function port() {
  return new Promise((resolve, reject) => {
    const listener = net.createServer();
    listener.once("error", reject);
    listener.listen(0, "127.0.0.1", () => {
      const value = listener.address().port;
      listener.close(() => resolve(value));
    });
  });
}
async function get(route) {
  const response = await fetch(origin + route, { signal: AbortSignal.timeout(2000) });
  assert.equal(response.status, 200, route);
  return response;
}
async function start() {
  const p = await port();
  origin = "http://127.0.0.1:" + p;
  child = spawn(binary, ["-data-dir", data, "-port", String(p)], { cwd: temp, stdio: ["ignore", "ignore", "inherit"] });
  for (let i = 0; i < 60; i++) {
    if (child.exitCode !== null || child.signalCode !== null) throw new Error("候选进程提前退出");
    try { if ((await (await get("/api/health")).json()).status === "ok") return; } catch {}
    await sleep(100);
  }
  throw new Error("候选服务未就绪");
}
async function stop() {
  if (!child) return;
  const c = child; child = undefined;
  if (c.exitCode !== null || c.signalCode !== null) return;
  const exited = new Promise(resolve => c.once("exit", resolve));
  // Windows Node 无法发真正控制台 Ctrl+C；这里只终止隔离的空闲测试进程，
  // 不把此 smoke 视为 Windows 正常卸载/升级验收。
  c.kill("SIGINT");
  let timer;
  try {
    await Promise.race([
      exited,
      new Promise(resolve => { timer = setTimeout(resolve, 5000); }),
    ]);
  } finally {
    clearTimeout(timer);
  }
  if (c.exitCode === null && c.signalCode === null) { c.kill("SIGKILL"); await exited; }
}
async function test() {
  assert.throws(() => cli("-version", "-data-dir", data), "version 不接受管理操作参数");
  assert.equal(fs.readdirSync(data).length, 0, "version 不打开管理库");
  const archive = cli("-data-dir", data, "-create-archive", "delivery fixture");
  assert.ok(archive.id > 0);
  await start();
  const index = await (await get("/")).text();
  assert.match(index, /Discavium/);
  const assets = [...index.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map(v => v[1]);
  assert.ok(assets.length > 0);
  for (const asset of assets) assert.ok((await (await get(asset)).arrayBuffer()).byteLength > 0);
  const diag = await (await get("/api/system/diagnostics")).json();
  assert.deepEqual(diag.build, version);
  assert.ok(diag.database_available);
  const before = await (await get("/api/archives")).json();
  assert.ok(before.some(v => v.id === archive.id));
  await stop();
  await start();
  assert.deepEqual(await (await get("/api/archives")).json(), before);
  await stop();
  const backup = cli("-data-dir", data, "-backup");
  assert.deepEqual(cli("-verify-backup", backup.directory), backup.manifest);
  assert.equal(createHash("sha256").update(fs.readFileSync(binary)).digest("hex"), manifest.sha256);
  console.log("V08_DELIVERY_CANDIDATE_PASS os=" + platform + " arch=" + arch + " revision=" + expected + " native=true embedded_web=true restart=true backup=true sha256=true");
}
test().catch(e => { console.error(e); process.exitCode = 1; }).finally(async () => { await stop(); fs.rmSync(temp, { recursive: true, force: true }); });
