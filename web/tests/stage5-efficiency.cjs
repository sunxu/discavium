// 有限实际浏览器操作次数对照；不将脚本耗时或点击数当作真人耗时或认知负担。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { spawn } = require("node:child_process");
const { chromium } = require("playwright");

const binaries = { old: path.resolve(process.argv[2]), current: path.resolve(process.argv[3]) };
const sleep = ms => new Promise(r => setTimeout(r, ms));
const card = (page, title) => page.getByRole("heading", { name: title, exact: true }).locator("..");
const button = (scope, name) => scope.getByRole("button", { name, exact: true });

async function port() {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    s.once("error", reject);
    s.listen(0, "127.0.0.1", () => {
      const value = s.address().port;
      s.close(() => resolve(value));
    });
  });
}
async function waitHealth(origin, child) {
  for (let i = 0; i < 100; i++) {
    if (child.exitCode !== null) throw new Error("服务提前退出");
    try {
      if ((await (await fetch(origin + "/api/health", {signal: AbortSignal.timeout(1000)})).json()).status === "ok") return;
    } catch {}
    await sleep(100);
  }
  throw new Error("管理服务未就绪");
}
async function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return;
  const exited = new Promise(resolve => child.once("exit", resolve));
  child.kill("SIGINT");
  await Promise.race([exited, sleep(5000)]);
  if (child.exitCode === null && child.signalCode === null) {
    child.kill("SIGKILL");
    await exited;
  }
}
async function scenario(browser, mode, count) {
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "discavium-efficiency-")));
  let child, page;
  try {
    const data = path.join(tmp, "data");
    fs.mkdirSync(data);
    const p = await port();
    const origin = "http://127.0.0.1:" + p;
    child = spawn(binaries[mode], ["-data-dir", data, "-port", String(p)], { stdio: ["ignore", "ignore", "inherit"] });
    await waitHealth(origin, child);
    page = await browser.newPage();
    page.setDefaultTimeout(20000);
    const errors = [];
    page.on("pageerror", err => errors.push(String(err)));
    const before = [];
    const title = i => "Efficiency fixture " + String(i).padStart(2, "0");
    for (let i = 1; i <= count+1; i++) {
      const r = await page.request.post(origin+"/api/releases", {
        headers: {"X-Discavium-Write":"1"}, data: { title: title(i), label: "Old label "+i, catalog_number: "CAT-"+i, release_date: "2021" }
      });
      assert.equal(r.status(), 201);
      before.push(await r.json());
    }
    const get = async id => {
      const r = await fetch(origin+"/api/releases/"+id, {signal: AbortSignal.timeout(3000)});
      assert.equal(r.status, 200);
      return r.json();
    };
    const baseline = await Promise.all(before.map(x => get(x.id)));
    const actions = { click:0, fill:0, check:0, select:0, confirm:0 };
    const click = async loc => { await loc.click(); actions.click++; };
    const fill = async (loc, value) => { await loc.fill(value); actions.fill++; };
    const check = async loc => { await loc.check(); actions.check++; };
    const select = async (loc, value) => { await loc.selectOption(value); actions.select++; };
    const requests = [];
    page.on("request", req => {
      if (req.method() !== "GET" && req.url().startsWith(origin+"/api/")) requests.push({method:req.method(),path:new URL(req.url()).pathname});
    });
    await page.goto(origin);
    await click(button(page,"发行版"));
    const list = card(page,"发行版");
    const target = baseline.slice(0,count);
    const label = "Unified label";
    if (mode === "old") {
      for (const row of target) {
        await click(button(list,row.title));
        const detail = card(page,"发行版 #"+row.id);
        await fill(detail.getByLabel("厂牌",{exact:true}),label);
        const response = page.waitForResponse(r => r.request().method() === "PUT" && r.url() === origin+"/api/releases/"+row.id);
        await click(button(detail,"保存"));
        assert.equal((await response).status(),204);
        assert.equal((await get(row.id)).label,label);
      }
      assert.equal(requests.filter(x=>x.method==="PUT" && /^\/api\/releases\/\d+$/.test(x.path)).length,count);
    } else {
      const batch = card(page,"跨发行版批量元数据");
      await click(button(batch,"展开跨发行批量编辑"));
      for (const row of target) await check(list.getByLabel("选择批次发行版 #"+row.id,{exact:true}));
      await batch.getByText("已选发行版（"+count+"/20）",{exact:true}).waitFor();
      await select(batch.getByLabel("跨发行批次字段"),"label");
      await fill(batch.getByLabel("跨发行批次新值（空为未知）"),label);
      const preview = page.waitForResponse(r=>r.request().method()==="POST" && r.url()===origin+"/api/release-batches/preview");
      await click(button(batch,"预览跨发行批次"));
      assert.equal((await preview).status(),200);
      const confirm = button(batch,"确认跨发行批次");
      await confirm.waitFor();
      assert.deepEqual(await Promise.all(baseline.map(x=>get(x.id))),baseline);
      page.once("dialog",async dialog=>{assert.equal(dialog.type(),"confirm");await dialog.accept();actions.confirm++;});
      const response = page.waitForResponse(r=>r.request().method()==="POST" && r.url()===origin+"/api/release-batches/confirm");
      await click(confirm);
      const res = await response;
      assert.equal(res.status(),200);
      const receipt = await res.json();
      assert.deepEqual(receipt.request.release_ids,target.map(x=>x.id));
      await batch.getByRole("heading",{name:"跨发行批次凭据 #"+receipt.id,exact:true}).waitFor();
      assert.deepEqual(requests,[{method:"POST",path:"/api/release-batches/preview"},{method:"POST",path:"/api/release-batches/confirm"}]);
    }
    for (let i=0;i<baseline.length;i++) {
      const expected = {...baseline[i],...(i<count?{label}:{})};
      assert.deepEqual(await get(baseline[i].id),expected);
    }
    assert.deepEqual(errors,[]);
    const total = Object.values(actions).reduce((a,b)=>a+b,0);
    return {mode,count,total,actions,mutation_requests:requests.length,correct:true,unselected_unchanged:true};
  } finally {
    if(page) await page.close();
    await stop(child);
    fs.rmSync(tmp,{recursive:true,force:true});
  }
}
(async()=>{
  const browser=await chromium.launch({headless:true});
  try{
    for(const n of [5,10,20]){
      const old=await scenario(browser,"old",n);
      const current=await scenario(browser,"current",n);
      assert.equal(old.actions.fill,n);
      assert.equal(current.actions.fill,1);
      assert.equal(current.actions.confirm,1);
      console.log("N09_EFFICIENCY_N04_PAIR "+JSON.stringify({count:n,old,current,action_reduction_pct:100*(1-current.total/old.total),scripted_ui_only:true}));
    }
    console.log("N09_EFFICIENCY_N04_PASS cases=3 fixed_truth=true actual_browser=true correct=true unselected_unchanged=true human_time_not_measured=true");
  }finally{await browser.close();}
})().catch(err=>{console.error(err);process.exitCode=1;});
