// 真实 Chromium 截图证据：只使用测试合成资料，不进入生产构建。
const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { createHash } = require("node:crypto");
const dir = process.env.DISCAVIUM_SCREENSHOT_DIR;
const desktop = {width:1280,height:900}, narrow = {width:390,height:844};

async function capture(page, kind, name, size = desktop, fullPage = false) {
  if (!dir) return;
  if (!["prototype","implementation"].includes(kind) || !/^[a-z0-9-]+$/.test(name)) throw Error("无效截图标识");
  const old = page.viewportSize();
  const scroll = await page.evaluate(()=>({x:scrollX,y:scrollY}));
  const folder = path.join(dir, kind);
  fs.mkdirSync(folder,{recursive:true});
  const filename = name+"-"+size.width+"x"+size.height+(fullPage?"-full":"")+".png";
  const file = path.join(folder,filename);
  if (fs.existsSync(file)) throw Error("重复截图："+file);
  try {
    await page.setViewportSize(size);
    await page.evaluate(async()=>{await document.fonts.ready;window.scrollTo(0,0);});
    const bytes = await page.screenshot({path:file,fullPage,animations:"disabled",caret:"hide",scale:"css"});
    const facts = await page.evaluate(()=>({title:document.title,viewport:{width:innerWidth,height:innerHeight},documentWidth:document.documentElement.scrollWidth,documentHeight:document.documentElement.scrollHeight}));
    const row={kind,name,file:kind+"/"+filename,sha256:createHash("sha256").update(bytes).digest("hex"),...facts,fullPage,revision:process.env.GITHUB_SHA??null,run:process.env.GITHUB_RUN_ID??null,attempt:process.env.GITHUB_RUN_ATTEMPT??null,fixture:kind==="prototype"?"冻结原型固定模拟示例":"真实服务与合成测试资料"};
    fs.appendFileSync(path.join(dir,"manifest.jsonl"),JSON.stringify(row)+"\n");
    console.log("UI_SCREENSHOT_CAPTURED "+row.file);
  } finally {
    if(old) await page.setViewportSize(old);
    await page.evaluate(({x,y})=>window.scrollTo(x,y),scroll);
  }
}

