import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { api, APIError } from "./api";
import type { CollectionAlbum, CollectionArtist, Release } from "./api";
import { Button, Input } from "./ui";
import "./virtual-library.css";

const endpoint = "/virtual-mount";
// 仅比较服务端平台的尾分隔符，不修剪目标真实文件名中的空格或 POSIX 反斜杠。
function mountPathIdentity(path:string,os:string):string {
  if(os==="windows"){
    const clean=path.replace(/[\\/]+$/,"");
    return /^[A-Za-z]:$/.test(clean)||!clean?path:clean;
  }
  if(os==="linux"||os==="darwin")return path.replace(/\/+$/,"")||path;
  return path;
}
function mountPathFailure(e:unknown):string {
  return e instanceof APIError && e.status===409 ? e.message.match(/^409 挂载路径\/[a-z_]+: ([\s\S]+)$/)?.[1]??"" : "";
}

type Naming = { release_template: string; disc_template: string; track_template: string; layout: string };
type Settings = { strategy: string; unset: string; availability: string; artist_id: number; album_kind: string; album_id: number; release_id: number; holding: string; naming: Naming };
type Config = { id: number; revision: number; name: string; settings: Settings };
type MountStatus = { state: string; config_id?: number; path: string; published_snapshot: string; pending: boolean; check_needed: boolean; closing: boolean; active: number; last_error?: string; file_count: number; issue_count: number };
type VirtualFile = { path: string; track_id: number; htoa_confirmation_id?: number };
type Counts = { added: number; removed: number; renamed: number; updated: number; unchanged: number };
type Preview = { preview_id: string; stats: { ready: number; unavailable: number }; issue_count: number; naming_sample: VirtualFile[]; impact: Counts | null };
type TreeRow = { cursor_id: number; name: string; path: string; directory: boolean; file_count: number; track_id?: number; hidden_id?: number };
type Issue = { cursor_id: number; group_id?: number; release_id?: number; track_id?: number; preference_id?: number; candidate_ids?: number[]; reason: string; current?: { current?: { release_title: string; disc_number: number | null; disc_raw_number: string | null; track_number: number | null; track_raw_number: string | null; track_title: string | null } } };
type Change = { cursor_id: number; type: keyof Counts; before?: string; after?: string; content_changed: boolean };
type Choice = { id: number; kind?: string; label: string };
type Tab = "config" | "naming" | "issues";
type NamingField = keyof Naming;
function namingError(e:unknown):{field:NamingField;message:string}|undefined {
  if(!(e instanceof APIError)||e.status!==400)return;
  const match=e.message.match(/^400 命名规则\/(release_template|disc_template|track_template|layout): ([\s\S]+)$/);
  if(match)return {field:match[1] as NamingField,message:match[2]};
}
const presetLabels: Record<string, string> = { simple: "简洁日常", year: "年份与版本", collector: "专业发行收藏", flat: "多碟平铺", artistflat: "艺术家-专辑平铺", custom: "自定义" };
const simple: Naming = { release_template: '{album_artist.name|"未知艺术家"}/{release.title}', disc_template: "Disc {disc.number:02}", track_template: '{track.number:02|"未知轨号"} - {track.title|"未知曲目"}', layout: "multi" };
const presets: Record<string, Naming> = {
  simple,
  year: { ...simple, release_template: '{album_artist.name|"未知艺术家"}/{?release.year}{release.year} - {/}{release.title}{?release.edition} [{release.edition}]{/}' },
  collector: { ...simple, release_template: '{album_artist.name|"未知艺术家"}/{album.title}/{release.title}{?release.edition} [{release.edition}]{/}{?release.catalog_number} [{release.catalog_number}]{/}' },
  flat: { ...simple, layout: "flat", track_template: "{?disc.is_multi}{disc.number:02}-{/}" + simple.track_template },
  artistflat: { ...simple, release_template: '{album_artist.name|"未知艺术家"} - {release.title}' },
};
const presetDescriptions: Record<string, string> = { simple: "艺术家 / 发行 / 曲目", year: "艺术家 / 年份 - 发行 [版本] / 曲目", collector: "艺术家 / 专辑 / 具体发行 [版本] [目录号] / 曲目", flat: "艺术家 / 发行 / 碟号-轨号 - 曲目", artistflat: "艺术家 - 发行 / 曲目", custom: "使用当前自定义表达式" };
const fields = [
  ["album_artist.name", "专辑艺术家", 0], ["album.title", "专辑标题", 0], ["release.title", "发行标题", 0], ["release.edition", "版本", 0],
  ["release.date", "发行日期", 0], ["release.year", "发行年份", 0], ["release.label", "厂牌", 0], ["release.catalog_number", "目录号", 0],
  ["release.disc_total", "碟数", 0], ["release.track_total", "总曲数", 0], ["release.genre", "发行流派", 0], ["release.medium", "介质", 0],
  ["release.barcode", "条形码", 0], ["disc.number", "碟号", 1], ["disc.raw_number", "原始碟号", 1], ["disc.track_total", "碟片曲数", 1],
  ["disc.is_multi", "多碟", 1], ["track.number", "轨号", 2], ["track.raw_number", "原始轨号", 2], ["track.title", "曲目标题", 2],
  ["track.artist", "曲目署名", 2], ["track.genre", "曲目流派", 2], ["track.composer", "作曲者", 2], ["track.is_hidden", "隐藏音轨", 2],
] as const;
const reasons: Record<string, string> = { missing_asset_link: "缺少有效音频关联", source_location_unavailable: "固定版本无当前可用登记位置", unsupported_source_range: "固定来源格式或采样范围暂不支持", source_site_unavailable: "现场文件无法安全打开", source_unavailable: "固定来源不可用", source_ambiguous: "存在多个来源", source_conflict: "来源冲突", unsupported_flac_layout: "不支持的 FLAC 结构", unsupported_pcm_layout: "不支持的 WAV 采样布局", ape_decoder_unavailable: "APE 解码组件或读取不可用", preference_outside_scope: "首选发行不在当前范围", preference_required: "未设置首选，需明确选择", release_incomplete: "发行不完整或存在不可用曲目", release_no_tracks: "发行尚无登记曲目" };
const labels: Record<keyof Counts, string> = { added: "新增", removed: "移除", renamed: "改名", updated: "内容变化", unchanged: "不变" };
const states: Record<string, string> = { idle: "未挂载", mounted: "已挂载", unmounted: "未挂载（待重试）", uncertain: "挂载状态未确认" };
const equal = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const previewBase = (id: string) => endpoint + "/config-preview/" + encodeURIComponent(id);
function panel(title: string, children: ReactNode, description?: string) {
  return <section className="vl-card"><div className="vl-title"><h2>{title}</h2>{description && <p>{description}</p>}</div>{children}</section>;
}
function Field({ title, children }: { title: string; children: ReactNode }) {
  return <label className="vl-field"><span>{title}</span>{children}</label>;
}
function Select({ title, value, options, change, disabled }: { title: string; value: string; options: [string, string][]; change: (v: string) => void; disabled?: boolean }) {
  return <Field title={title}><select aria-label={title} value={value} disabled={disabled} onChange={e => change(e.target.value)}>{options.map(([v, label]) => <option key={v} value={v}>{label}</option>)}</select></Field>;
}
function Picker({ title, selected, path, kind, disabled, choose }: { title: string; selected: Choice | null; path: string; kind: "artist" | "album" | "release"; disabled: boolean; choose: (v: Choice | null) => void }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [pages, setPages] = useState<Choice[][]>([]);
  const [page, setPage] = useState(0);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const controller = useRef<AbortController | null>(null);
  function close() { setOpen(false); wrap.current?.querySelector<HTMLButtonElement>(".vl-pick-open")?.focus(); }
  function pick(v: Choice | null) { choose(v); close(); }
  useEffect(() => {
    if (!open) return;
    wrap.current?.querySelector<HTMLInputElement>("input")?.focus();
    const outside = (e: PointerEvent) => { if (!wrap.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);
  async function load(q: string, after?: Choice) {
    controller.current?.abort();
    const c = new AbortController();
    controller.current = c; setLoading(true); setError("");
    const params = new URLSearchParams({ q, limit: "20", after: String(after?.id ?? 0) });
    if (kind === "album" && after?.kind) params.set("after_kind", after.kind);
    try {
      const url = path + (path.includes("?") ? "&" : "?") + params.toString();
      let result: Choice[];
      if (kind === "artist") result = (await api<CollectionArtist[]>(url, "GET", undefined, c.signal)).map(r => ({ id: r.id, label: r.name }));
      else if (kind === "album") result = (await api<CollectionAlbum[]>(url, "GET", undefined, c.signal)).map(r => ({ id: r.id, kind: r.kind, label: r.title }));
      else result = (await api<Release[]>(url, "GET", undefined, c.signal)).map(r => ({ id: r.id, label: [r.title, r.edition, r.release_date, r.catalog_number].filter(Boolean).join(" · ") }));
      if (c.signal.aborted) return;
      if (after) { setPages(p => [...p, result]); setPage(p => p + 1); } else { setPages([result]); setPage(0); }
    } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (!c.signal.aborted) setLoading(false); }
  }
  useEffect(() => {
    if (!open) return;
    const timer = window.setTimeout(() => { void load(query); }, 180);
    return () => { window.clearTimeout(timer); controller.current?.abort(); };
  // Query/path changes must discard all previous cursors.
  }, [open, query, path]);
  const rows = pages[page] ?? [];
  return <div className="vl-field vl-pick" ref={wrap} onKeyDown={e => { if (e.key === "Escape" && open) { e.stopPropagation(); close(); } }}>
    <span className="vl-label">{title}</span><Button variant="outline" className="vl-pick-open" disabled={disabled} aria-label={title + "：" + (selected?.label ?? "全部")} aria-expanded={open} onClick={() => setOpen(v => !v)}><span>{selected?.label ?? "全部"}</span><span aria-hidden>⌄</span></Button>
    {open && <div className="vl-picker"><Input aria-label={"搜索" + title} placeholder={"搜索" + title} value={query} onChange={e => { setQuery(e.target.value); setPages([]); setPage(0); }} autoFocus />
      <div className="vl-picker-results"><button type="button" onClick={() => pick(null)}>全部</button>{rows.map(r => <button key={(r.kind ?? "") + r.id} type="button" aria-pressed={selected?.id === r.id && selected?.kind === r.kind} onClick={() => pick(r)}>{r.label}<small>{r.kind === "group" ? "发行组" : r.kind === "release" ? "独立发行" : title} #{r.id}</small></button>)}</div>
      {error && <p role="alert">{error}</p>}<div className="vl-row vl-between"><small>{loading ? "查询中…" : "第 " + (page + 1) + " 页"}</small><div className="vl-row"><Button variant="outline" disabled={loading || page === 0} onClick={() => setPage(v => v - 1)}>上一页</Button><Button variant="outline" disabled={loading || rows.length < 20} onClick={() => page + 1 < pages.length ? setPage(v => v + 1) : void load(query, rows[rows.length - 1])}>下一页</Button></div></div>
    </div>}
  </div>;
}
function usePages<T extends { cursor_id: number }>(path: string, limit = 50, startAfter = 0) {
  const [rows, setRows] = useState<T[]>([]);
  const [more, setMore] = useState(true);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const c = useRef<AbortController | null>(null);
  async function load(after = startAfter, append = false) {
    c.current?.abort();
    const ctrl = new AbortController(); c.current = ctrl;
    setLoading(true); setError("");
    try {
      const result = await api<T[]>(path + (path.includes("?") ? "&" : "?") + "limit=" + limit + "&after=" + after, "GET", undefined, ctrl.signal);
      if (!ctrl.signal.aborted) { setRows(v => append ? [...v, ...result] : result); setMore(result.length === limit); }
    } catch (e) { if (!ctrl.signal.aborted) setError(String(e)); }
    finally { if (!ctrl.signal.aborted) setLoading(false); }
  }
  useEffect(() => { setRows([]); setMore(true); void load(); return () => c.current?.abort(); }, [path, startAfter]);
  return { rows, more, loading, error, next: () => load(rows.at(-1)?.cursor_id ?? startAfter, true) };
}
function TreeBranch({ base, parent, expanded, toggle }: { base: string; parent: string; expanded: Set<string>; toggle: (p: string) => void }) {
  const page = usePages<TreeRow>(base + "/tree?parent=" + encodeURIComponent(parent));
  return <div className="vl-tree-branch">{page.rows.map(row => row.directory ?
    <div key={row.path}><button className="vl-tree-folder" aria-expanded={expanded.has(row.path)} onClick={() => toggle(row.path)}><span aria-hidden>{expanded.has(row.path) ? "▾" : "▸"}</span><span aria-hidden>▱</span><span>{row.name}</span><small>{row.file_count} 首</small></button>{expanded.has(row.path) && <div className="vl-tree-children"><TreeBranch base={base} parent={row.path} expanded={expanded} toggle={toggle} /></div>}</div> :
    <div className="vl-tree-file" key={row.path}><span aria-hidden>♪</span><span>{row.name}{row.hidden_id && <small> · HTOA（确认 {row.hidden_id}）</small>}</span></div>)}
    {page.error && <p role="alert">{page.error}</p>}{page.loading && <p role="status">正在读取目录…</p>}{!page.loading && !page.rows.length && !page.error && <p className="vl-muted">没有拟输出曲目。</p>}
    {page.more && !page.loading && <Button variant="outline" onClick={() => void page.next()}>加载更多（已显示 {page.rows.length} 项）</Button>}</div>;
}
// 命名样本只使用服务端提供的至多八首真实输出；其目录计数不是全库计数。
type SampleNode = {name:string;path:string;count:number;children:Map<string,SampleNode>;file?:VirtualFile};
function sampleTree(files: VirtualFile[]): SampleNode {
  const root: SampleNode={name:"",path:"",count:0,children:new Map()};
  for(const file of files.slice(0,8)){
    let parent=root;
    const parts=file.path.split("/");
    parent.count++;
    for(const [i,name] of parts.entries()){
      let child=parent.children.get(name);
      if(!child){
        child={name,path:parent.path?parent.path+"/"+name:name,count:0,children:new Map()};
        parent.children.set(name,child);
      }
      child.count++;
      if(i===parts.length-1)child.file=file;
      parent=child;
    }
  }
  return root;
}
function SampleBranch({node,expanded,toggle}:{node:SampleNode;expanded:Set<string>;toggle:(p:string)=>void}){
  const children=[...node.children.values()].sort((a,b)=>Number(!!a.file)-Number(!!b.file)||a.name.localeCompare(b.name));
  return <div className="vl-tree-branch">{children.map(child=>child.file?
    <div className="vl-tree-file" key={child.path}><span aria-hidden>♪</span><span>{child.name}{child.file.htoa_confirmation_id&&<small> · HTOA（确认 {child.file.htoa_confirmation_id}）</small>}</span></div>:
    <div key={child.path}><button className="vl-tree-folder" aria-expanded={expanded.has(child.path)} onClick={()=>toggle(child.path)}><span aria-hidden>{expanded.has(child.path)?"▾":"▸"}</span><span aria-hidden>▱</span><span>{child.name}</span><small>{child.count} 首</small></button>{expanded.has(child.path)&&<div className="vl-tree-children"><SampleBranch node={child} expanded={expanded} toggle={toggle}/></div>}</div>)}</div>;
}
function Directory({ preview, sample }: { preview: Preview; sample: boolean }) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const base = previewBase(preview.preview_id);
  const root=sampleTree(sample?preview.naming_sample??[]:[]);
  function toggle(p: string) { setExpanded(old => { const next = new Set(old); if (next.has(p)) next.delete(p); else next.add(p); return next; }); }
  async function expand() {
    if(sample){
      setExpanded(old=>new Set([...old,...[...root.children.values()].filter(n=>!n.file).map(n=>n.path)]));
      return;
    }
    const roots = await api<TreeRow[]>(base + "/tree?limit=50");
    setExpanded(old => new Set([...old, ...roots.filter(v => v.directory).map(v => v.path)]));
  }
  const [error, setError] = useState("");
  const empty=sample?root.count===0:preview.stats.ready===0;
  return <><div className="vl-row"><Button variant="outline" disabled={empty} onClick={() => void expand().catch(e => setError(String(e)))}>展开当前层</Button><Button variant="outline" disabled={empty} onClick={() => setExpanded(new Set())}>折叠全部</Button></div>{error && <p role="alert">{error}</p>}<div className="vl-tree" aria-label={sample?"命名样本目录树":"拟输出目录树"}>{sample?root.count?<SampleBranch node={root} expanded={expanded} toggle={toggle}/>:<p className="vl-muted">没有可输出路径</p>:<TreeBranch base={base} parent="" expanded={expanded} toggle={toggle}/>}</div></>;
}
function GroupIssue({item,openGroup}:{item:Issue;openGroup:(id:number)=>void}){
  const id=item.group_id!;
  const [album,setAlbum]=useState<CollectionAlbum>();
  const [rows,setRows]=useState<Release[]>([]);
  const [offset,setOffset]=useState(0);
  const [error,setError]=useState("");
  const [retry,setRetry]=useState(0);
  const ids=item.candidate_ids??[];
  useEffect(()=>{
    const c=new AbortController();
    setError("");setRows([]);
    void Promise.all([api<CollectionAlbum>("/collections/albums/group/"+id,"GET",undefined,c.signal),Promise.all(ids.slice(offset,offset+8).map(v=>api<Release>("/releases/"+v,"GET",undefined,c.signal)))]).then(([group,versions])=>{
      if(c.signal.aborted)return;
      if(group.kind!=="group"||group.id!==id||versions.some((v,i)=>v.group_id!==id||v.id!==ids[offset+i]))throw Error("专辑或候选身份已变化，请更新预览");
      setAlbum(group);setRows(versions);
    }).catch(e=>{if(!c.signal.aborted){setAlbum(undefined);setError(String(e));}});
    return ()=>c.abort();
  },[id,offset,retry,item]);
  return <div className="vl-issue" data-group-id={id}><div><strong>{album?.title??"正在核实专辑身份"}</strong>{album?.credit_text&&<p>{album.credit_text}</p>}<p className="vl-muted">{reasons[item.reason]??item.reason}</p><p className="vl-small">当前范围候选 {ids.length} 版</p>{rows.map(r=><p key={r.id}>{[r.title,r.edition,r.release_date,r.catalog_number].filter(Boolean).join(" · ")}</p>)}{error&&<><p role="alert">{error}</p><Button variant="outline" onClick={()=>setRetry(v=>v+1)}>重读身份</Button></>}{ids.length>8&&<div className="vl-row"><Button variant="outline" disabled={offset===0} onClick={()=>setOffset(v=>v-8)}>上一组候选</Button><Button variant="outline" disabled={offset+8>=ids.length} onClick={()=>setOffset(v=>v+8)}>下一组候选</Button></div>}<details className="vl-small"><summary>技术证据</summary>发行组 ID：{id}；原因：{item.reason}</details></div><Button variant="outline" disabled={!album} onClick={()=>openGroup(id)}>管理专辑首选发行</Button></div>;
}
type IssueReturn = { releaseID:number; trackID:number; reason:string; technicalOpen:boolean; revision:number; scope:string; scrollTop:number };
type IssueNavigation = (issue:Issue, technicalOpen:boolean)=>void;
const issueMatches = (item:Issue, target:IssueReturn) => item.release_id===target.releaseID && (item.track_id??0)===target.trackID && item.reason===target.reason;
function IssueList({preview,openIssue,openRelease,openGroup,startAfter,target,notice}:{preview:Preview;openIssue:IssueNavigation;openRelease:(id:number,trackID?:number)=>void;openGroup:(id:number)=>void;startAfter:number;target?:IssueReturn;notice?:string}) {
  const [after,setAfter]=useState(startAfter);
  const data=usePages<Issue>(previewBase(preview.preview_id)+"/issues",50,after);
  const list=useRef<HTMLDivElement>(null);
  const restored=useRef(false);
  useEffect(()=>{
    if(restored.current||data.loading||data.error||(!data.rows.length&&!notice))return;
    if(!target&&!notice)return;
    restored.current=true;
    const frame=requestAnimationFrame(()=>{
      const button=list.current?.querySelector<HTMLButtonElement>("[data-return-issue]");
      if(button && target){
        button.focus({preventScroll:true});
        window.scrollTo({top:target.scrollTop,behavior:"instant"});
        if(button.getBoundingClientRect().top<0||button.getBoundingClientRect().bottom>window.innerHeight)button.scrollIntoView({block:"center"});
      }else list.current?.querySelector<HTMLElement>("[data-return-summary]")?.focus();
    });
    return ()=>cancelAnimationFrame(frame);
  },[data.rows,data.loading,data.error,target,notice]);
  return <div ref={list}>{notice&&<p data-return-summary tabIndex={-1} role="status" className="vl-notice">{notice}</p>}
    {after>0&&<Button variant="outline" disabled={data.loading} onClick={()=>setAfter(v=>Math.max(0,v-50))}>上一组未输出项</Button>}
    {data.rows.map(item=>{
      if(item.group_id&&!item.release_id)return <GroupIssue key={item.cursor_id} item={item} openGroup={openGroup}/>;
      const current=item.current?.current;
      const exact=!!target&&issueMatches(item,target);
      return <div className="vl-issue" key={item.cursor_id}><div><strong>{current?.release_title??(item.release_id?"发行 #"+item.release_id:"发行组 #"+item.group_id)}</strong>{item.track_id&&<p>{[current?.disc_raw_number??current?.disc_number,current?.track_raw_number??current?.track_number,current?.track_title??"未知曲目"].filter(v=>v!=null).join(" · ")}</p>}<p className="vl-muted">{reasons[item.reason]??item.reason}</p><details className="vl-small" open={exact&&target?.technicalOpen?true:undefined}><summary>技术证据</summary>曲目 ID：{item.track_id??"—"}；原因：{item.reason}</details></div>{item.release_id?<Button variant="outline" data-return-issue={exact?"true":undefined} onClick={e=>openIssue(item,!!e.currentTarget.closest(".vl-issue")?.querySelector("details")?.open)}>查看发行版</Button>:(item.candidate_ids??[]).map(id=><Button key={id} variant="outline" onClick={()=>openRelease(id)}>查看发行 #{id}</Button>)}</div>;
    })}{data.loading&&<p role="status">读取未输出项…</p>}{data.error&&<p role="alert">{data.error}</p>}{!data.loading&&!data.rows.length&&!data.error&&<p className="vl-muted">没有未输出项。</p>}{data.more&&!data.loading&&<Button variant="outline" onClick={()=>void data.next()}>加载更多</Button>}</div>;
}
function Issues({preview,openIssue,openRelease,openGroup,returnTarget,onReturn}:{preview:Preview;openIssue:IssueNavigation;openRelease:(id:number,trackID?:number)=>void;openGroup:(id:number)=>void;returnTarget?:IssueReturn;onReturn:()=>void}) {
  // 每次由新 preview_id 挂载，快照首次真实触发器，不读 URL/旧游标作为授权。
  const [anchor]=useState(returnTarget);
  const [located,setLocated]=useState<{after:number;target?:IssueReturn;notice?:string}|undefined>(anchor?undefined:{after:0});
  useEffect(()=>{
    if(!anchor)return;
    const c=new AbortController();
    const q=new URLSearchParams({release_id:String(anchor.releaseID),track_id:String(anchor.trackID),reason:anchor.reason});
    void api<Issue[]>(previewBase(preview.preview_id)+"/issues/locate?"+q,"GET",undefined,c.signal).then(rows=>{
      if(c.signal.aborted)return;
      if(rows.length===1&&issueMatches(rows[0],anchor)&&Number.isSafeInteger(rows[0].cursor_id)&&rows[0].cursor_id>0&&rows[0].cursor_id<=preview.issue_count){
        setLocated({after:Math.floor((rows[0].cursor_id-1)/50)*50,target:anchor});
      }else setLocated({after:0,notice:rows.length?"无法唯一确认原未输出项，请检查当前列表。":"当前预览不再包含原未输出项，请检查当前列表。"});
      onReturn();
    }).catch(e=>{if(!c.signal.aborted){setLocated({after:0,notice:"尚未核实原未输出项："+String(e)});onReturn();}});
    return()=>c.abort();
  },[preview.preview_id,anchor]);
  if(!located)return <p role="status">正在核实原未输出项…</p>;
  return <IssueList preview={preview} openIssue={openIssue} openRelease={openRelease} openGroup={openGroup} startAfter={located.after} target={located.target} notice={located.notice}/>;
}
function Impact({ preview }: { preview: Preview }) {
  const data = usePages<Change>(previewBase(preview.preview_id) + "/impact", 20);
  return <><div className="vl-impact">{Object.entries(labels).map(([k, label]) => <div key={k}><strong>{preview.impact?.[k as keyof Counts] ?? "—"}</strong><small>{label}</small></div>)}</div><p className="vl-small">按曲目身份比较已挂载与拟输出；改名同时发生内容变化将在详情中标明。</p><details><summary>查看变化详情</summary><div className="vl-impact-list">{data.rows.map(r => <div key={r.cursor_id}><strong>{labels[r.type]}{r.type === "renamed" && r.content_changed ? " · 同时内容变化" : ""}</strong>{r.before && <p className="vl-muted">{r.before}</p>}{r.after && <p>{r.after}</p>}</div>)}</div>{data.error && <p role="alert">{data.error}</p>}{data.more && !data.loading && <Button variant="outline" onClick={() => void data.next()}>加载更多变化</Button>}</details></>;
}
export function VirtualMountPage({ openRelease = () => {}, openGroup=()=>{}, active = true, returnRevision = 0, onDraftState }: { openGroup?:(id:number)=>void; onDraftState?: (dirty: boolean) => void; openRelease?: (id: number, trackID?: number) => void; active?: boolean; returnRevision?: number }) {
  const [configs, setConfigs] = useState<Config[]>([]);
  const [draft, setDraft] = useState<Config>();
  const [state, setState] = useState<MountStatus>();
  const [path, setPath] = useState("");
  const [lastPath, setLastPath] = useState("");
 const [mountOS,setMountOS]=useState("");
 const [pathError,setPathError]=useState("");
  const [tab, setTab] = useState<Tab>("config");
  const [preview, setPreview] = useState<Preview>();
  const [error, setError] = useState("");
  const [previewError, setPreviewError] = useState("");
  const [previewInvalid, setPreviewInvalid] = useState(false);
  const [ruleError,setRuleError]=useState<{field:NamingField;message:string}>();
  const [advanced,setAdvanced]=useState(false);
  const [customSelected,setCustomSelected]=useState(false);
  const previewController = useRef<AbortController|null>(null);
  const [busy, setBusy] = useState(false);
  // 主操作未返回时，实际状态只能沿用最后一次确认；草稿预览失效不是挂载失败。
  const [mountProgress, setMountProgress] = useState("");
  const [statusWarning, setStatusWarning] = useState("");
  const [calculating, setCalculating] = useState(false);
  const [revision, setRevision] = useState(0);
  const [choices, setChoices] = useState<{ artist: Choice | null; album: Choice | null; release: Choice | null }>({ artist: null, album: null, release: null });
  const [notice, setNotice] = useState("");
  const returningIssue=useRef<IssueReturn|undefined>(undefined);
  const returningGroup=useRef<{id:number;revision:number}|undefined>(undefined);
  const [groupResult,setGroupResult]=useState("");
  const [focus, setFocus] = useState<"release_template" | "disc_template" | "track_template">("release_template");
  const [insertField, setInsertField] = useState("release.title");
  const editors = useRef<Record<string, HTMLTextAreaElement | null>>({});
  const operation = useRef(false);
  const initialized = useRef(false);
  const dirty = !!draft && !equal(configs.find(c => c.id === draft.id), draft);
  const saved = configs.find(c => c.id === draft?.id);
  useEffect(() => { onDraftState?.(dirty || !!state && mountPathIdentity(path,mountOS) !== (state.path || lastPath)); }, [dirty, state, path, lastPath, mountOS, onDraftState]);
  const draftKey = JSON.stringify(draft);
  const [previewKey, setPreviewKey] = useState("");
  const currentPreview = previewKey === draftKey && !busy && !calculating ? preview : undefined;
  useEffect(()=>{
    const target=returningGroup.current;
    if(!active||!currentPreview||!target||returnRevision<=target.revision)return;
    const c=new AbortController();
    void api<Issue[]>(previewBase(currentPreview.preview_id)+"/issues?group_id="+target.id+"&limit=1","GET",undefined,c.signal).then(rows=>{
      if(c.signal.aborted)return;
      setGroupResult(rows.length?"该专辑仍有首选发行问题，请检查当前收藏范围。":"该专辑首选发行问题已解除。");
      returningGroup.current=undefined;
    }).catch(e=>{if(!c.signal.aborted)setGroupResult("尚未核实该专辑问题是否解除："+String(e));});
    return ()=>c.abort();
  },[active,currentPreview?.preview_id,returnRevision]);
  const mounted = state?.state === "mounted";
  const disabled = busy || calculating || !draft;
  const actual = configs.find(c => c.id === state?.config_id);
  const pathChanged = mounted && !!state && mountPathIdentity(path,mountOS) !== state.path;
  const needApply = mounted && (pathChanged || state?.config_id !== draft?.id || state?.pending || state?.check_needed || !!(currentPreview?.impact && currentPreview.impact.added + currentPreview.impact.removed + currentPreview.impact.renamed + currentPreview.impact.updated) || !!saved && !!draft && !equal(saved.settings, draft.settings));
  async function refreshStatus() {
    const next = await api<MountStatus>(endpoint);
    setState(next); setStatusWarning(""); return next;
  }
  async function configList() {
    const all: Config[] = []; let after = 0;
    for (;;) {
      const rows = await api<Config[]>(endpoint + "/configs?limit=100&after=" + after);
      all.push(...rows);
      if (rows.length < 100) break;
      after = rows[rows.length - 1].id;
    }
    setConfigs(all); return all;
  }
  useEffect(() => {
    let ignore = false;
    if (!active) return;
    if (!initialized.current) void Promise.all([configList(), refreshStatus(), api<{path:string;os:string}>(endpoint + "/last-path")]).then(([list, status, remembered]) => {
      if (ignore) return;
      initialized.current = true; setMountOS(remembered.os); setLastPath(remembered.path); setPath(status.path || remembered.path); setDraft(list.find(c => c.id === status.config_id) ?? list[0]);
    }).catch(e => { if (!ignore) setError(String(e)); });
    else { if (!operation.current) void refreshStatus().catch(e => setStatusWarning("暂未能重新确认实际挂载状态："+String(e))); setRevision(v => v + 1); }
    return () => { ignore = true; };
  }, [active, returnRevision]);
  useEffect(() => {
    if (!draft) return;
    const s = draft.settings; const ctrl = new AbortController();
    const artist = s.artist_id ? api<{name:string}>("/artists/" + s.artist_id, "GET", undefined, ctrl.signal).then(r => ({ id: s.artist_id, label: r.name })).catch(() => ({ id: s.artist_id, label: "艺术家 #" + s.artist_id })) : Promise.resolve(null);
    const album = s.album_id ? api<CollectionAlbum>("/collections/albums/" + s.album_kind + "/" + s.album_id, "GET", undefined, ctrl.signal).then(r => ({ id: r.id, kind: r.kind, label: r.title })).catch(() => ({ id: s.album_id, kind: s.album_kind, label: "专辑 #" + s.album_id })) : Promise.resolve(null);
    const release = s.release_id ? api<Release>("/releases/" + s.release_id, "GET", undefined, ctrl.signal).then(r => ({ id: r.id, label: [r.title, r.edition].filter(Boolean).join(" · ") })).catch(() => ({ id: s.release_id, label: "发行 #" + s.release_id })) : Promise.resolve(null);
    void Promise.all([artist, album, release]).then(([a,b,c]) => { if (!ctrl.signal.aborted) setChoices({ artist:a, album:b, release:c }); });
    return () => ctrl.abort();
  }, [draft?.settings.artist_id, draft?.settings.album_id, draft?.settings.album_kind, draft?.settings.release_id]);
  useEffect(() => {
    setPreview(undefined); setPreviewKey(""); setPreviewError(""); setPreviewInvalid(false); setRuleError(undefined);
    if (!active || !draft || busy) return;
    const ctrl = new AbortController(); previewController.current=ctrl;
    const timer = window.setTimeout(() => {
      setCalculating(true);
      void api<Preview>(endpoint + "/config-preview", "POST", draft, ctrl.signal).then(p => { if (!ctrl.signal.aborted) { setPreview(p); setPreviewKey(draftKey); } }).catch(e => { if (!ctrl.signal.aborted) { const rule=namingError(e); setRuleError(rule); setPreviewError(rule?.message??String(e)); setPreviewInvalid(e instanceof APIError && (e.status===400||e.status===422)); } }).finally(() => { if (!ctrl.signal.aborted) setCalculating(false); });
    }, 350);
    return () => { window.clearTimeout(timer); ctrl.abort(); if(previewController.current===ctrl)previewController.current=null; setCalculating(false); };
  }, [draftKey, revision, active, busy]);
  function cancelPreview() {
    previewController.current?.abort(); previewController.current=null;
    setCalculating(false); setPreview(undefined); setPreviewKey(""); setPreviewInvalid(false); setRuleError(undefined);
    setPreviewError("已取消预览。已保存配置及原挂载不变，可重新计算。");
  }
  const settings = (v: Partial<Settings>) => setDraft(d => d && ({ ...d, settings: { ...d.settings, ...v } }));
  const naming = (v: Partial<Naming>) => { if (draft) settings({ naming: { ...draft.settings.naming, ...v } }); };
  async function action(run: () => Promise<void>, mountMessage = "") {
    if (operation.current || calculating) return;
    operation.current = true; setBusy(true); setError("");
    if (mountMessage) { setMountProgress(mountMessage); setNotice(""); setPathError(""); }
    let pathFailure="";
    try { await run(); }
    catch (e) {
      pathFailure=mountMessage?mountPathFailure(e):"";
      if(pathFailure){setPathError(pathFailure);setTab("config");}
      else setError((mountMessage ? "挂载操作未完成：" : "") + String(e) + "；请检查保存配置和实际挂载状态。");
    }
    finally {
      if (mountMessage) setMountProgress("主操作已返回，正在核对实际挂载状态。");
      try { await refreshStatus(); }
      catch (e) { setStatusWarning("暂未能重新确认实际挂载状态："+String(e)); }
      finally { operation.current = false; setMountProgress(""); setBusy(false); if(pathFailure)requestAnimationFrame(()=>{const el=document.getElementById("vl-path");el?.focus();el?.scrollIntoView({block:"nearest"});}); }
    }
  }
  async function save() {
    if (!draft) return;
    await action(async () => { const out = await api<Config>(endpoint + "/configs/" + draft.id, "PUT", draft); setDraft(out); await configList(); setNotice("配置已保存，未自动挂载或刷新。"); });
  }
  async function apply() {
    if (!draft) return;
    const message = mounted ? pathChanged ? "正在准备并更换挂载路径…" : "正在准备并应用刷新…" : "正在准备并挂载此配置…";
    await action(async () => {
      try { const result = await api<{ config: Config; status: MountStatus }>(endpoint + "/apply", "POST", { config: draft, path: path }); setDraft(result.config); setState(result.status); setLastPath(result.status.path); setPath(result.status.path); setNotice("已应用并确认实际挂载。"); }
      finally {
        setMountProgress("主操作已返回，正在核对保存配置和实际挂载状态。");
        // 读取配置失败不能覆盖原始主操作结果。
        try { const list = await configList(); const actualSaved = list.find(c => c.id === draft.id); if (actualSaved && actualSaved.revision !== draft.revision) setDraft(actualSaved); }
        catch(e) { setNotice("暂未能重新读取已保存配置："+String(e)+"；请重新读取配置和实际状态。"); }
      }
    }, message);
  }
  async function cascade(kind: "artist" | "album", choice: Choice | null) {
    if (!draft || operation.current) return;
    const old = draft.settings;
    const next = { ...old, ...(kind === "artist" ? {artist_id: choice?.id ?? 0} : {album_id: choice?.id ?? 0, album_kind: choice?.kind ?? ""}) };
    if (equal(old, next)) return;
    operation.current = true; setBusy(true); setError("");
    try {
      const query = (album: boolean, releaseID = 0) => {
        const p = new URLSearchParams({limit:"1"});
        if (next.artist_id) p.set("artist_id",String(next.artist_id));
        if (album && next.album_kind === "group") p.set("group_id",String(next.album_id));
        if (album && next.album_kind === "release") { p.set("id",String(next.album_id)); p.set("ungrouped","true"); }
        if (releaseID) p.set("id",String(releaseID));
        return api<Release[]>("/releases/query?" + p.toString());
      };
      if (kind === "artist" && next.artist_id && next.album_id && !(await query(true)).length) { next.album_id=0; next.album_kind=""; }
      if (next.release_id && ((next.album_kind === "release" && next.album_id !== next.release_id) || !(await query(true,next.release_id)).length)) next.release_id=0;
      setDraft(d => d && ({...d,settings:next}));
      setNotice(old.album_id !== next.album_id && kind === "artist" || old.release_id !== next.release_id ? "已清除不相容的下级选择。" : "范围已变更，相容的下级选择保留。");
    } catch(e) { setError("无法核实下级范围，原选择保留："+String(e)); }
    finally { operation.current=false; setBusy(false); }
  }
  function switchConfig(id: number) {
    if (dirty && !window.confirm("当前修改未保存，是否放弃？")) return;
    setDraft(configs.find(c => c.id === id)); setCustomSelected(false); setAdvanced(false); setNotice(""); setTab("config");
  }
  function copy() {
    if (!saved || dirty && !window.confirm("仅复制已保存配置，是否继续？")) return;
    void action(async () => { const next = await api<Config>(endpoint + "/configs/" + saved.id + "/copy", "POST", { revision: saved.revision }); await configList(); setDraft(next); setCustomSelected(false); setAdvanced(false); setNotice("新配置已保存，尚未挂载。"); });
  }
  function remove() {
    if (!saved || saved.id === state?.config_id || !window.confirm("删除所选配置？不会修改原件。")) return;
    void action(async () => { await api(endpoint + "/configs/" + saved.id, "DELETE", { revision: saved.revision }); const next = await configList(); setDraft(next[0]); setCustomSelected(false); setAdvanced(false); setNotice("配置已删除。"); });
  }
  if (!draft || !state) return <div className="vl-workspace"><h2 className="vl-page-title">虚拟曲库</h2>{error ? <p role="alert">{error}</p> : initialized.current && !configs.length ? <><p>没有已保存配置。</p><Button disabled={busy} onClick={()=>void action(async()=>{const out=await api<Config>(endpoint+"/configs","POST",{id:0,revision:0,name:"完整收藏",settings:{strategy:"all",unset:"all",availability:"available",artist_id:0,album_kind:"",album_id:0,release_id:0,holding:"",naming:simple}});await configList();setDraft(out);})}>创建曲库配置</Button></> : <p role="status">正在读取曲库配置…</p>}</div>;
  const n = draft.settings.naming;
  const preset = customSelected ? "custom" : Object.keys(presets).find(k => equal(presets[k], n)) ?? "custom";
  const nameProblem = !draft.name.trim() ? "请输入配置名称。" : configs.some(c => c.id !== draft.id && c.name.trim().normalize("NFC").toLowerCase() === draft.name.trim().normalize("NFC").toLowerCase()) ? "配置名称已存在。" : "";
  const zero = currentPreview?.stats.ready === 0;
  const block = nameProblem || previewError || (zero ? "当前范围没有可输出曲目。" : !path.trim() ? "请填写目标挂载路径。" : !currentPreview ? "拟输出尚未计算。" : "");
  function locateBlocked(){
    if(nameProblem){setTab("config");requestAnimationFrame(()=>document.getElementById("vl-name")?.focus());}
    else if(ruleError){setTab("naming");setAdvanced(true);requestAnimationFrame(()=>{const el=ruleError.field==="layout"?document.querySelector<HTMLElement>('.vl-workspace select[aria-label="碟片布局"]'):editors.current[ruleError.field];el?.focus();el?.scrollIntoView({block:"nearest"});});}
    else if(previewInvalid){setTab("config");requestAnimationFrame(()=>document.getElementById("vl-scope")?.focus());}
    else if(previewError)setRevision(v=>v+1);
    else if(zero){if(currentPreview?.issue_count)setTab("issues");else{setTab("config");requestAnimationFrame(()=>{const el=document.getElementById("vl-scope");el?.focus();el?.scrollIntoView({block:"nearest"});});}}
    else if(!path.trim()){setTab("config");requestAnimationFrame(()=>document.getElementById("vl-path")?.focus());}
    else setRevision(v=>v+1);
  }
  const releaseQuery = new URLSearchParams();
  if (draft.settings.artist_id) releaseQuery.set("artist_id", String(draft.settings.artist_id));
  if (draft.settings.album_kind === "group") releaseQuery.set("group_id", String(draft.settings.album_id));
  if (draft.settings.album_kind === "release") { releaseQuery.set("id", String(draft.settings.album_id)); releaseQuery.set("ungrouped", "true"); }
  const scope = focus === "release_template" ? 0 : focus === "disc_template" ? 1 : 2;
  function insert() {
    const el = editors.current[focus]; if (!el) return;
    const field = fields.find(f => f[0] === insertField && f[2] <= scope)?.[0]; if (!field) return;
    const start = el.selectionStart; const end = el.selectionEnd;
    setCustomSelected(true);
    naming({ [focus]: el.value.slice(0,start) + "{" + field + "}" + el.value.slice(end) });
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(start+field.length+2,start+field.length+2); });
  }
  const editor = (key: typeof focus, title: string) => <Field title={title}><textarea aria-label={title} aria-invalid={ruleError?.field===key} aria-describedby={ruleError?.field===key?"vl-template-error":undefined} rows={2} spellCheck={false} ref={el => { editors.current[key] = el; }} value={n[key]} disabled={busy} onFocus={() => { setFocus(key); setInsertField(key === "track_template" ? "track.title" : key === "disc_template" ? "disc.number" : "release.title"); }} onChange={e => {setCustomSelected(true);naming({ [key]: e.target.value });}} />{ruleError?.field===key&&<small id="vl-template-error" role="alert">{ruleError.message}</small>}</Field>;
  return <div className="vl-workspace">
    <header className="vl-head"><div><h2 className="vl-page-title">虚拟曲库</h2><p className="vl-muted">选择曲库配置，预览并挂载。</p></div><div className="vl-row"><Button disabled={disabled || !!block || state.closing || state.state === "uncertain"} onClick={() => void apply()}>{mounted ? pathChanged ? "应用并更换挂载路径" : needApply ? "应用配置并刷新" : "刷新曲库" : "挂载此配置"}</Button><Button variant="outline" disabled={disabled || state.state === "idle"} onClick={() => void action(async () => { await api(endpoint + "/unmount","POST",{}); setNotice("已正常卸载。"); }, "正在正常卸载…")}>卸载</Button></div></header>
    {mountProgress ? <div className="vl-notice" role="status" aria-label="挂载操作进度"><strong>{mountProgress}</strong><p className="vl-small">首次大曲库准备可能较久；操作完成后核对实际发布状态。</p></div> : busy ? <div className="vl-notice" role="status">正在处理配置…</div> : calculating ? <div className="vl-notice vl-row vl-between" role="status"><span>正在准备拟输出；首次大曲库准备可能较久，原挂载保持不变。</span><Button variant="outline" onClick={cancelPreview}>取消预览</Button></div> : block && (nameProblem || previewError || zero || !path.trim()) ? <div className="vl-notice vl-row vl-between" role="status"><span>无法挂载：{block}</span><Button variant="outline" disabled={busy} onClick={locateBlocked}>{nameProblem ? "修正配置名称" : ruleError ? "修正命名规则" : previewInvalid ? "修正配置" : previewError ? "重试预览" : zero ? currentPreview?.issue_count ? "查看未输出项" : "修正收藏范围" : !path.trim() ? "填写路径" : "更新预览"}</Button></div> : !currentPreview && <div className="vl-notice" role="status">等待拟输出计算…</div>}
    <section className="vl-card" aria-label="当前挂载状态"><div className="vl-row"><h2 className={mounted ? "vl-success" : ""}>{states[state.state] ?? state.state}</h2><span className="vl-small">{mountProgress || statusWarning ? "最近确认的实际状态" : mounted ? needApply ? "需要应用刷新" : "与当前配置一致" : "尚未发布"}</span></div><div className="vl-facts"><div><small>当前挂载配置</small><strong>{mounted ? actual?.name ?? "—" : "—"}</strong></div><div><small>实际挂载路径</small><strong className="vl-path">{mounted ? state.path : "—"}</strong></div></div><p className="vl-small">{mountProgress ? "当前显示最近确认的实际挂载；新配置尚待主操作结果确认。" : statusWarning ? "实际状态尚待重新确认，不以草稿或预览推断挂载结果。" : mounted ? needApply ? "原挂载内容保持不变，应用后才更新。" : "当前挂载内容已与所选配置同步。" : "选择配置后可直接挂载，不需要单独准备。"}</p>{pathChanged && <p className="vl-notice">拟挂载路径：{path}（尚未应用）</p>}<p className="vl-small">{mounted ? "已挂载 " + state.file_count + " 首 · " : ""}{currentPreview ? "当前预览 " + currentPreview.stats.ready + " 首 · 未输出 " + currentPreview.issue_count + " 项" : mountProgress ? "拟输出待主操作完成后重新计算" : calculating || !previewError ? "正在等待拟输出计算…" : "当前预览及未输出项无法计算"}</p>{!mountProgress && mounted && needApply && (currentPreview?.impact ? <Impact key={currentPreview.preview_id} preview={currentPreview}/> : <p className="vl-small">刷新影响：—（{previewError?"无法计算":"尚未计算"}）</p>)}{!mountProgress && !pathError && state.last_error && <p role="alert">{state.last_error}</p>}{statusWarning && !mountProgress && <div className="vl-row"><p role="alert">{statusWarning}</p><Button variant="outline" disabled={disabled} onClick={()=>void action(async()=>{await configList();setNotice("已重新读取保存配置。");})}>重新读取实际状态</Button></div>}</section>
    <div role="tablist" aria-label="虚拟曲库工作区" className="vl-tabs">{([["config","曲库配置"],["naming","命名模板"],["issues","未输出项"]] as [Tab,string][]).map(([k,label]) => <button key={k} role="tab" aria-selected={tab===k} onClick={() => setTab(k)}>{label}</button>)}</div>
    {tab === "config" && <>
      <section className="vl-card"><div className="vl-row vl-between"><div className="vl-title"><h2>配置与输出规则</h2><p>选择要使用的曲库配置及发行展示方式。</p></div><Button variant="outline" disabled={disabled} onClick={copy}>复制为新配置</Button></div>
        <div className="vl-fields"><Select title="已保存配置" value={String(draft.id)} options={configs.map(c => [String(c.id), c.name])} change={v => switchConfig(Number(v))} disabled={disabled}/><Field title="名称"><Input id="vl-name" aria-label="名称" maxLength={80} value={draft.name} disabled={busy} aria-invalid={!!nameProblem} onChange={e => setDraft({ ...draft, name: e.target.value })}/>{nameProblem && <small role="alert">{nameProblem}</small>}</Field>
        <Select title="发行选择" value={draft.settings.strategy} options={[["all","全部发行"],["preferred","首选发行"]]} change={strategy => settings({strategy})} disabled={busy}/><Select title="输出策略" value={draft.settings.availability} options={[["available","输出可用曲目"],["complete","仅完整可用发行"]]} change={availability => settings({availability})} disabled={busy}/>
        {draft.settings.strategy === "preferred" && <Select title="未设置首选" value={draft.settings.unset} options={[["all","保留全部"],["unique_available","仅唯一可用，否则待选择"]]} change={unset => settings({unset})} disabled={busy}/>}</div><div className="vl-row vl-between"><div><small>命名规则</small><p><strong>{presetLabels[preset]}</strong></p></div><Button variant="outline" onClick={() => setTab("naming")}>编辑命名模板</Button></div>
      </section>
      {panel("收藏范围",<><div id="vl-scope" tabIndex={-1} aria-label="收藏范围筛选" className="vl-fields">
        <Picker key="artist" title="艺术家" kind="artist" selected={choices.artist} path="/collections/artists" disabled={busy} choose={v => void cascade("artist",v)}/>
        <Picker key={"album:"+draft.settings.artist_id} title="专辑" kind="album" selected={choices.album} path={endpoint+"/album-options?artist_id="+draft.settings.artist_id} disabled={busy} choose={v => void cascade("album",v)}/>
        <Picker key={"release:"+draft.settings.artist_id+":"+draft.settings.album_kind+":"+draft.settings.album_id} title="发行版" kind="release" selected={choices.release} path={"/releases/query?"+releaseQuery.toString()} disabled={busy} choose={v => { setChoices(old => ({...old,release:v})); settings({release_id:v?.id ?? 0}); }}/>
        <Select title="收藏状态" value={draft.settings.holding} options={[["","全部状态"],["held","已收藏"],["unknown","未确认"],["former","曾收藏"],["lost","已遗失"],["unassociated","未关联"]]} change={holding => settings({holding})} disabled={busy}/></div><p className="vl-small">全部条件同时生效，不按同名推断身份。</p></>,"按已登记实体搜索选择，条件同时生效。")}
      {panel("挂载位置",<><Field title="目标挂载路径"><Input id="vl-path" aria-label="目标挂载路径" value={path} disabled={busy} aria-invalid={!!pathError} aria-describedby={pathError?"vl-path-error":undefined} onChange={e => {setPath(e.target.value);setPathError("");}} placeholder="绝对路径"/>{pathError&&<small id="vl-path-error" role="alert">{pathError}</small>}</Field><p className="vl-small">{pathChanged ? "目标路径尚未应用；成功挂载后才更新记忆。" : lastPath ? "使用最近一次成功挂载路径。" : "Linux/macOS 选择已有空绝对目录；Windows 选择尚不存在的绝对目录。"}</p><div className="vl-row"><Button variant="outline" disabled={disabled || !!nameProblem || previewInvalid} onClick={() => void save()}>保存配置</Button><span className="vl-small">{dirty ? "配置有未保存修改" : "配置已保存"}</span><Button className="vl-delete" variant="outline" disabled={disabled || draft.id === state.config_id || configs.length <= 1} onClick={remove}>删除配置</Button></div></>,"设置下一次挂载的位置；成功后记住该路径。")}
    </>}
    {tab === "naming" && <section className="vl-card"><div className="vl-row vl-between"><h2>命名模板</h2><span className="vl-small">{draft.name}</span></div><div className="vl-fields"><Select title="命名预设" value={preset} options={Object.entries(presetLabels).map(([k,v])=>[k,v])} change={v=> { if(v==="custom"){setCustomSelected(true);setAdvanced(true);}else if(presets[v]){setCustomSelected(false);setAdvanced(false);naming(presets[v]);} }} disabled={busy}/><Select title="碟片布局" value={n.layout} options={[["multi","仅多碟建立子目录"],["always","全部碟片建立子目录"],["flat","平铺"]]} change={layout=>{setCustomSelected(true);naming({layout});}} disabled={busy}/></div><div className="vl-notice"><small>组织方式</small><p>{presetDescriptions[preset]}</p></div><p className="vl-notice" role="status">{mountProgress ? "主操作进行中，完成后重新校验命名规则。" : previewError ? (ruleError ? "命名规则错误：" : previewInvalid ? "配置错误：" : "预览尚未完成：") + previewError : currentPreview ? "当前命名规则有效。" : "等待服务端校验。"}</p><details className="vl-advanced" open={advanced} onToggle={e=>setAdvanced(e.currentTarget.open)}><summary>高级编辑 · 自定义命名表达式</summary><div className="vl-advanced-body">{editor("release_template","发行目录模板")}<div className="vl-fields">{editor("disc_template","碟片目录模板")}{editor("track_template","曲目文件名模板（不含扩展名）")}</div><div className="vl-row"><Select title="插入字段（当前编辑框）" value={insertField} options={fields.filter(f=>f[2]<=scope).map(f=>[f[0],f[1]+" · "+f[0]])} change={setInsertField}/><Button variant="outline" disabled={busy} onClick={insert}>插入</Button></div><p className="vl-small">字段支持补零、默认值和单层可选区段。模板只生成名称，不更改标签。</p></div></details><div className="vl-row"><Button variant="outline" disabled={disabled || previewInvalid || !!nameProblem} onClick={() => void save()}>保存配置</Button><Button variant="outline" disabled={busy} onClick={() => {if(saved){setCustomSelected(false);setAdvanced(false);naming(saved.settings.naming);}}}>还原已保存命名规则</Button></div></section>}
    {tab === "issues" && <section className="vl-card"><div className="vl-row vl-between"><h2>未输出项</h2><div className="vl-row"><small>{currentPreview?.issue_count ?? "—"} 项</small><Button variant="outline" disabled={disabled} onClick={()=>setRevision(v=>v+1)}>更新预览</Button></div></div>{groupResult&&<p role="status" className="vl-notice">{groupResult}</p>}{currentPreview ? <Issues key={currentPreview.preview_id} preview={currentPreview} returnTarget={returningIssue.current&&returnRevision>returningIssue.current.revision&&draftKey===returningIssue.current.scope?returningIssue.current:undefined} onReturn={()=>{returningIssue.current=undefined;}} openIssue={(item,technicalOpen)=>{returningIssue.current={releaseID:item.release_id!,trackID:item.track_id??0,reason:item.reason,technicalOpen,revision:returnRevision,scope:draftKey,scrollTop:window.scrollY};openRelease(item.release_id!,item.track_id);}} openRelease={openRelease} openGroup={id=>{returningGroup.current={id,revision:returnRevision};setGroupResult("");openGroup(id);}}/> : <p className="vl-small" role={previewError?"alert":"status"}>{mountProgress ? "主操作进行中，完成后重新计算未输出项。" : previewError ? "无法计算未输出项："+previewError : "等待拟输出结果。"}</p>}</section>}
    {tab !== "issues" && <section className="vl-card"><div className="vl-row vl-between"><div className="vl-title"><h2>{tab==="naming" ? "命名样本预览" : "拟输出目录"}</h2><p>{tab==="naming" ? "有限样本（最多 8 首），用于快速检查命名效果。" : "完整拟输出范围，按需展开，不代表已挂载内容。"}</p></div><span className="vl-small">{currentPreview ? tab==="naming" ? "样本 "+(currentPreview.naming_sample?.length ?? 0)+" / "+currentPreview.stats.ready+" 首" : currentPreview.stats.ready+" 首拟输出 · "+currentPreview.issue_count+" 项未输出" : "—"}</span></div>
      {currentPreview ? <Directory key={currentPreview.preview_id+":"+tab} preview={currentPreview} sample={tab==="naming"}/> : <div className="vl-tree"><p className="vl-muted">{mountProgress ? "主操作进行中，完成后重新计算拟输出。" : calculating ? "正在准备拟输出…" : previewError ? "无法计算拟输出范围。" : "等待预览。"}</p></div>}
      <div className="vl-row vl-between"><p className="vl-small">挂载时自动完成必要校验及准备。</p><Button variant="outline" disabled={disabled} onClick={()=>setRevision(v=>v+1)}>更新预览</Button></div>
    </section>}
    <p className="vl-notice vl-small" role="status">{!mountProgress && notice || "原件只读；保存配置不会自动挂载。"}</p>{error && <p role="alert" className="vl-error">{error}</p>}
  </div>;
}
