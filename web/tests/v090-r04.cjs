const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),assert=require('node:assert/strict'),{spawn}=require('node:child_process'),{chromium}=require('playwright');
const data=fs.mkdtempSync(path.join(os.tmpdir(),'discavium-r04-')),origin='http://127.0.0.1:19945',out=process.env.DISCAVIUM_SCREENSHOT_DIR;
if(out)fs.mkdirSync(out,{recursive:true});const child=spawn(path.resolve(process.argv[2]),['-data-dir',data,'-port','19945'],{stdio:'inherit'});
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
 browser=await chromium.launch({headless:true,args:['--no-sandbox']});const p=await browser.newPage({viewport:{width:1440,height:600},locale:'zh-CN'});
 const btn=n=>p.getByRole('button',{name:n,exact:true});
 await p.goto(origin);await p.getByRole('tab',{name:'发行版',exact:true}).click();await btn(releases[0].title).click();


 const aLink=btn('查看艺术家 #'+a.id+'：'+a.name);
 await btn('选择已有原始资源').click();
 await p.locator('#release-source-review-'+releases[0].id+':visible').waitFor();
 await aLink.click();
 const artist=p.getByRole('region',{name:'艺术家 #'+a.id,exact:true});
 await artist.getByRole('button',{name:/待收藏\/待核查目标/}).click();
 const wish=p.getByRole('region',{name:'愿望清单',exact:true});await wish.getByText('当前艺术家身份 #'+a.id,{exact:true}).waitFor();
 await wish.getByRole('button',{name:/共同署名专辑/}).click();
 const album=p.getByRole('region',{name:'发行组 #'+groups[0].id,exact:true});
 await album.getByRole('button',{name:'打开发行版 #'+releases[0].id,exact:true}).click();
 await btn('选择已有原始资源').click();
 await p.locator('#release-source-review-'+releases[0].id+':visible').waitFor();
 await btn('查看艺术家 #'+a.id+'：'+a.name).click();
 const stat=artist.getByRole('button',{name:/范围外或范围待核查/});await stat.click();
 const visibleHeading=artist.locator('[data-artist-page-title="'+a.id+'"]');
 await p.waitForFunction(el=>document.activeElement===el&&!!el.getClientRects().length,await visibleHeading.elementHandle());
 await artist.getByRole('button',{name:/待收藏\/待核查目标/}).click();
 await wish.getByRole('button',{name:/共同署名专辑/}).click();
 await album.getByRole('button',{name:'打开发行版 #'+releases[0].id,exact:true}).click();
 await btn('选择已有原始资源').click();
 const source=p.locator('#release-source-review-'+releases[0].id+':visible');await source.waitFor();
 await p.waitForTimeout(400);
 const result=await p.evaluate(id=>({count:document.querySelectorAll('#'+id).length,firstVisible:!!document.getElementById(id)?.getClientRects().length,visibleTop:[...document.querySelectorAll('#'+id)].find(e=>e.getClientRects().length)?.getBoundingClientRect().top,viewport:innerHeight,scrollY}), 'release-source-review-'+releases[0].id);
 if(out)await p.screenshot({path:path.join(out,'duplicate-source-scroll.png'),fullPage:true});
 assert(Math.abs(result.visibleTop)<=2,'选择已有原始资源后应滚动到当前可见审核区');
 console.log('V090_R04_REPEATED_VISIT_CHROMIUM_PASS',JSON.stringify(result));

}finally{if(browser)await browser.close();child.kill('SIGINT');await new Promise(r=>child.exitCode!==null?r():child.once('exit',r));fs.rmSync(data,{recursive:true,force:true})}})().catch(e=>{console.error(e);process.exitCode=1});
