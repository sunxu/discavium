// 只收集当前构建的许可及通知原文，不改业务、不引入依赖。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { createHash } = require("node:crypto");

module.exports = function collectNotices(binary, output) {
  const go = (...args) => execFileSync("go", args, { encoding: "utf8" }).trim();
  const dest = path.join(output, "third-party-licenses");
  fs.mkdirSync(dest);
  const files = new Map();
  const noticeName = /^(licen[cs]e|copying|notice|copyright|patents)(?:$|[._ -])/i;
  function within(root, dir) {
    const rel = path.relative(root, dir);
    return rel === "" || (!path.isAbsolute(rel) && rel !== ".." && !rel.startsWith(".." + path.sep));
  }
  function copy(source, relative) {
    const target = path.resolve(dest, relative);
    assert.ok(within(dest, target) && target !== dest, "许可输出路径越界");
    const data = fs.readFileSync(source);
    assert.ok(data.length > 0, "空许可文件: " + source);
    const key = path.relative(dest, target).split(path.sep).join("/");
    const sha256 = createHash("sha256").update(data).digest("hex");
    if (files.has(key)) {
      assert.equal(files.get(key), sha256, "许可输出冲突: " + key);
      return;
    }
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.copyFileSync(source, target, fs.constants.COPYFILE_EXCL);
    assert.equal(createHash("sha256").update(fs.readFileSync(target)).digest("hex"), sha256);
    files.set(key, sha256);
  }
  function copyDir(dir, relative) {
    const names = fs.readdirSync(dir, { withFileTypes: true }).filter(v => v.isFile() && noticeName.test(v.name));
    for (const item of names) copy(path.join(dir, item.name), path.join(relative, item.name));
    return names;
  }
  function rootNotices(dir, relative) {
    assert.ok(copyDir(dir, relative).some(v => /^(licen[cs]e|copying)/i.test(v.name)), "未取得许可正文: " + relative);
  }
  // 以实际原生二进制模块记录为准；不把完整 go.sum 当作发行清单。
  const build = go("version", "-m", binary);
  assert.ok(!build.split(/\r?\n/).some(line => /^\s*=>\s/.test(line)), "替换模块需单独核查");
  const modules = build.split(/\r?\n/).filter(line => /^\s*dep\s/.test(line)).map(line => {
    const [, name, version] = line.trim().split(/\s+/);
    assert.ok(name && version);
    const mod = JSON.parse(go("mod", "download", "-json", name + "@" + version));
    assert.equal(mod.Path, name);
    assert.equal(mod.Version, version);
    assert.ok(mod.Dir && !mod.Error);
    const root = path.resolve(mod.Dir), relative = path.join("go", name + "@" + version);
    rootNotices(root, relative);
    return { name, version, root, relative };
  });
  assert.ok(modules.length > 0);
  const goRoot = path.resolve(go("env", "GOROOT"));
  rootNotices(goRoot, path.join("go", "stdlib"));
  // 补充实际构建包目录向上至模块根/工具链根的附加许可。
  const roots = [...modules, { root: goRoot, relative: path.join("go", "stdlib") }];
  const seen = new Set();
  for (const raw of go("list", "-mod=readonly", "-deps", "-f", "{{.Dir}}", "./cmd/discavium").split(/\r?\n/)) {
    if (!raw.trim()) continue;
    let dir = path.resolve(raw);
    const root = roots.find(v => within(v.root, dir));
    if (!root) continue; // 自身源码及未链接模块不计为实际二进制模块。
    while (within(root.root, dir) && !seen.has(dir)) {
      seen.add(dir);
      copyDir(dir, path.join(root.relative, path.relative(root.root, dir)));
      if (dir === root.root) break;
      dir = path.dirname(dir);
    }
  }
  // Vite 7 自带 build.license，复用构建时报告；CSS 与生成辅助代码另外保守纳入。
  const web = path.resolve("web");
  const lock = JSON.parse(fs.readFileSync(path.join(web, "package-lock.json"), "utf8")).packages;
  const report = path.resolve("cmd/discavium/web/dist/.vite/license.json");
  const bundled = JSON.parse(fs.readFileSync(report, "utf8"));
  assert.ok(Array.isArray(bundled) && bundled.length > 0, "未取得前端 bundle 许可报告");
  const selected = new Set(Object.keys(lock).filter(k => k && !lock[k].dev));
  for (const name of ["tailwindcss", "vite"]) selected.add("node_modules/" + name);
  for (const entry of bundled) {
    assert.ok(entry.name && entry.version, "无法识别前端许可报告记录");
    const matches = Object.keys(lock).filter(k => k && k.endsWith("node_modules/" + entry.name) && lock[k].version === entry.version);
    assert.ok(matches.length > 0, "前端实际依赖未在锁文件找到: " + entry.name);
    for (const k of matches) selected.add(k);
  }
  const webEntries = [...selected].sort().map(k => {
    const meta = lock[k];
    assert.ok(meta && meta.version, "依赖未锁定: " + k);
    const dir = path.resolve(web, k);
    assert.ok(within(web, dir));
    const pkg = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
    assert.equal(pkg.version, meta.version);
    assert.equal(pkg.license, meta.license);
    // 当前已核查的宽松许可证；新增许可类型需明确审核，不能静默遗漏。
    assert.ok(["MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "0BSD"].includes(meta.license), "需另行核查前端许可: " + k + " " + meta.license);
    const relative = path.join("web", k);
    rootNotices(dir, relative);
    return { name: pkg.name, version: pkg.version, license: meta.license, directory: relative.split(path.sep).join("/") };
  });
  copy(report, "web-bundle-license.json");
  copy("native/ape/SDK-LICENSE.txt", "native/monkeys-audio-13.61/License.txt");
  fs.copyFileSync("LICENSE", path.join(output, "LICENSE"), fs.constants.COPYFILE_EXCL);
  assert.deepEqual(fs.readFileSync(path.join(output, "LICENSE")), fs.readFileSync("LICENSE"));
  const index = {
    go_version: go("env", "GOVERSION"),
    go_modules: modules.map(({ name, version, relative }) => ({ name, version, directory: relative.split(path.sep).join("/") })),
    web_packages: webEntries,
    files: [...files].sort(([a], [b]) => a.localeCompare(b)).map(([file, sha256]) => ({ file, sha256 })),
  };
  fs.writeFileSync(path.join(dest, "manifest.json"), JSON.stringify(index, null, 2) + "\n", { flag: "wx" });
  const notice = "# 第三方许可 / Third-party notices\n\nDiscavium 自身许可见 LICENSE。第三方组件各自的许可与通知仍适用；下列文件保留上游原文。\n\n" +
    "APE 解码组件：Monkey’s Audio SDK 13.61（BSD-3-Clause），原文见 third-party-licenses/native/monkeys-audio-13.61/。\n\n" +
    "Go 标准库及实际二进制模块：" + index.go_version + "；原文见 third-party-licenses/go/。\n\n" +
    modules.map(v => "- " + v.name + " " + v.version).join("\n") + "\n\n" +
    "前端依赖（Vite bundle 报告与保守补充的锁定生产依赖、Tailwind CSS、Vite 辅助代码）：" + "\n\n" +
    webEntries.map(v => "- " + v.name + " " + v.version + " — " + v.license).join("\n") +
    "\n\n原文及实际 bundle 报告见 third-party-licenses/；manifest.json 记录各文件 SHA-256。FUSE3、macFUSE、WinFsp 作为外部系统依赖，不随本包分发。收集结果供正式分发前审核，不是完整法律或安全审计。\n";
  fs.writeFileSync(path.join(output, "THIRD_PARTY_NOTICES.md"), notice, { flag: "wx" });
  console.log("DELIVERY_NOTICES_PASS go_modules=" + modules.length + " web_packages=" + webEntries.length + " bundled=" + bundled.length + " notice_files=" + files.size);
};
