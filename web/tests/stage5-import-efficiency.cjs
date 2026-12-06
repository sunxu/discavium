// 有限实际浏览器操作次数对照；不将脚本耗时或点击数当作真人耗时或认知负担。
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { spawn } = require("node:child_process");
const { chromium } = require("playwright");

const oldBinary = path.resolve(process.argv[2]);
const currentOrigin = process.argv[3];
const count = Number(process.argv[4]);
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
const title="Browser Import Fixture", date="2021-03", label="Fixture Label", catalog="FIX-001";
const number=i=>String(i).padStart(2,"0");
const trackTitle=i=>"Fixture Track "+number(i);
const truth={title,release_date:date,label,catalog_number:catalog,discs:[{number:1,tracks:Array.from({length:count},(_,i)=>({number:i+1,raw_number:number(i+1),title:trackTitle(i+1)}))}]};
async function scenario(browser,mode,origin) {
  const page=await browser.newPage();
  const actions={click:0,fill:0,confirm:0};
  const errors=[], requests=[];
  let external=0;
  page.setDefaultTimeout(20000);
  page.on("pageerror",err=>errors.push(String(err)));
  page.on("request",req=>{if(req.method()==="POST"&&req.url().startsWith(origin+"/api/"))requests.push(new URL(req.url()).pathname);});
  await page.route("**/*",route=>{if(new URL(route.request().url()).origin!==origin){external++;return route.abort();}return route.continue();});
  const click=async loc=>{await loc.click();actions.click++;};
  const fill=async(loc,value)=>{await loc.fill(value);actions.fill++;};
  const accept=async loc=>{page.once("dialog",async d=>{await d.accept();actions.confirm++;});await click(loc);};
  const get=async p=>{const r=await page.request.get(origin+"/api"+p);assert.equal(r.status(),200,p);return r.json();};
  const post=async(p,loc,status)=>{const r=page.waitForResponse(r=>r.url()===origin+"/api"+p&&r.request().method()==="POST");await click(loc);const v=await r;assert.equal(v.status(),status,p);return v.json();};
  try{
    await page.goto(origin);
    await click(button(page,"发行版"));
    if(mode==="old"){
      await click(button(card(page,"发行版"),"新建发行版"));
      const editor=card(page,"新建独立发行资料");
      for(const [name,value] of [["发行版标题",title],["发行日期（年、月或日精度）",date],["厂牌",label],["目录号",catalog]])await fill(editor.getByLabel(name,{exact:true}),value);
      const release=await post("/releases",button(editor,"创建独立发行版"),201);
      const discCard=card(page,"碟片");
      await click(button(discCard,"新建碟片"));
      await fill(discCard.getByLabel("规范碟号（留空为未知）"),"1");
      const disc=await post("/discs",button(discCard,"创建碟片"),201);
      await click(button(discCard,"碟片详情"));
      const tracks=card(page,"曲目");
      for(let i=1;i<=count;i++){
        await click(button(tracks,"创建曲目"));
        await fill(tracks.getByLabel("规范轨号（留空为未知）"),String(i));
        await fill(tracks.getByLabel("原始轨号"),number(i));
        await fill(tracks.getByLabel("曲目标题（可未知）"),trackTitle(i));
        await post("/release-tracks",button(tracks.locator("form"),"创建曲目"),201);
        await button(tracks,trackTitle(i)).waitFor();
      }
      assert.equal((await get("/releases/"+release.id+"/discs")).length,1);
      assert.equal(actions.fill,5+count*3);
      assert.equal(requests.length,count+2);
    }else{
      const mb=card(page,"MusicBrainz 外部文字查询");
      await mb.getByText(/当前：已禁用/).waitFor();
      await fill(mb.getByLabel("应用公开联系 HTTPS 地址"),"https://example.org/contact");
      await accept(button(mb,"明确启用本次会话"));
      await mb.getByText(/当前：已启用/).waitFor();
      await fill(mb.getByLabel("外部专辑标题"),title);
      await click(button(mb,"搜索 MusicBrainz"));
      await click(button(mb,"查看外部详情 11111111-1111-4111-8111-111111111111"));
      await mb.getByText("外部发行详情："+title,{exact:true}).waitFor();
      await click(button(mb,"预览新发行资料导入"));
      await mb.getByRole("heading",{name:"待审核的新发行资料",exact:true}).waitFor();
      assert.equal((await get("/releases")).length,0);
      await accept(button(mb,"确认导入新发行版"));
      await mb.getByRole("status").filter({hasText:/已导入发行版/}).waitFor();
      assert.equal(actions.confirm,2);
    }
    const releases=await get("/releases");assert.equal(releases.length,1);
    const r=releases[0];
    const ds=await get("/releases/"+r.id+"/discs");assert.equal(ds.length,1);
    const ts=await get("/discs/"+ds[0].id+"/tracks");
    const actual={title:r.title,release_date:r.release_date,label:r.label,catalog_number:r.catalog_number,discs:[{number:ds[0].number,tracks:ts.map(t=>({number:t.number,raw_number:t.raw_number,title:t.title}))}]};
    assert.deepEqual(actual,truth);
    assert.deepEqual(await get("/releases/"+r.id+"/archive-links"),[]);
    for(const t of ts)assert.deepEqual(await get("/release-tracks/"+t.id+"/asset-links"),[]);
    if(mode==="current"){const receipt=await get("/releases/"+r.id+"/musicbrainz-import");assert.equal(receipt.discs[0].tracks.length,count);}
    assert.deepEqual(errors,[]);assert.equal(external,0);
    return {mode,actions,total:Object.values(actions).reduce((a,b)=>a+b,0),post_requests:requests.length,shared_text_structure_correct:true};
  }finally{await page.close();}
}
(async()=>{
  const tmp=fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),"discavium-import-efficiency-")));
  const browser=await chromium.launch({headless:true});
  let child;
  try{
    const p=await port(),origin="http://127.0.0.1:"+p;
    child=spawn(oldBinary,["-data-dir",tmp,"-port",String(p)],{stdio:["ignore","ignore","inherit"]});
    await waitHealth(origin,child);
    const old=await scenario(browser,"old",origin);
    const current=await scenario(browser,"current",currentOrigin);
    console.log("N09_EFFICIENCY_N03_PAIR "+JSON.stringify({count,old,current,action_reduction_pct:100*(1-current.total/old.total),shared_text_structure_only:true,additional_import_identities_not_counted:true,scripted_ui_only:true}));
  }finally{await browser.close();await stop(child);fs.rmSync(tmp,{recursive:true,force:true});}
})().catch(err=>{console.error(err);process.exitCode=1;});
