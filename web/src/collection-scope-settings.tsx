import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Status, useLoad } from "./common";
import { Button, Card, Input } from "./ui";
import { ScopeChangeDialog, hasFrozenScope } from "./collection-intent-scope";

type Profile = { id: number; name: string; types: string[]; referenced_artists: number };
type Profiles = { default_profile_id: number; profiles: Profile[] };
const types = [
  ["studio", "录音室专辑"], ["ep", "EP"], ["single", "单曲"], ["live", "现场"], ["compilation", "合辑"], ["other", "其他"],
] as const;
const typeNames = Object.fromEntries(types);
type Action = { kind: "create" } | { kind: "default" | "delete"; profile: Profile };

function ProfileDialog({ action, defaultID, close, done }: { action: Action; defaultID: number; close: () => void; done: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [name, setName] = useState("");
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const el = ref.current; if (!el) return;
    const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    el.showModal();
    return () => { if (el.open) el.close(); requestAnimationFrame(() => { if (trigger?.isConnected && trigger.getClientRects().length) trigger.focus({ preventScroll: true }); }); };
  }, []);
  const title = action.kind === "create" ? "新建收藏范围配置" : action.kind === "default" ? "确认设为默认配置" : "确认删除配置";
  async function submit() {
    if (busy || (action.kind === "create" && !name.trim())) return;
    setBusy(true); setError("");
    try {
      if (action.kind === "create") await api("/collection-scope/profiles", "POST", { name: name.trim(), types: selected });
      else if (action.kind === "default") await api("/collection-scope/default", "PUT", { profile_id: action.profile.id, expected_default_id: defaultID });
      else await api("/collection-scope/profiles/" + action.profile.id, "DELETE");
      done();
    } catch (err) { setError(err instanceof Error ? err.message : "操作失败"); }
    finally { setBusy(false); }
  }
  return <dialog ref={ref} className="rd-edit-dialog" aria-labelledby="scope-profile-dialog" onCancel={e => { e.preventDefault(); if (!busy) close(); }}>
    <form className="space-y-4" onSubmit={e => { e.preventDefault(); void submit(); }}>
      <h2 id="scope-profile-dialog" className="text-xl font-semibold">{title}</h2>
      {action.kind === "create" ? <>
        <label className="block space-y-1 text-sm"><span>配置名称</span><Input autoFocus value={name} maxLength={4096} onChange={e => setName(e.target.value)} disabled={busy}/></label>
        <fieldset className="space-y-2"><legend className="font-medium text-sm mb-2">纳入的正式发行类型</legend>
          {types.map(([value, label]) => <label key={value} className="flex gap-2 items-center text-sm"><input type="checkbox" checked={selected.includes(value)} disabled={busy} onChange={e => setSelected(old => e.target.checked ? [...old, value] : old.filter(t => t !== value))}/>{label}</label>)}
        </fieldset>
        <p className="text-sm text-muted-foreground">未知类型与非正式发行不自动纳入；允许空范围。</p>
      </> : action.kind === "default" ? <p className="text-sm">将「{action.profile.name}」设为以后新添加艺术家的默认配置。既有艺术家引用、实际收藏及收藏意愿保持不变。</p> : <p className="text-sm">删除「{action.profile.name}」。只有未被引用且不是默认配置时才能删除，不会自动迁移现有艺术家。</p>}
      <Status error={error} loading={busy}/>
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="outline" onClick={close} disabled={busy}>取消</Button>
        <Button type="submit" disabled={busy || (action.kind === "create" && !name.trim())}>{action.kind === "create" ? "新建配置" : action.kind === "default" ? "设为默认" : "确认删除"}</Button>
      </div>
    </form>
  </dialog>;
}

export function CollectionScopeSettings() {
  const data = useLoad<Profiles>("/collection-scope/profiles");
  const [action, setAction] = useState<Action>();
  const [editing,setEditing]=useState<Profile>();
  return <Card title="收藏范围配置">
    <div className="flex flex-wrap justify-between gap-3 items-center"><p className="text-sm text-muted-foreground">配置由艺术家共享引用，默认配置仅用于以后新增艺术家。</p><Button disabled={hasFrozenScope()||!data.data} onClick={() => setAction({ kind: "create" })}>新建配置</Button></div>
    <Status error={data.error} loading={!data.data && !data.error}/>
    {data.error && <Button variant="outline" onClick={data.reload}>重新读取配置</Button>}
    {data.data?.profiles.map(profile => {
      const isDefault = data.data?.default_profile_id === profile.id;
      return <div key={profile.id} className="flex flex-wrap justify-between gap-3 items-start border-b border-border pb-3">
        <div className="min-w-0 space-y-1"><p className="font-medium [overflow-wrap:anywhere]">{profile.name}{isDefault && <span className="ml-2 rounded bg-muted px-2 py-1 text-xs text-muted-foreground">默认</span>}</p><p className="text-sm text-muted-foreground">{profile.types.map(t => typeNames[t]).filter(Boolean).join("、") || "空范围"} · {profile.referenced_artists} 位艺术家引用</p></div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setEditing(profile)}>编辑配置</Button>
          {!isDefault && <Button variant="outline" disabled={hasFrozenScope()} onClick={() => setAction({ kind: "default", profile })}>设为默认</Button>}
          {!isDefault && profile.referenced_artists === 0 && <Button variant="outline" disabled={hasFrozenScope()} onClick={() => setAction({ kind: "delete", profile })}>删除</Button>}
          {(isDefault || profile.referenced_artists > 0) && <span className="self-center text-xs text-muted-foreground">不可删除</span>}
        </div>
      </div>;
    })}
    {editing&&<ScopeChangeDialog change={{mode:"edit_profile",profile_id:editing.id}} profile={editing} cancel={()=>setEditing(undefined)} done={()=>{setEditing(undefined);data.reload();}}/>}
    {action && data.data && <ProfileDialog action={action} defaultID={data.data.default_profile_id} close={() => setAction(undefined)} done={() => { setAction(undefined); data.reload(); }}/>}
  </Card>;
}
