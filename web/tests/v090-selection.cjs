// Fixed visible-page selection and search/cancel across three management views.
// Isolated actual production service only; uses ordinary registration endpoints.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {spawn}=require('node:child_process');
const {chromium}=require('playwright');
const data=fs.mkdtempSync(path.join(os.tmpdir(),'discavium-v090-selection-'));
const origin='http://127.0.0.1:19729';
const output=process.env.DISCAVIUM_SCREENSHOT_DIR||data;
fs.mkdirSync(output,{recursive:true});
const sleep=ms=>new Promise(resolve=>setTimeout(resolve,ms));
async function api(p,body){
 const res=await fetch(origin+'/api'+p,body===undefined?{}:{method:'POST',headers:{'Content-Type':'application/json','X-Discavium-Write':'1'},body:JSON.stringify(body)});
 assert(res.ok,p+' '+res.status+' '+await res.clone().text());return res.json();
}
async function eventual(fn,label){for(let i=0;i<100;i++){if(await fn())return;await sleep(50)}throw Error(label)}
const sorted=values=>[...values].sort((a,b)=>String(a).localeCompare(String(b)));
async function run(){
 const child=spawn(path.resolve(process.argv[2]),['-data-dir',data,'-port','19729'],{stdio:['ignore','inherit','inherit']});
 let browser;
 try{
  await eventual(async()=>{try{return (await api('/health')).status==='ok'}catch{return false}},'服务未启动');
  const profile=await api('/collection-scope/profiles',{name:'跨页选择目标配置',types:['ep']});
  const artists=[],groups=[];
  for(let i=1;i<=52;i++){
   const n=String(i).padStart(2,'0');
   artists.push(await api('/artist-management/local',{name:'跨页艺术家 '+n,profile_id:1}));
   const group=await api('/release-groups',{title:'跨页专辑 '+n});groups.push(group);
   await api('/releases',{title:group.title,group_id:group.id,release_date:'2020'});
  }
  // A standalone registered edition is deliberately not eligible for group batch intent.
  await api('/releases',{title:'独立发行非批量组'});
  browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  const page=await browser.newPage({viewport:{width:1440,height:900},locale:'zh-CN'});
  const button=name=>page.getByRole('button',{name,exact:true});
  const checked=()=>page.getByRole('checkbox',{checked:true}).count();
  const checkCount=async n=>eventual(async()=>await checked()===n,'当前页勾选数量 '+n);
  async function shot(name){assert(!await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),'横向溢出');await page.screenshot({path:path.join(output,name+'.png'),fullPage:true})}
  async function search(label,value,entry){await page.getByLabel(label).fill(value);await button('搜索').click();await entry.waitFor()}
  await page.goto(origin);
  await page.getByRole('tab',{name:'艺术家',exact:true}).click();
  await button('打开艺术家 #'+artists[49].id).waitFor();
  await button('选择本页').click();await checkCount(50);
  await button('下一页').click();
  await button('打开艺术家 #'+artists[50].id).waitFor();
  await page.getByRole('checkbox',{name:'选择艺术家 '+artists[50].name+' #'+artists[50].id,exact:true}).check();
  await search('搜索艺术家（名称、别名、地区）',artists[51].name,button('打开艺术家 #'+artists[51].id));
  await checkCount(0);
  await page.getByText('已选 51 位艺术家',{exact:true}).waitFor();
  await button('批量更换配置').click();
  const draft=page.getByRole('dialog',{name:'更换收藏范围配置',exact:true});
  await draft.getByLabel('新收藏范围配置').selectOption(String(profile.id));
  const scopeReq=page.waitForRequest(r=>r.method()==='POST'&&r.url().endsWith('/collection-scope/preview'));
  await draft.getByRole('button',{name:'预览影响',exact:true}).click();
  assert.deepEqual(sorted((await scopeReq).postDataJSON().artist_ids),sorted(artists.slice(0,51).map(a=>a.id)));
  const scope=page.getByRole('dialog',{name:'确认更换收藏范围配置',exact:true});
  await scope.getByText('影响 51 位艺术家 · 51 位目录未知',{exact:true}).waitFor();
  await shot('selection-artist-fixed-51');
  await scope.getByRole('button',{name:'取消',exact:true}).click();
  for(const a of artists)assert.equal((await api('/artist-management/'+a.id)).profile_id,1);
  await button('清空选择').click();
  await page.getByRole('tab',{name:'专辑',exact:true}).click();
  await button('打开发行组 #'+groups[49].id).waitFor();
  await button('选择本页').click();await checkCount(50);
  await button('下一页').click();
  await button('打开发行组 #'+groups[50].id).waitFor();
  await page.getByRole('checkbox',{name:'选择专辑 '+groups[50].title+' #'+groups[50].id,exact:true}).check();
  await search('搜索专辑',groups[51].title,button('打开发行组 #'+groups[51].id));
  await checkCount(0);
  await page.getByText('已选 51 个专辑',{exact:true}).waitFor();
  const groupReq=page.waitForRequest(r=>r.method()==='POST'&&r.url().endsWith('/collection-targets/preview'));
  await button('批量加入任意完整版本愿望').click();
  const keys=groups.slice(0,51).map(g=>'g:'+g.id);
  assert.deepEqual(sorted((await groupReq).postDataJSON().keys),sorted(keys));
  let dialog=page.getByRole('dialog',{name:'加入任意完整版本或指定版愿望',exact:true});
  await dialog.getByText(/固定 51 项/).waitFor();
  assert.equal((await api('/collection-targets?status=all&limit=1')).total,0);
  await shot('selection-album-fixed-51');
  await dialog.getByRole('button',{name:'确认变更',exact:true}).click();
  dialog=page.getByRole('dialog',{name:'手动目标变更完成',exact:true});
  await dialog.getByRole('button',{name:'完成',exact:true}).click();
  await eventual(async()=>(await button('愿望清单').innerText()).includes('51'),'全库待处理数更新');
  await button('愿望清单').click();
  await page.getByRole('checkbox',{name:'选择目标 '+groups[49].title+' g:'+groups[49].id,exact:true}).waitFor();
  await button('选择本页').click();await checkCount(50);
  await button('下一页').click();
  await page.getByRole('checkbox',{name:'选择目标 '+groups[50].title+' g:'+groups[50].id,exact:true}).waitFor();
  await button('选择本页').click();await checkCount(1);
  await page.getByLabel('搜索目标（名称、署名）').fill('没有符合的对象');
  await button('搜索').click();
  await page.getByText('没有符合条件的目标',{exact:true}).waitFor();
  await page.getByText('已选 51 项',{exact:true}).waitFor();
  const removeReq=page.waitForRequest(r=>r.method()==='POST'&&r.url().endsWith('/collection-targets/preview'));
  await button('批量移除手动来源').click();
  const removal=(await removeReq).postDataJSON();
  assert.equal(removal.enable,false);assert.deepEqual(sorted(removal.keys),sorted(keys));
  dialog=page.getByRole('dialog',{name:'移除手动来源',exact:true});
  await dialog.getByText(/固定 51 项/).waitFor();
  await page.setViewportSize({width:320,height:900});await shot('selection-wish-fixed-51-320');
  await dialog.getByRole('button',{name:'取消',exact:true}).click();
  assert.equal((await api('/collection-targets?status=pending&limit=1')).total,51);
  for(const k of keys)assert((await api('/collection-targets/'+k)).manual);
  assert.equal((await api('/collection-targets/g:'+groups[51].id)).manual,false);
  assert.equal((await api('/collections/summary')).held_associated_releases,0);
  console.log('V090_VISIBLE_PAGE_SELECTION_CHROMIUM_PASS selected=51 artists=true albums=true wishlist=true search_fixed=true cancel_readonly=true excluded_unselected=true exact_request=true widths=1440,320');
 }finally{
  if(browser)await browser.close();
  if(child.exitCode===null){const exit=new Promise((resolve,reject)=>child.once('exit',(code,signal)=>code===0?resolve():reject(Error('exit '+code+'/'+signal))));child.kill('SIGINT');await exit;}
  fs.rmSync(data,{recursive:true,force:true});
 }
}
run().catch(e=>{console.error(e);process.exitCode=1});