async function prototype(browser) {
  if(!dir)return;
  const page=await browser.newPage({viewport:desktop});
  try {
    // 独立浏览器上下文、冻结 HTML 原文件；禁用外部请求，不注入业务状态。
    await page.route(/^https?:\/\//,route=>route.abort());
    await page.goto(pathToFileURL(path.resolve(__dirname,"../../docs/design/prototype.html")).href);
    const nav=name=>page.locator("#nav").locator("[data-nav="+JSON.stringify(name)+"]");
    const act=name=>page.locator("[data-act="+JSON.stringify(name)+"]").first();
    const tab=name=>page.locator("[data-reviewtab="+JSON.stringify(name)+"]").first();
    const shot=(name,size=desktop,full=false)=>capture(page,"prototype",name,size,full);
    await page.getByRole("heading",{name:"音乐收藏",exact:true}).waitFor();
    await shot("collection-empty");
    await nav("导入音乐").click();await shot("import-scope");
    await act("discover").click();await shot("import-review",desktop,true);await shot("import-review",narrow,true);
    await tab("members").click();await shot("import-members",desktop,true);await shot("import-members",narrow,true);
    await tab("edition").click();await shot("import-local-edition",desktop,true);
    await act("nextCandidate").click();
    await tab("edition").click();await act("lookup").click();await shot("cue-external-comparison",desktop,true);
    await tab("tracks").click();await shot("cue-track-review",desktop,true);
    await act("selectready").click();await act("reviewconfirm").click();await shot("import-confirm",desktop,true);
    await page.locator("#simulateUnknown").check();await act("commit").click();await shot("import-unknown",desktop,true);
    await act("retry").click();await shot("import-result",desktop,true);
    await nav("导入音乐").click();
    if(await page.locator("#scope").count()===0){page.once("dialog",d=>d.accept());await act("newscan").click();}
    await page.locator("#scope").selectOption("100");await act("discover").click();
    await shot("import-review-100",desktop,true);await shot("import-review-100",narrow,true);
    await nav("音乐收藏").click();
    for(const [view,name] of [["artists","artists"],["albums","albums"],["releases","releases"],["tracks","tracks"]]){
      await page.locator("[data-view="+JSON.stringify(view)+"]").click();await shot("collection-"+name);
    }
    await page.locator('[data-view="albums"]').click();await shot("collection-albums",narrow,true);
    for(const [n,name] of [["待处理","pending"],["原始资源","resources"],["设置","settings"]]){
      await nav(n).click();await shot(name,desktop,true);await shot(name,narrow,true);
    }
  } finally {await page.close();}
}
// CUE 专项冻结原型独立取证，使用真实控件，不注入状态或替换原型。
async function cueWorkspacePrototype(browser) {
  if(!dir)return;
  const page=await browser.newPage({viewport:{width:1440,height:900}});
  try {
    await page.route(/^https?:\/\//,route=>route.abort());
    await page.goto(pathToFileURL(path.resolve(__dirname,"../../docs/design/cue-review-workspace.html")).href);
    const sizes=[{width:1440,height:900},narrow,{width:320,height:900}];
    const shot=async(name)=>{for(const size of sizes)await capture(page,"prototype",name,size,true);};
    await page.locator("#tab-members").click();
    await shot("cue-workspace-members");
    await page.locator("#tab-edition").click();
    await page.locator("#releaseComparisonTable").waitFor({state:"visible"});
    await shot("cue-workspace-editions");
    await page.locator("#tab-tracks").click();
    await page.locator("#inspectorTitle").waitFor({state:"visible"});
    await shot("cue-workspace-tracks");
    await page.locator("#ack").check();
    await page.locator("#confirmImport").click();
    await page.locator("#confirmDialog").waitFor({state:"visible"});
    await page.locator("#operationPreview > summary").click();
    await shot("cue-workspace-operation-preview");
    await page.locator("#cancelConfirm").click();
    await page.locator("#toggleScenario").click();
    await page.locator("#scenario").selectOption("global");
    await page.locator("#toggleScenario").click();
    await shot("cue-workspace-global-conflict");
    await page.locator("#toggleScenario").click();
    await page.locator("#scenario").selectOption("composite");
    await page.locator("#toggleScenario").click();
    await page.locator('.track-table [data-open-track="t7"]').click();
    await shot("cue-workspace-composite");
  } finally {await page.close();}
}
async function releaseDetailPrototype(browser) {
  if(!dir)return;
  const page=await browser.newPage({viewport:desktop});
  try {
    await page.route(/^https?:\/\//,route=>route.abort());
    await page.goto(pathToFileURL(path.resolve(__dirname,"../../docs/design/release-detail.html")).href);
    for(const scenario of ["normal","multi","empty","risk","large"]){
      await page.locator("#scenario").selectOption(scenario);
      await page.locator("#tracks-title").waitFor({state:"visible"});
      for(const size of [{width:1440,height:900},desktop,narrow,{width:320,height:900}])
        await capture(page,"prototype","release-detail-"+scenario,size,true);
    }
  }finally{await page.close();}
}
// v0.8 专项不再以 v0.9 通用原型的虚拟曲库占位页作为对照。
async function virtualLibraryPrototype(browser) {
  if(!dir)return;
  const page=await browser.newPage({viewport:desktop});
  try {
    await page.route(/^https?:\/\//,route=>route.abort());
    const file=path.resolve(__dirname,"../../docs/design/virtual-library.html");
    if(createHash("sha256").update(fs.readFileSync(file)).digest("hex")!=="2e547e08ed0cdf92ece7cb40e33fcd46be121e9fa79ee90d0f6cec9f4720596d")throw Error("虚拟曲库冻结原型身份不符");
    await page.goto(pathToFileURL(file).href);
    await page.locator("#configSelect").waitFor({state:"visible"});
    const sizes=[{width:1440,height:900},desktop,narrow,{width:320,height:900}];
    const shot=async name=>{for(const size of sizes)await capture(page,"prototype",name,size,true);};
    await shot("virtual");
    await page.locator("#artistFilterOpen").click();await shot("virtual-picker");
    await page.keyboard.press("Escape");
    await page.locator("#goNaming").click();await shot("virtual-naming");
    await page.locator("#advanced summary").click();await shot("virtual-advanced");
    await page.locator("#trackTemplate").fill("{track.title}.flac");await shot("virtual-blocked");
    await page.locator("#reset").click();
    await page.locator("#publish").click();await shot("virtual-mounted");
    await page.locator("#goNaming").click();
    await page.locator("#preset").selectOption("year");
    await page.locator('[data-tab=config]').click();await shot("virtual-impact");
    await page.locator("#impactDetails summary").click();await shot("virtual-impact-detail");
    await page.locator('[data-tab=issues]').click();await shot("virtual-issues");
  }finally{await page.close();}
}
module.exports={capture,prototype,cueWorkspacePrototype,releaseDetailPrototype,virtualLibraryPrototype,desktop,narrow};
