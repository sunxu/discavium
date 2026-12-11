import { useEffect, useState } from "react";
import type { Archive, FileEntry, Release } from "./api";
import { Button, Card } from "./ui";
import { Paged, Status, useLoad } from "./common";
import { holdingLabel, sourceLabel } from "./collection";
import type { FileReviewFilter } from "./verification-panel";

const categories = [
  { key: "ungrouped", title: "未归组登记文件", description: "当前没有活动档案成员关系的登记位置；包括附属文件及异常观察。目录仅供候选审核，不自动归组。" },
  { key: "unassociated", title: "无活动档案归属的发行版", description: "目前未确认档案归属的发行资料；仅登记发行不代表持有、缺失或丢失。", path: "/releases/query?holding=unassociated" },
  { key: "unknown", title: "含未知持有事实的发行版", description: "至少有一个活动归属的档案，其人工持有事实仍为未知。不是存储离线、文件缺失或内容损坏的判定。", path: "/releases/query?holding=unknown" },
  { key: "unassociated_track", title: "含无活动音频关联曲目的发行版", description: "至少有一首已登记曲目没有活动音频关联。不包括仅离线的已关联音源，也不判断官方曲目缺失或完整原抓。打开发行版的碟片与曲目，核查固定来源登记。", path: "/releases/query?unassociated_track=true" },
  { key: "conflict", title: "含已知音频内容冲突的发行版", description: "活动音频关系上已有内容版本冲突证据；未知、未校验、离线及已解除关系不计入。请核查固定来源与校验历史。", path: "/releases/query?source_conflict=true" },
] as const;
export type PendingCategory = typeof categories[number]["key"];
type Category = PendingCategory;
export type PendingReleaseFilter = Exclude<Category, "ungrouped">;

// 按需复用既有有界查询，不构造第二份业务状态，不逐对象读取全库。
export function PendingEvidence({ initialCategory, openRelease, openUngrouped, openVerification, revision=0, onReady }: { revision?:number;onReady?:()=>void;initialCategory?: PendingCategory; openRelease: (id: number, filter: PendingReleaseFilter) => void; openUngrouped: () => void; openVerification: (filter: FileReviewFilter) => void }) {
  const [category, setCategory] = useState<Category | undefined>(initialCategory);
  const current = categories.find(v => v.key === category);
  return <Card title="待核查业务证据">
    <p className="text-sm text-muted-foreground">按已登记业务事实查询可继续审核的对象，与本会话冻结请求独立。各类可能重叠，结果不是完整问题总数；没有结果也不代表全库通过验证。点击类别才读取对应分页，不执行现场检查或自动确认。</p>
    <div className="my-3 flex flex-wrap gap-2">{categories.map(v => <Button key={v.key} type="button" variant={v.key === category ? "default" : "outline"} aria-pressed={v.key === category} onClick={() => setCategory(old => old === v.key ? undefined : v.key)}>{v.title}</Button>)}</div>
    <div className="flex flex-wrap gap-2">
      <Button variant="outline" onClick={() => openVerification("no_baseline")}>核查待建立字节基准的文件</Button>
      <Button variant="outline" onClick={() => openVerification("observation_attention")}>核查登记观察异常或未完成的文件</Button>
    </div>
    {current && <div className="space-y-2">
      <p>{current.description}</p>
      {current.key === "ungrouped" ? <>
        <Button variant="outline" onClick={openUngrouped}>进入未归组审核</Button>
        <Paged<FileEntry> key={current.key} path="/archives/ungrouped-files" id={v => v.location_id} headers={["登记路径", "存储", "格式", "登记观察"]} cells={v => [v.relative_path, v.storage_id, v.format || "其他", v.observation_state]} />
      </> : <Paged<Release> key={current.key} refreshKey={revision} onLoaded={onReady} path={current.path} id={v => v.id} headers={["发行版", "版本", "日期", "厂牌", "操作"]} cells={v => [v.title, v.edition ?? "未知", v.release_date ?? "未知", v.label ?? "未知", <Button variant="outline" data-return-key={"pending:"+current.key+":"+v.id} onClick={() => openRelease(v.id, current.key)}>核查发行版 #{v.id}</Button>]} />}
    </div>}
  </Card>;
}

// 每页五项，保持与原型相同的紧凑任务列表；游标由服务端登记身份决定。
export type ResourceTaskKind="unidentified"|"additional_source";
export type ResourceTaskHistory=Record<ResourceTaskKind,number[]>;
function ResourceTaskList({kind,title,description,action,openArchive,history,setHistory}:{kind:ResourceTaskKind;title:string;description:string;action:string;openArchive:(id:number,review?:boolean)=>void;history:number[];setHistory:(v:number[])=>void}){
  const after=history[history.length-1];
  const page=useLoad<Archive[]>("/archives/pending?kind="+kind+"&after="+after+"&limit=5");
  // 返回时重新查询当前游标；任务全部处理后回退到上一页，而非保留空的旧任务。
  useEffect(()=>{if(page.data?.length===0&&history.length>1)setHistory(history.slice(0,-1));},[page.data]);
  return <Card title={title}>
    <p className="mb-2 text-sm text-muted-foreground">{description}</p>
    <Status error={page.error} loading={!page.data}/>
    {page.data&&<><div className="divide-y divide-border">{page.data.map(v=><div key={v.id} className="flex flex-wrap items-center justify-between gap-2 py-2"><div className="min-w-0 flex-1"><p className="font-medium break-words">{v.name}</p><p className="text-xs text-muted-foreground">{sourceLabel(v.source_kind)} · {holdingLabel(v.collection_state)}</p></div><Button variant="outline" onClick={()=>openArchive(v.id,kind==="unidentified")}>{action+" #"+v.id}</Button></div>)}</div>{!page.data.length&&<p className="py-2 text-sm text-muted-foreground">{history.length===1?"暂无此类事项。":"暂无更多事项。"}</p>}
    {(history.length>1||page.data.length===5)&&<div className="mt-2 flex gap-2"><Button variant="outline" disabled={history.length===1} onClick={()=>setHistory(history.slice(0,-1))}>上一页</Button><Button variant="outline" disabled={page.data.length<5} onClick={()=>{const last=page.data?.at(-1);if(last)setHistory([...history,last.id]);}}>下一页</Button></div>}</>}
  </Card>;
}
export function PendingResourceTasks({openArchive,history,onHistory}:{openArchive:(id:number,review?:boolean)=>void;history:ResourceTaskHistory;onHistory:(kind:ResourceTaskKind,v:number[])=>void}){
  return <section aria-label="已登记资源整理任务" className="space-y-3">
    <ResourceTaskList kind="unidentified" title="尚未识别发行的原始资源" description="已登记档案尚无活动发行归属。" action="识别发行资料" openArchive={openArchive} history={history.unidentified} setHistory={v=>onHistory("unidentified",v)}/>
    <ResourceTaskList kind="additional_source" title="附加音源待确认" description="已归属且有登记 FLAC 成员，本档案对应归属尚无活动固定音源，而同发行另有活动固定关系。仅核查，不自动替换固定来源。" action="查看原始资源" openArchive={openArchive} history={history.additional_source} setHistory={v=>onHistory("additional_source",v)}/>
  </section>;
}
