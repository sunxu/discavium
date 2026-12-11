import {useEffect,useRef,useState} from "react";
import type {FormEvent} from "react";
import {api} from "./api";
import type {Release} from "./api";
import {Field,Status,optionalText,useLoad} from "./common";
import {ListEditor} from "./metadata-panel";
import {Button,Input} from "./ui";

type Snapshot={release:Release;genres:string[]|null;details:{region:string|null;barcode:string|null;medium:string|null}};
function EditForm({path,initial,done,cancel,onBusy}:{path:string;initial:Snapshot;done:()=>void;cancel:()=>void;onBusy:(busy:boolean)=>void}){
  const [draft,setDraft]=useState(initial);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const running=useRef(false);
  const r=draft.release,d=draft.details;
  const setRelease=(changes:Partial<Release>)=>setDraft(v=>({...v,release:{...v.release,...changes}}));
  const setDetails=(changes:Partial<Snapshot["details"]>)=>setDraft(v=>({...v,details:{...v.details,...changes}}));
  async function save(e:FormEvent){
    e.preventDefault();
    if(running.current||!r.title.trim())return;
    running.current=true;onBusy(true);setBusy(true);setError("");
    try{
      await api(path,"PUT",{expected:initial,value:draft});
      done();
    }catch(e){setError(String(e));}
    finally{running.current=false;onBusy(false);setBusy(false);}
  }
  return <form aria-label="编辑发行资料" className="space-y-3" onSubmit={save}>
    <h2 className="font-semibold text-base" tabIndex={-1} data-edit-heading>编辑发行资料 · #{r.id}</h2>
    <p className="rd-muted">只修改本发行版的登记资料；不改变艺术家身份、发行组、固定音源或原始文件。</p>
    <fieldset disabled={busy} className="space-y-3">
      <Field label="发行版标题"><Input required value={r.title} onChange={e=>setRelease({title:e.target.value})}/></Field>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="发行日期（年、月或日精度）"><Input value={r.release_date??""} onChange={e=>setRelease({release_date:optionalText(e.target.value)})}/></Field>
        <Field label="版本说明"><Input value={r.edition??""} onChange={e=>setRelease({edition:optionalText(e.target.value)})}/></Field>
        <Field label="厂牌"><Input value={r.label??""} onChange={e=>setRelease({label:optionalText(e.target.value)})}/></Field>
        <Field label="目录号"><Input value={r.catalog_number??""} onChange={e=>setRelease({catalog_number:optionalText(e.target.value)})}/></Field>
      </div>
      <ListEditor label="流派" value={draft.genres} setValue={genres=>setDraft(v=>({...v,genres}))} busy={busy}/>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="地区"><Input aria-label="地区" value={d.region??""} onChange={e=>setDetails({region:optionalText(e.target.value)})}/></Field>
        <Field label="条码"><Input aria-label="条码" value={d.barcode??""} onChange={e=>setDetails({barcode:optionalText(e.target.value)})}/></Field>
        <Field label="介质"><Input aria-label="介质" value={d.medium??""} onChange={e=>setDetails({medium:optionalText(e.target.value)})}/></Field>
      </div>
    </fieldset>
    <Status error={error} loading={busy}/>
    <div className="rd-edit-actions flex flex-wrap gap-2 justify-end"><Button type="submit" disabled={busy||!r.title.trim()}>{busy?"提交中…":"保存"}</Button><Button type="button" variant="outline" disabled={busy} onClick={cancel}>取消编辑</Button></div>
  </form>;
}
export function ReleaseDetailEditor({releaseID,done,cancel}:{releaseID:number;done:()=>void;cancel:()=>void}){
  const path="/releases/"+releaseID+"/metadata/detail-edit";
  const result=useLoad<Snapshot>(path);
  const dialog=useRef<HTMLDialogElement>(null);
  const busy=useRef(false);
  useEffect(()=>{
    const el=dialog.current;
    if(!el)return;
    const trigger=el.closest("section")?.querySelector<HTMLElement>("[data-rd-edit]");
    el.showModal();
    return ()=>{
      if(el.open)el.close();
      requestAnimationFrame(()=>{if(trigger?.isConnected)trigger.focus({preventScroll:true});});
    };
  },[]);
  useEffect(()=>{
    if(result.data?.release.id===releaseID)dialog.current?.querySelector<HTMLElement>("[data-edit-heading]")?.focus({preventScroll:true});
  },[result.data,releaseID]);
  return <dialog ref={dialog} aria-label="编辑发行资料" className="rd-edit-dialog" onCancel={e=>{e.preventDefault();if(!busy.current)cancel();}}>
    <Status error={result.error} loading={!result.data}/>{result.data?.release.id===releaseID?<EditForm path={path} initial={result.data} done={done} cancel={cancel} onBusy={v=>{busy.current=v;}}/>:<div className="flex flex-wrap gap-2">{result.error&&<Button type="button" variant="outline" onClick={result.reload}>重新读取发行资料</Button>}<Button type="button" variant="outline" onClick={cancel}>取消编辑</Button></div>}
  </dialog>;
}
