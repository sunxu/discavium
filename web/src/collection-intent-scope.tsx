import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import { reviewStorage } from "./recovery-storage";
import { Status, useLoad } from "./common";
import { Button, Input } from "./ui";

export const scopeTypes = [
  ["studio", "录音室专辑"], ["ep", "EP"], ["single", "单曲"], ["live", "现场"], ["compilation", "合辑"], ["other", "其他"],
] as const;
export const scopeTypeNames:Record<string,string> = Object.fromEntries(scopeTypes);
export type ScopeProfile = { id:number; name:string; types:string[]; referenced_artists:number };
type Profiles = { default_profile_id:number; profiles:ScopeProfile[] };
export type ScopeChange = {mode:"edit_profile"|"switch_profile"|"set_dynamic"|"set_paused"|"set_exception";profile_id?:number;name?:string;types?:string[];artist_ids?:number[];enabled?:boolean;group_id?:number};
type ImpactArtist = {artist_id:number;name:string;musicbrainz_id?:string;before_profile:string;after_profile:string;before_types:string[];after_types:string[];before_released:number|null;after_released:number|null;before_unknown:number;after_unknown:number;before_dynamic:boolean;after_dynamic:boolean;before_paused:boolean;after_paused:boolean;added_sources:number;removed_sources:number};
type Impact = {change:ScopeChange;artists:ImpactArtist[];added_sources:number;removed_sources:number;added_targets:number;removed_targets:number;unknown_directories:number;source_changes:{artist_id:number;group_id:number;title:string;active:boolean}[];evidence_key:string};
type Frozen={preview:Impact;request_key:string};
const key="discavium:collection-scope-change";
export function hasFrozenScope(){try{return reviewStorage.getItem(key)!==null;}catch{return true;}}
function readFrozen():Frozen|null{const raw=reviewStorage.getItem(key);return raw?JSON.parse(raw):null;}
function names(types:string[]){return types.map(t=>scopeTypeNames[t]??"未知").join("、")||"空范围";}
const modeNames:Record<ScopeChange["mode"],string>={edit_profile:"编辑共享配置",switch_profile:"更换收藏范围配置",set_dynamic:"变更动态收藏目标",set_paused:"暂停或恢复目录管理",set_exception:"变更本组动态例外"};

