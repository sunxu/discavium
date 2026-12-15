import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { Release } from "./api";
import { Button, Input } from "./ui";
import { Paged, Status } from "./common";

type Preference = {group_id:number;release_id:number|null;revision:number};
type History = {id:number;previous_release_id:number|null;release_id:number|null;reason:string;confirmed_at:string};
export function ReleasePreference({release,groupID:albumGroupID}:{release?:Release;groupID?:number}) {
  const groupID=albumGroupID??release?.group_id;
  const [current,setCurrent]=useState<Preference>();
  const [selected,setSelected]=useState<number|null>(null);
  const [label,setLabel]=useState("");
  const [search,setSearch]=useState("");
  const [editing,setEditing]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [notice,setNotice]=useState("");
  const running=useRef(false);
  const path="/release-groups/"+groupID+"/preference";
  async function read(signal?:AbortSignal) {
    if(!groupID)return;
    try {
      const p=await api<Preference>(path,"GET",undefined,signal);
      if(signal?.aborted)return;
      if(p.group_id!==groupID)throw Error("发行组身份不符");
      setCurrent(p);setSelected(p.release_id);setError("");
      if(p.release_id){
        try { const r=await api<Release>("/releases/"+p.release_id,"GET",undefined,signal);if(!signal?.aborted)setLabel(r.id===p.release_id&&r.group_id===groupID?[r.title,r.edition].filter(Boolean).join(" · ")+" (#"+r.id+")":"身份待核查 #"+p.release_id); }
        catch(e){if(!signal?.aborted)setLabel("发行 #"+p.release_id+"（详情读取失败）");}
      }else setLabel("未设置");
    }catch(e){if(!signal?.aborted){setCurrent(undefined);setError(String(e));}}
  }
  useEffect(()=>{const c=new AbortController();void read(c.signal);return ()=>c.abort();},[groupID]);
  async function save() {
    if(!current||running.current||selected===current.release_id)return;
    running.current=true;setBusy(true);setNotice("");setError("");
    try {
      const out=await api<Preference>(path,"PUT",{expected_revision:current.revision,release_id:selected});
      if(out.group_id!==groupID||out.release_id!==selected)throw Error("返回的首选身份不符");
      setEditing(false);await read();setNotice("首选发行已更新；现有挂载不会自动刷新。");
    }catch(e){setError("结果待核查："+String(e)+"。请重新读取当前首选后再操作。");setCurrent(undefined);}
    finally{running.current=false;setBusy(false);}
  }
  if(!groupID)return null;
  return <section aria-label="首选发行" className="min-w-0 border-t border-border pt-3 space-y-2">
    <div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-semibold text-sm">首选发行</h3><Button type="button" variant="outline" disabled={busy||!current} onClick={()=>{setEditing(v=>!v);setSelected(current!.release_id);setSearch("");}}>{editing?"取消设置":"设置首选"}</Button></div>
    <p className="text-sm break-words">{current?"当前首选："+label:"当前首选未核实"}{release&&current?.release_id===release.id&&<span className="font-medium"> · 本发行</span>}</p>
    <p className="text-xs text-muted-foreground">仅使用首选发行策略的曲库受此偏好影响，不改变收藏及固定音源。</p>
    <Status error={error} loading={!current&&!error}/>{error&&!busy&&<Button variant="outline" onClick={()=>void read()}>重新读取首选</Button>}
    {editing&&current&&<div className="space-y-2">
      <div className="flex flex-wrap gap-2">{release&&<Button variant="outline" disabled={busy} onClick={()=>setSelected(release.id)}>选择本发行</Button>}<Button variant="outline" disabled={busy} onClick={()=>setSelected(null)}>清除首选</Button></div>
      <Input aria-label="搜索同专辑版本" placeholder="搜索同专辑版本" value={search} disabled={busy} onChange={e=>setSearch(e.target.value)}/>
      <Paged<Release> key={groupID+":"+search} path={"/releases/query?group_id="+groupID+"&q="+encodeURIComponent(search)} id={r=>r.id} objectRow={r=><label className="flex items-start gap-2 text-sm"><input type="radio" name={"preferred-"+groupID} aria-label={"选择首选发行 #"+r.id} checked={selected===r.id} disabled={busy} onChange={()=>setSelected(r.id)}/><span className="min-w-0 break-words">{[r.title,r.edition,r.release_date,r.catalog_number].filter(Boolean).join(" · ")} · #{r.id}</span></label>}/>
      <p className="text-sm">拟设首选：{selected===null?"未设置":"发行 #"+selected}</p>
      <Button disabled={busy||selected===current.release_id} onClick={()=>void save()}>保存首选</Button>
    </div>}
    {notice&&<p role="status" className="text-sm">{notice}</p>}
    {current&&<details className="text-sm"><summary>首选历史</summary><Paged<History> path={path+"/changes"} refreshKey={current.revision} id={v=>v.id} headers={["原首选","新首选","时间"]} cells={v=>[v.previous_release_id??"—",v.release_id??"—",v.confirmed_at]}/></details>}
  </section>;
}
