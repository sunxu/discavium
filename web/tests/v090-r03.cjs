const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),assert=require('node:assert/strict'),{spawn}=require('node:child_process'),{chromium}=require('playwright');
const data=fs.mkdtempSync(path.join(os.tmpdir(),'discavium-r03-')),origin='http://127.0.0.1:19932',out=process.env.DISCAVIUM_SCREENSHOT_DIR;
if(out)fs.mkdirSync(out,{recursive:true});const child=spawn(path.resolve(process.argv[2]),['-data-dir',data,'-port','19932'],{stdio:'inherit'});
const sleep=n=>new Promise(r=>setTimeout(r,n));
async function api(p,b,method='POST'){const res=await fetch(origin+'/api'+p,b===undefined?{}:{method,headers:{'content-type':'application/json','X-Discavium-Write':'1'},body:JSON.stringify(b)});assert(res.ok,p+' '+res.status+' '+await res.clone().text());return res.status===204?null:res.json()}
(async()=>{let browser;try{
 for(let i=0;i<100;i++){try{await api('/health');break}catch{}await sleep(100)}
 const a=await api('/artist-management/local',{name:'同名艺术家',profile_id:1});
 const b=await api('/artist-management/local',{name:'合作艺术家',profile_id:1});
 const c=await api('/artist-management/local',{name:'同名艺术家',profile_id:1});
 const groups=[],releases=[];
 for(const [title,artists] of [['共同署名专辑',[a,b]],['甲专属专辑',[a]],['乙专属专辑',[b]],['同名隔离专辑',[c]]]){
   const g=await api('/release-groups',{title});groups.push(g);
   const r=await api('/releases',{title:title+' CD',group_id:g.id,release_date:'2020'});releases.push(r);
   await api('/releases/'+r.id+'/credits',artists.map((v,i)=>({artist_id:v.id,credited_name:v.name,join_phrase:i===0&&artists.length>1?' & ':''})),'PUT');
 }
 const change={keys:groups.map(g=>'g:'+g.id),enable:true},preview=await api('/collection-targets/preview',change);
 await api('/collection-targets/confirm',{change,evidence_key:preview.evidence_key,request_key:require('node:crypto').randomUUID()});
 browser=await chromium.launch({headless:true,args:['--no-sandbox']});const p=await browser.newPage({viewport:{width:1440,height:900},locale:'zh-CN'});
 const btn=n=>p.getByRole('button',{name:n,exact:true});
 await p.goto(origin);await p.getByRole('tab',{name:'发行版',exact:true}).click();await btn(releases[0].title).click();

 const aLink=btn('查看艺术家 #'+a.id+'：'+a.name);await aLink.click();
 const artist=p.getByRole('region',{name:'艺术家 #'+a.id,exact:true});
 await artist.getByRole('button',{name:/待收藏\/待核查目标/}).click();
 const wish=p.getByRole('region',{name:'愿望清单',exact:true});await wish.getByText('当前艺术家身份 #'+a.id,{exact:true}).waitFor();
 await wish.getByLabel('搜索目标（名称、署名）').fill('甲专属');await wish.getByRole('button',{name:'搜索',exact:true}).click();
 await wish.getByRole('button',{name:/甲专属专辑/}).click();
 const album=p.getByRole('region',{name:'发行组 #'+groups[1].id,exact:true});await album.getByRole('button',{name:'打开发行版 #'+releases[1].id,exact:true}).click();
 await btn('返回专辑详情').waitFor();
 if(out)await p.screenshot({path:path.join(out,'deep-before.png'),fullPage:true});
 await btn('查看艺术家 #'+a.id+'：'+a.name).click();
 await artist.getByRole('button',{name:/待收藏\/待核查目标/}).waitFor();
 await btn('返回发行详情').click();
 await btn('返回专辑详情').waitFor();
 await btn('返回专辑详情').click();
 const albumRelease=album.getByRole('button',{name:'打开发行版 #'+releases[1].id,exact:true});
 await albumRelease.waitFor();await p.waitForFunction(el=>document.activeElement===el,await albumRelease.elementHandle());
 await btn('返回愿望清单').click();
 const wishRow=wish.getByRole('button',{name:/甲专属专辑/});
 await wishRow.waitFor();await p.waitForFunction(el=>document.activeElement===el,await wishRow.elementHandle());
 assert.equal(await wish.getByLabel('搜索目标（名称、署名）').inputValue(),'甲专属');
 if(out)await p.screenshot({path:path.join(out,'deep-return-wish.png'),fullPage:true});
 await btn('返回音乐收藏').click();
 const pending=artist.getByRole('button',{name:/待收藏\/待核查目标/});
 await pending.waitFor();await p.waitForFunction(el=>document.activeElement===el,await pending.elementHandle());
 await btn('返回发行详情').click();
 const originalArtist=btn('查看艺术家 #'+a.id+'：'+a.name);
 await originalArtist.waitFor();await p.waitForFunction(el=>document.activeElement===el,await originalArtist.elementHandle());
 // 从关联艺术家直接打开原发行，应返回原详情并恢复原入口焦点。
 await originalArtist.click();
 const sameRelease=artist.getByRole('button',{name:'打开发行版 #'+releases[0].id,exact:true});
 await sameRelease.waitFor();await sameRelease.click();
 await originalArtist.waitFor();await p.waitForFunction(el=>document.activeElement===el,await originalArtist.elementHandle());
 console.log('V090_R03_NAVIGATION_HISTORY_CHROMIUM_PASS nested-focus-search');

}finally{if(browser)await browser.close();child.kill('SIGINT');await new Promise(r=>child.exitCode!==null?r():child.once('exit',r));fs.rmSync(data,{recursive:true,force:true})}})().catch(e=>{console.error(e);process.exitCode=1});
