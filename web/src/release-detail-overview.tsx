import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { ArtistCredit, CollectionRelease, CoverView, EffectiveMetadata, Release, ReleaseCollection } from "./api";
import { Button, Card } from "./ui";
import { Status, useLoad } from "./common";
import { ReleasePreference } from "./release-preference";
import { ReleaseDetailSources } from "./release-detail-sources";
import { collectionFacts, metadataText, externalIdentityText } from "./release-detail-facts";
import type { ExternalIdentitySummary } from "./release-detail-facts";
import "./release-detail.css";

export type DetailSummary = { release_id: number; disc_count: number; track_count: number; unassociated_tracks: number };
type Props = {
  release: Release; revision: number; summary?: DetailSummary; summaryError: string; editor?: ReactNode; evidence:(pending:number)=>ReactNode; target:ReactNode; targetAction:ReactNode;
  edit: () => void; cover: () => void; fields:()=>void; identity: () => void; external:()=>void; sources: () => void; reviewSource:(archiveID:number)=>void; reviewEvidence:()=>void; filterUnassociated: () => void;
  openArchive: (id: number, releaseID: number) => void;
  openArtist:(id:number)=>void;openGroup:(id:number)=>void;
};
function Facts({ label, children }: { label: string; children: ReactNode }) {
  return <><dt>{label}</dt><dd>{children}</dd></>;
}
function Cover({ id }: { id: number }) {
  const [failed, setFailed] = useState(false);
  return failed ? <span>封面读取失败</span> : <img src={"/api/cover-images/" + id} alt="发行摘要正面封面" onError={() => setFailed(true)}/>;
}
export function ReleaseDetailOverview({ release, revision, summary, summaryError, edit, cover, fields, identity, external, sources, reviewSource, reviewEvidence, filterUnassociated, editor, evidence, target, targetAction, openArchive, openArtist, openGroup }: Props) {
  const path = "/releases/" + release.id;
  const credits = useLoad<ArtistCredit[]>(path + "/credits");
  const image = useLoad<CoverView>(path + "/cover");
  const collection = useLoad<ReleaseCollection>(path + "/collection");
  const collectionState=useLoad<{state:string;reference_tracks:number|null;covered_tracks:number|null;review_evidence:number}>(path+"/collection-state");
  const related = useLoad<CollectionRelease[]>("/releases/query?view=collection&id=" + release.id + "&limit=1&after=0");
  const metadata = useLoad<EffectiveMetadata>(path + "/metadata/effective");
  useEffect(() => { if (revision) { credits.reload(); image.reload(); collection.reload(); collectionState.reload(); related.reload(); metadata.reload(); } }, [revision]);
  const facts = collectionFacts(collection.data?.release_id === release.id ? collection.data : undefined, related.data?.find(v => v.id === release.id));
  const picture = image.data?.effective.image;
  const linked=summary?summary.track_count-summary.unassociated_tracks:undefined;
  const binding=useLoad<{identity:ExternalIdentitySummary}>(path+"/musicbrainz-binding");
  useEffect(()=>{if(revision)binding.reload();},[revision]);
  const field = (name: string, fallback?: string | null) => metadataText(metadata.data?.fields.find(v => v.field === name), fallback);
  const artist = metadata.data?.fields.find(v => v.field === "album_credits")?.mode === "cleared" ? "已清除" : credits.data ? credits.data.length ? credits.data.map(v => v.credited_name + v.join_phrase).join("") : "未知" : credits.error ? "读取失败" : "正在读取…";
  return <div className="release-detail-overview">
    <section aria-label="发行详情头部" data-release-id={release.id} className="min-w-0 space-y-3">
      <header className="rd-header">
        <button type="button" className="rd-cover" onClick={cover} aria-label="管理发行封面">
          {picture ? <Cover key={picture.id} id={picture.id}/> : <span>{image.error ? "封面读取失败" : image.data?.effective.mode === "cleared" ? "封面已清除" : image.data ? "无生效封面" : "读取封面…"}</span>}
        </button>
        <div className="rd-identity">
          <h2>{release.title}</h2><p className="rd-credit">已登记署名：{metadata.data?.fields.find(v=>v.field==="album_credits")?.mode==="cleared"||!credits.data?.length?artist:credits.data.map((v,i)=><span key={i}><button type="button" className="rd-link" aria-label={"查看艺术家 #"+v.artist_id+"："+v.credited_name} onClick={()=>openArtist(v.artist_id)}>{v.credited_name}</button>{v.join_phrase}</span>)}{release.group_id!==null&&<> · <button type="button" className="rd-link text-sm" onClick={()=>openGroup(release.group_id!)}>查看同专辑版本</button></>}</p>
          <p className="rd-muted">{[release.release_date, release.edition, release.label, release.catalog_number, metadata.data?.fields.some(v=>v.field==="medium"&&v.value!==null&&v.mode!=="cleared")?field("medium"):null].filter(Boolean).join(" · ") || "版本资料尚未登记"}</p>
          <p className="rd-muted">{summary ? summary.disc_count + " 碟 · " + summary.track_count + " 首已登记曲目" : "碟轨数量待读取"}</p>
          <p className="rd-muted">发行版 #{release.id}</p><Status error={credits.error || image.error || summaryError} loading={false}/>
        </div>
        <div className="rd-actions">{targetAction}<Button variant="outline" type="button" onClick={sources}>继续整理本地资源</Button><Button variant="outline" type="button" data-rd-edit disabled={!!editor} onClick={edit}>编辑发行资料</Button><Button type="button" variant="outline" onClick={cover}>封面管理</Button></div>
      </header>
      {editor}
    </section>
    <div className="rd-summary-grid">
      <Card title="收藏与音频来源" className="rd-summary-panel">
        <Status error={collection.error || related.error} loading={!collection.data || !related.data}/>
        <Status error={collectionState.error} loading={!collectionState.data&&!collectionState.error}/>
        {collectionState.data&&<div className="rd-actual-state"><p className={"font-semibold "+(collectionState.data.state==="complete"?"rd-positive":collectionState.data.state==="needs_review"?"rd-track-warning":"")}>{({complete:"已完整收藏",held_unknown:"已持有 · 完整度未知",partial:"部分收藏",needs_review:"待核查",not_held:"未确认当前持有"} as Record<string,string>)[collectionState.data.state]??"收藏状态未知"}</p><p className="text-sm">{collectionState.data.reference_tracks===null?"完整性参考未知":"有效覆盖 "+collectionState.data.covered_tracks+" / "+collectionState.data.reference_tracks+" 首参考曲目"}</p>{collectionState.data.review_evidence>0&&<button type="button" className="rd-link text-sm" onClick={reviewEvidence}>查看 {collectionState.data.review_evidence} 项独立待核查证据</button>}</div>}
        <div className="rd-holding-line"><strong className={facts.held&&facts.held>0?"rd-positive":""}>{facts.held===null?"持有事实待读取":facts.held>0?"有当前持有声明":"未确认当前持有"}</strong><span className="rd-muted">{facts.archives===null?"归属待核查":facts.archives+" 份关联原始资源"}</span></div>
        <div className="rd-coverage-line"><strong>{linked!==undefined&&summary&&summary.track_count>0?linked+" / "+summary.track_count:summary?"尚未登记曲目":"待读取"}</strong><span className="rd-muted">登记轨位已关联音源</span></div>
        {linked!==undefined&&summary&&summary.track_count>0&&collectionState.data?.review_evidence===0&&<progress className="rd-coverage-meter" aria-label="登记轨位已关联音源" value={linked} max={summary.track_count}/>}
        <div className="flex flex-wrap gap-x-3 gap-y-1 items-center">
          {summary&&summary.unassociated_tracks>0&&<button type="button" className="rd-link text-sm" onClick={filterUnassociated}>查看 {summary.unassociated_tracks} 首未关联曲目</button>}
          {facts.archives===0&&<button type="button" className="rd-link text-sm" onClick={sources}>选择已有原始资源</button>}
        </div>
        {facts.archives===0&&<p className="rd-attention">当前没有活动档案归属。仅登记发行不代表持有、缺失或丢失。</p>}
        <p className="rd-muted">关联不代表完整原抓或实际可播放；现场可播放性未核查。</p>
        <details className="rd-muted"><summary className="cursor-pointer">查看收藏统计证据</summary><dl className="rd-facts mt-2">
          <Facts label="当前持有档案">{facts.held??"未知"}</Facts><Facts label="持有档案的已登记轨覆盖">{facts.coverage}</Facts>
          <Facts label="独立完整原抓">{facts.complete??"未知"}</Facts><Facts label="活动音频关联">{facts.activeAudio}</Facts>
        </dl></details>
        <ReleaseDetailSources releaseID={release.id} revision={revision} openArchive={openArchive} reviewSource={reviewSource}/>
        <p className="rd-note text-sm">仅本版有效覆盖满足指定版愿望。其他版本、替代播放不计入本版。</p>
        {evidence(collectionState.data?.review_evidence??0)}
        <ReleasePreference key={release.group_id ?? "independent"} release={release}/>
      </Card>
      {target}
      <Card title="当前资料" className="rd-summary-panel">
        <Status error={metadata.error} loading={!metadata.data}/>
        <button type="button" className="rd-link text-sm self-start" onClick={identity}>管理发行身份</button>
        <dl className="rd-facts">
          <Facts label="厂牌">{field("label", release.label)}</Facts>
          <Facts label="目录号">{field("catalog_number", release.catalog_number)}</Facts>
          <Facts label="流派">{field("genres")}</Facts>
          <Facts label="地区">{field("region")}</Facts>
          <Facts label="条码">{field("barcode")}</Facts>
          <Facts label="介质">{field("medium")}</Facts>
          <Facts label="外部身份">{binding.error?"读取失败":externalIdentityText(binding.data?.identity)}</Facts>
        </dl>
        <p className="rd-muted rd-note">未登记字段保持未知，不以外部候选或原始标签推测。</p>
        <div className="flex flex-wrap gap-x-3 gap-y-2"><button type="button" className="rd-link text-sm" onClick={fields}>核查资料来源与修改历史</button><button type="button" className="rd-link text-sm" onClick={external}>MusicBrainz</button></div>
      </Card>
    </div>
  </div>;
}
