// S4 独立审核发现的连续任务整改。目录选择及意愿使用实际生产服务，外部失败路径仅受控注入。
const fs=require('node:fs'),assert=require('node:assert/strict'),path=require('node:path'),os=require('node:os'),{spawn}=require('node:child_process'),{chromium}=require('playwright');
const data=fs.mkdtempSync(path.join(os.tmpdir(),'discavium-r01-')),origin='http://127.0.0.1:19728';
const child=spawn(path.resolve(process.argv[2]),['-data-dir',data,'-port','19728'],{stdio:'inherit'});
const api=async(p,b,m='POST')=>{let r=await fetch(origin+'/api'+p,b===undefined?{}:{method:m,headers:{'content-type':'application/json','X-Discavium-Write':'1'},body:JSON.stringify(b)});assert(r.ok,p+' '+r.status+' '+await r.clone().text());return r.status===204?null:r.json()};
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
(async()=>{let browser;try{
for(let i=0;i<100;i++){try{await api('/health');break}catch{}await sleep(100)}
const a=await api('/artist-management/local',{name:'审查用户 – Independent',profile_id:1});
const groups=[];
for(const title of ['R01 A','R01 B']){
 const g=await api('/release-groups',{title});groups.push(g);
 const r=await api('/releases',{title:title+' CD',group_id:g.id,release_date:'2020'});
 await api('/releases/'+r.id+'/credits',[{artist_id:a.id,credited_name:a.name,join_phrase:''}],'PUT');
}
browser=await chromium.launch({headless:true,args:['--no-sandbox']});const page=await browser.newPage({viewport:{width:1440,height:900},locale:'zh-CN'});
const btn=(n,scope=page)=>scope.getByRole('button',{name:n,exact:true});
const region=page.getByRole('region',{name:'艺术家收藏统计及发行目录'});
await page.goto(origin);await page.getByRole('tab',{name:'艺术家',exact:true}).click();await btn('打开艺术家 #'+a.id).click();
await btn('打开目录专辑 R01 A',region).waitFor();
await region.getByLabel('搜索专辑').fill('NO_MATCH');await btn('搜索',region).click();
await region.getByText('没有符合条件的已登记对象').waitFor();
await region.getByLabel('类型',{exact:true}).selectOption('ep');
await region.getByLabel('范围',{exact:true}).selectOption('inside');
const request=page.waitForRequest(r=>r.url().includes('/workspace?filter=outside'));
await region.getByRole('button',{name:/范围外或范围待核查/}).click();
const q=new URL((await request).url()).searchParams;assert.equal(q.get('q'),'');assert.equal(q.get('type'),'all');assert.equal(q.get('scope'),'all');assert.equal(q.get('offset'),'0');
await btn('打开目录专辑 R01 A',region).waitFor();
assert.equal(await region.getByLabel('搜索专辑').inputValue(),'');
assert.equal(await page.locator('[data-artist-page-title="'+a.id+'"]').evaluate(el=>document.activeElement===el),true);
console.log('V090_R01_STATISTICS_CHROMIUM_PASS reset-and-focus');
await btn('选择本页专辑',region).click();
await region.getByText('已选 2 张专辑',{exact:true}).waitFor();
await btn('批量加入任意完整版本愿望',region).click();
let dialog=page.getByRole('dialog');await dialog.getByText(/固定 2 项/).waitFor();
await btn('取消',dialog).click();
let w=await api('/artist-management/'+a.id+'/workspace');assert(w.items.every(i=>!i.target_manual&&i.registered_versions===1&&i.held_versions===0&&i.artists.includes(a.name)));
await btn('批量加入任意完整版本愿望',region).click();dialog=page.getByRole('dialog');await dialog.getByText(/固定 2 项/).waitFor();
await btn('确认变更',dialog).click();await dialog.getByText('手动目标变更完成',{exact:true}).waitFor();await btn('完成',dialog).click();
w=await api('/artist-management/'+a.id+'/workspace');assert(w.items.every(i=>i.target_manual&&!i.local_held));
await btn('移除手动愿望',region).first().click();dialog=page.getByRole('dialog');await dialog.getByText(/固定 1 项/).waitFor();await btn('确认变更',dialog).click();await dialog.getByText('手动目标变更完成',{exact:true}).waitFor();await btn('完成',dialog).click();
w=await api('/artist-management/'+a.id+'/workspace');assert.equal(w.items.filter(i=>i.target_manual).length,1);
// 实际 51 项目录，跨页固定选择而非查询范围隐式变化。
for(let i=0;i<49;i++){
 const g=await api('/release-groups',{title:'R01 page '+String(i).padStart(2,'0')});
 const r=await api('/releases',{title:g.title+' CD',group_id:g.id,release_date:'2020'});
 await api('/releases/'+r.id+'/credits',[{artist_id:a.id,credited_name:a.name,join_phrase:''}],'PUT');
}
await page.reload();await page.getByRole('tab',{name:'艺术家',exact:true}).click();await btn('打开艺术家 #'+a.id).click();
await region.getByText('共 51 项',{exact:true}).waitFor();
await btn('选择本页专辑',region).click();await region.getByText('已选 50 张专辑',{exact:true}).waitFor();
await btn('下一页',region).click();
await sleep(250);await btn('选择本页专辑',region).click();await region.getByText('已选 51 张专辑',{exact:true}).waitFor();
await btn('批量加入任意完整版本愿望',region).click();dialog=page.getByRole('dialog');await dialog.getByText(/固定 51 项/).waitFor();await btn('取消',dialog).click();
assert.equal((await api('/collection-targets?status=all')).items.filter(i=>i.manual).length,1);
await btn('清空选择',region).click();
console.log('V090_R01_DIRECTORY_WISH_CHROMIUM_PASS actual-confirmation cross-page-51 cancel-readonly');
// 发行详情的艺术家关联也必须提供限定艺术家的待处理愿望入口，并恢复焦点。
await region.getByLabel('搜索专辑').fill('R01 A');await btn('搜索',region).click();
await btn('打开目录专辑 R01 A',region).click();
const album=page.getByRole('region',{name:'发行组 #'+groups[0].id,exact:true});
await album.getByRole('button',{name:/打开发行版 #/}).first().click();
const artistLink=page.getByRole('button',{name:new RegExp('查看艺术家 #'+a.id+'：')});
await artistLink.click();
const related=page.getByRole('region',{name:'艺术家 #'+a.id,exact:true});
const pending=related.getByRole('button',{name:/待收藏\/待核查目标/});
await pending.waitFor();
const wishRequest=page.waitForRequest(r=>r.url().includes('/collection-targets?')&&new URL(r.url()).searchParams.get('artist_id')===String(a.id));
await pending.click();await wishRequest;
const wishlist=page.getByRole('region',{name:'愿望清单',exact:true});
await wishlist.getByText('当前艺术家身份 #'+a.id,{exact:true}).waitFor();
await btn('返回音乐收藏',wishlist).click();
await pending.waitFor();
assert.equal(await pending.evaluate(el=>document.activeElement===el),true);
console.log('V090_R01_RELATED_WISH_CHROMIUM_PASS scoped-and-focus');
const mbid='53cb194a-e6da-49a6-b69d-317ac695d2ca',source={id:mbid,name:'Controlled external',type:'Person',country:'CN','sort-name':'Controlled external'};
await page.route('**/api/musicbrainz/artist-search',route=>route.fulfill({json:{value:{artists:[source],count:1,offset:0},fetched_at:'2026-12-17T00:00:00Z',cached:false}}));
let conflict=true;
await page.route('**/api/musicbrainz/artist-preview',route=>{assert.equal(route.request().postDataJSON().bind_artist_id,a.id);return route.fulfill({json:{source,fetched_at:'2026-12-17T00:00:00Z',evidence_key:'controlled-evidence',bind_artist_id:a.id,existing_artist_id:conflict?999:0}})});
let sent;
await page.route('**/api/musicbrainz/artist-confirm',route=>{sent=route.request().postDataJSON();return route.fulfill({status:503,json:{error:'controlled 503'}})});
async function preview(){await btn('核查 MusicBrainz 身份').click();const d=page.getByRole('dialog');assert.equal(await d.getByLabel('艺术家名称').inputValue(),a.name);await btn('搜索 MusicBrainz',d).click();await btn('选择此身份',d).click();await d.getByText('确认绑定外部身份',{exact:true}).waitFor();return d}
dialog=await preview();assert(await btn('确认绑定此身份',dialog).isDisabled());await dialog.getByText(/不能合并或覆盖/).waitFor();await btn('取消',dialog).click();
conflict=false;dialog=await preview();await btn('确认绑定此身份',dialog).click();await dialog.getByText(/controlled 503/).waitFor();
assert.deepEqual(sent,{mbid,evidence_key:'controlled-evidence',bind_artist_id:a.id,profile_id:0,dynamic_enabled:false});
assert.equal((await api('/artist-management/'+a.id)).musicbrainz_id??'', '');
console.log('V090_R01_BINDING_UI_CONTROLLED_FAILURE_PASS exact-request');
await btn('取消',dialog).click();
for(const width of [1440,1280,390,320]){await page.setViewportSize({width,height:900});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));if(process.env.DISCAVIUM_SCREENSHOT_DIR){fs.mkdirSync(process.env.DISCAVIUM_SCREENSHOT_DIR,{recursive:true});await page.screenshot({path:path.join(process.env.DISCAVIUM_SCREENSHOT_DIR,'r01-'+width+'.png'),fullPage:true})}}
}finally{if(browser)await browser.close();child.kill('SIGINT');await new Promise(resolve=>{if(child.exitCode!==null)resolve();else child.once('exit',resolve)});fs.rmSync(data,{recursive:true,force:true});}})().catch(e=>{console.error(e);process.exitCode=1})