export function ScopeChangeDialog({change,profile,cancel,done}:{change?:ScopeChange;profile?:ScopeProfile;cancel:()=>void;done:()=>void}){
  const ref=useRef<HTMLDialogElement>(null);
  const heading=useRef<HTMLHeadingElement>(null);
  const [frozen,setFrozen]=useState<Frozen|null>(()=>{try{return readFrozen();}catch{return null;}});
  const [storageError,setStorageError]=useState("");
  const [preview,setPreview]=useState<Impact|undefined>(frozen?.preview);
  const [name,setName]=useState(profile?.name??"");
  const [types,setTypes]=useState<string[]>(profile?.types??[]);
  const [selected,setSelected]=useState<number>(change?.profile_id??0);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const profiles=useLoad<Profiles>("/collection-scope/profiles");
  const mode=frozen?.preview.change.mode??change?.mode;
  const title=mode?modeNames[mode]:"恢复收藏范围变更";
  useEffect(()=>{
    const el=ref.current;if(!el)return;
    const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;
    el.showModal();
    try{readFrozen();}catch{setStorageError("冻结请求无法读取，不能发起新的收藏范围变更。");}
    return()=>{if(el.open)el.close();requestAnimationFrame(()=>{if(trigger?.isConnected&&trigger.getClientRects().length)trigger.focus({preventScroll:true});});};
  },[]);
  useEffect(()=>{if(preview)heading.current?.focus();},[preview]);
  async function review(){
    if(!change||busy||frozen||storageError)return;
    if(hasFrozenScope()||reviewStorage.getItem("discavium:collection-manual-target")!==null){setError("存在未核实的收藏意愿变更，请恢复原请求。");return;}
    setBusy(true);setError("");
    try{
      const draft:ScopeChange=change.mode==="edit_profile"?{...change,name:name.trim(),types}:change.mode==="switch_profile"?{...change,profile_id:selected}:change;
      setPreview(await api<Impact>("/collection-scope/preview","POST",draft));
    }catch(e){setError(String(e));}finally{setBusy(false);}
  }
  async function send(){
    if(!preview||busy||storageError)return;
    setBusy(true);setError("");
    const request=frozen??{preview,request_key:crypto.randomUUID()};
    const retrying=!!frozen;
    try{
      if(!frozen&&(hasFrozenScope()||reviewStorage.getItem("discavium:collection-manual-target")!==null))throw new Error("存在未核实的原请求，不能覆盖。");
      reviewStorage.setItem(key,JSON.stringify(request));setFrozen(request);
      const result=await api<Impact>("/collection-scope/confirm","POST",{change:request.preview.change,evidence_key:request.preview.evidence_key,request_key:request.request_key});
      if(result.evidence_key!==request.preview.evidence_key)throw new Error("确认回执与冻结请求不一致");
      reviewStorage.removeItem(key);setFrozen(null);done();
    }catch(e){
      if(!retrying&&e instanceof APIError&&(e.status===400||e.status===404||e.status===409)){
        reviewStorage.removeItem(key);setFrozen(null);setPreview(undefined);setError("变更未提交；当前引用或目录证据可能已变化，请重新预览。"+e.message);
      }else{setError(String(e));}
    }finally{setBusy(false);}
  }
  const invalid=mode==="switch_profile"&&!selected||mode==="edit_profile"&&!name.trim()||!change;
  return <dialog ref={ref} className="rd-edit-dialog" aria-labelledby="scope-change-heading" onCancel={e=>{e.preventDefault();if(!busy&&!frozen)cancel();}}>
    <div className="space-y-4 min-w-0">
      <h2 ref={heading} tabIndex={-1} id="scope-change-heading" className="text-xl font-semibold">{preview?"确认"+title:title}</h2>
      {!preview&&!frozen&&<>
        {mode==="edit_profile"&&<><label className="block space-y-1"><span>配置名称</span><Input value={name} onChange={e=>setName(e.target.value)} disabled={busy}/></label>
          <fieldset className="space-y-2"><legend>纳入的正式发行类型</legend>{scopeTypes.map(([value,label])=><label key={value} className="flex items-center gap-2"><input type="checkbox" checked={types.includes(value)} disabled={busy} onChange={e=>setTypes(old=>e.target.checked?[...old,value]:old.filter(t=>t!==value))}/>{label}</label>)}</fieldset></>}
        {mode==="switch_profile"&&<><p className="text-sm">仅更换明确选择的 {change?.artist_ids?.length} 位艺术家引用。</p><Status error={profiles.error} loading={!profiles.data&&!profiles.error}/><label className="block space-y-1"><span>新收藏范围配置</span><select className="w-full" value={selected} onChange={e=>setSelected(Number(e.target.value))} disabled={busy}><option value={0}>选择配置</option>{profiles.data?.profiles.map(p=><option key={p.id} value={p.id}>{p.name} · {names(p.types)}</option>)}</select></label></>}
        {mode==="set_dynamic"&&<p>{change?.enabled?"开启":"关闭"}动态收藏目标；不改变手动目标和收藏事实。</p>}
        {mode==="set_paused"&&<p>{change?.enabled?"暂停目录管理与动态来源，保留配置及例外。":"恢复目录管理，按当前配置和例外重新计算动态来源。"}</p>}
        {mode==="set_exception"&&<p>{change?.enabled?"排除此艺术家的本组动态来源。":"恢复此艺术家的本组动态来源；仍须满足当前配置。"}</p>}
      </>}
      {preview&&<>
        <div className="rounded-md border border-border bg-muted/30 p-3 space-y-1 text-sm">
          <p>影响 {preview.artists.length} 位艺术家 · {preview.unknown_directories} 位目录未知</p>
          <p>动态来源新增 {preview.added_sources} / 解除 {preview.removed_sources} · 去重后目标新增 {preview.added_targets} / 移出 {preview.removed_targets}</p>
          <p className="text-muted-foreground">手动愿望、实际收藏、发行资料和未决证据保持不变。</p>
        </div>
        <ul aria-label="受影响艺术家" className="max-h-72 overflow-y-auto divide-y divide-border">{preview.artists.map(a=><li key={a.artist_id} className="py-2 space-y-1 text-sm">
          <p className="font-medium break-words">{a.name} · 身份 #{a.artist_id}</p>
          {a.musicbrainz_id&&<p className="text-xs text-muted-foreground break-all">{a.musicbrainz_id}</p>}
          <p>{a.before_profile}（{names(a.before_types)}） → {a.after_profile}（{names(a.after_types)}）</p>
          <p>已核实已发行：{a.before_released??"未知"} → {a.after_released??"未知"}{a.before_unknown||a.after_unknown? " · 类型、正式性或日期未知 "+a.before_unknown+" → "+a.after_unknown:""}</p>
          <p>动态来源 +{a.added_sources} / −{a.removed_sources} · {a.after_paused?"暂停":a.after_dynamic?"动态开启":"动态关闭"}</p>
        </li>)}</ul>
        {!!preview.source_changes.length&&<details className="text-sm"><summary>查看变化的具体来源（{preview.source_changes.length}）</summary><ul className="max-h-52 overflow-auto divide-y divide-border">{preview.source_changes.map(r=><li key={r.artist_id+":"+r.group_id} className="py-1 break-words">{r.active?"新增":"解除"} · 艺术家 #{r.artist_id} · {r.title}（专辑 #{r.group_id}）</li>)}</ul></details>}
      </>}
      {frozen&&<p role="status" className="text-sm">结果尚未核实。只能重试同一冻结请求，不能修改操作或发起新确认。</p>}
      <Status error={storageError||error} loading={busy}/>
      <div className="flex flex-wrap gap-2 justify-end">
        <Button variant="outline" disabled={busy||!!frozen} onClick={cancel}>取消</Button>
        {preview?<>{!frozen&&<Button variant="outline" disabled={busy} onClick={()=>setPreview(undefined)}>返回修改</Button>}<Button disabled={busy||!!storageError} onClick={()=>void send()}>{busy&&frozen?"正在确认…":frozen?"重试同一确认":"确认变更"}</Button></>:<Button disabled={busy||!!invalid||!!storageError} onClick={()=>void review()}>预览影响</Button>}
      </div>
    </div>
  </dialog>
}

export function ScopeRecovery({done}:{done:()=>void}){
  const [recover,setRecover]=useState(hasFrozenScope);
  if(!recover)return null;
  return <ScopeChangeDialog cancel={()=>setRecover(false)} done={()=>{setRecover(false);done();}}/>;
}
