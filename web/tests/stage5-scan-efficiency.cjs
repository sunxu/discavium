// 有限实际浏览器操作次数对照；不将脚本耗时或点击数当作真人耗时或认知负担。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { createHash } = require("node:crypto");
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
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "discavium-scan-efficiency-")));
  let child, page;
  try {
    const data = path.join(tmp, "data");
    fs.mkdirSync(data);
    const roots = Array.from({length:count+1}, (_,i)=>path.join(tmp, "root-"+i));
    roots.forEach((root,i)=>{fs.mkdirSync(root);fs.writeFileSync(path.join(root,"fixture.log"),"source "+i);});
    const snapshot=()=>roots.map(root=>({root,files:fs.readdirSync(root).sort().map(file=>[file,createHash("sha256").update(fs.readFileSync(path.join(root,file))).digest("hex")])}));
    const before=snapshot();
    const p=await port();
    const origin="http://127.0.0.1:"+p;
    child=spawn(binaries[mode],["-data-dir",data,"-port",String(p)],{stdio:["ignore","ignore","inherit"]});
    await waitHealth(origin,child);
    page=await browser.newPage();
    page.setDefaultTimeout(20000);
    const errors=[];
    page.on("pageerror",err=>errors.push(String(err)));
    const api=async endpoint=>{
      const r=await fetch(origin+"/api"+endpoint,{signal:AbortSignal.timeout(3000)});
      assert.equal(r.status,200);
      return r.json();
    };
    const control=await page.request.post(origin+"/api/storages/scan",{headers:{"X-Discavium-Write":"1"},data:{path:roots[count],authorized:true,full:false}});
    assert.equal(control.status(),200);
    assert.equal((await control.json()).ok,true);
    const unselected=(await api("/storages"))[0];
    assert.equal(unselected.root_path,roots[count]);
    const controlTasks=(await api("/scans")).filter(v=>v.storage_id===unselected.id);
    assert.equal(controlTasks.length,1);
    const actions={click:0,fill:0,check:0,confirm:0};
    let typedPaths=0;
    const click=async loc=>{await loc.click();actions.click++;};
    const fill=async(loc,value,n)=>{await loc.fill(value);actions.fill++;typedPaths+=n;};
    const check=async loc=>{await loc.check();actions.check++;};
    const confirmed=async(loc,expected)=>{
      let message;
      page.once("dialog",async dialog=>{message=dialog.message();await dialog.accept();actions.confirm++;});
      await click(loc);
      assert.equal(typeof message,"string");
      for(const token of expected) assert.ok(message.includes(token),"确认范围缺失 "+token);
    };
    const requests=[];
    page.on("request",req=>{if(req.method()==="POST"&&/\/api\/storages\/(?:\d+\/)?scan$/.test(req.url())) requests.push({path:new URL(req.url()).pathname,body:req.postDataJSON()});});
    await page.goto(origin);
    await click(button(page,"存储管理"));
    const single=card(page,"存储状态");
    const batch=card(page,"多根顺序扫描");
    const targets=roots.slice(0,count);
    const completedRow=root=>batch.getByRole("row").filter({has:page.getByRole("cell",{name:root,exact:true})}).filter({has:page.getByRole("cell",{name:"完成",exact:true})});
    if(mode==="old"){
      for(const root of targets){
        await fill(single.getByLabel("授权根绝对路径"),root,1);
        const response=page.waitForResponse(r=>r.request().method()==="POST"&&r.url()===origin+"/api/storages/scan");
        await confirmed(button(single,"授权登记并扫描"),[root]);
        assert.equal((await response).status(),200);
        await single.getByText(/扫描完成：观察 1，未变化 0，新观察 1/).waitFor();
        await single.getByLabel("授权根绝对路径").evaluate(el=>el.value);
        assert.equal(await single.getByLabel("授权根绝对路径").inputValue(),"");
      }
    }else{
      await fill(batch.getByLabel("新增授权根（每行一个绝对路径）"),targets.join("\n"),count);
      await confirmed(button(batch,"确认多根顺序扫描"),targets);
      for(const root of targets) await completedRow(root).waitFor();
      await batch.getByLabel("新增授权根（每行一个绝对路径）").evaluate(el=>el.value);
    }
    const registered=await api("/storages");
    assert.equal(registered.length,count+1);
    const ids=targets.map(root=>{const r=registered.find(v=>v.root_path===root);assert.ok(r);return r.id;});
    assert.deepEqual(requests.slice(0,count).map(v=>v.body.path),targets);
    assert.equal(requests.length,count);
    const registration={...actions};
    const startActions={...actions};
    if(mode==="old"){
      for(const id of ids){
        const url=origin+"/api/storages/"+id+"/scan";
        const response=page.waitForResponse(r=>r.request().method()==="POST"&&r.url()===url);
        await confirmed(button(single,"重新扫描 #"+id),["#"+id]);
        assert.equal((await response).status(),200);
        await single.getByText(/扫描完成：观察 1，未变化 1，新观察 0/).waitFor();
      }
    }else{
      for(const id of ids) await check(batch.getByLabel("批量扫描存储 #"+id,{exact:true}));
      await confirmed(button(batch,"确认多根顺序扫描"),targets);
      for(const root of targets){
        const row=completedRow(root);
        await row.getByText("完成",{exact:true}).waitFor();
        // 等待第二次扫描的实际任务和未变化计数，避免匹配第一次结果。
        await row.locator("td").nth(4).getByText("1",{exact:true}).waitFor();
        await row.locator("td").nth(5).getByText("0",{exact:true}).waitFor();
      }
    }
    const tasks=await api("/scans?limit=100");
    assert.equal(tasks.length,2*count+1);
    for(const id of ids){
      const rows=tasks.filter(v=>v.storage_id===id);
      assert.equal(rows.length,2);
      assert.ok(rows.every(v=>v.state==="complete"));
    }
    assert.deepEqual(tasks.filter(v=>v.storage_id===unselected.id),controlTasks);
    assert.deepEqual(requests.slice(count).map(v=>v.path),ids.map(id=>"/api/storages/"+id+"/scan"));
    assert.equal(requests.length,2*count);
    const files=await api("/files?limit=100");
    assert.equal(files.length,count+1);
    assert.deepEqual(files.map(v=>v.storage_id).sort((a,b)=>a-b),registered.map(v=>v.id).sort((a,b)=>a-b));
    assert.ok(files.every(v=>v.relative_path==="fixture.log"));
    assert.equal((await api("/archives")).length,0);
    assert.deepEqual(snapshot(),before);
    assert.deepEqual(errors,[]);
    const total=Object.values(actions).reduce((a,b)=>a+b,0);
    const rescan=Object.fromEntries(Object.keys(actions).map(k=>[k,actions[k]-startActions[k]]));
    return {mode,count,total,actions,registration,rescan,typed_paths:typedPaths,conservative_actions:total-actions.fill+typedPaths,scan_requests:requests.length,correct:true,source_unchanged:true,unselected_unchanged:true};
  } finally {
    if(page) await page.close();
    await stop(child);
    fs.rmSync(tmp,{recursive:true,force:true});
  }
}
(async()=>{
  const browser=await chromium.launch({headless:true});
  try{
    for(const n of [3,5,10]){
      const old=await scenario(browser,"old",n);
      const current=await scenario(browser,"current",n);
      assert.equal(old.typed_paths,n);
      assert.equal(current.typed_paths,n);
      assert.equal(old.actions.confirm,2*n);
      assert.equal(current.actions.confirm,2);
      console.log("N09_EFFICIENCY_N01_PAIR "+JSON.stringify({count:n,old,current,action_reduction_pct:100*(1-current.total/old.total),conservative_reduction_pct:100*(1-current.conservative_actions/old.conservative_actions),scripted_ui_only:true}));
    }
    console.log("N09_EFFICIENCY_N01_PASS cases=3 fixed_truth=true actual_browser=true correct=true source_unchanged=true unselected_unchanged=true path_entries_counted=true human_time_not_measured=true");
  }finally{await browser.close();}
})().catch(err=>{console.error(err);process.exitCode=1;});
