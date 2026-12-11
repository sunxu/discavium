import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { ArtistCredit, CollectionRelease, CoverView, EffectiveMetadata, Release, ReleaseCollection } from "./api";
import { Button, Card } from "./ui";
import { Status, useLoad } from "./common";
import { ReleaseDetailSources } from "./release-detail-sources";
import { collectionFacts, metadataText } from "./release-detail-facts";
import "./release-detail.css";

export type DetailSummary = { release_id: number; disc_count: number; track_count: number; unassociated_tracks: number };
type Props = {
  release: Release; revision: number; summary?: DetailSummary; summaryError: string; editor?: ReactNode;
  edit: () => void; cover: () => void; fields:()=>void; identity: () => void; sources: () => void; reviewSource:(archiveID:number)=>void; filterUnassociated: () => void;
  openArchive: (id: number, releaseID: number) => void;
};
function Facts({ label, children }: { label: string; children: ReactNode }) {
  return <><dt>{label}</dt><dd>{children}</dd></>;
}
function Cover({ id }: { id: number }) {
  const [failed, setFailed] = useState(false);
  return failed ? <span>封面读取失败</span> : <img src={"/api/cover-images/" + id} alt="发行摘要正面封面" onError={() => setFailed(true)}/>;
}
export function ReleaseDetailOverview({ release, revision, summary, summaryError, edit, cover, fields, identity, sources, reviewSource, filterUnassociated, editor, openArchive }: Props) {
  const path = "/releases/" + release.id;
  const credits = useLoad<ArtistCredit[]>(path + "/credits");
  const image = useLoad<CoverView>(path + "/cover");
  const collection = useLoad<ReleaseCollection>(path + "/collection");
  const related = useLoad<CollectionRelease[]>("/releases/query?view=collection&id=" + release.id + "&limit=1&after=0");
  const metadata = useLoad<EffectiveMetadata>(path + "/metadata/effective");
  useEffect(() => { if (revision) { credits.reload(); image.reload(); collection.reload(); related.reload(); metadata.reload(); } }, [revision]);
  const facts = collectionFacts(collection.data?.release_id === release.id ? collection.data : undefined, related.data?.find(v => v.id === release.id));
  const picture = image.data?.effective.image;
  const field = (name: string, fallback?: string | null) => metadataText(metadata.data?.fields.find(v => v.field === name), fallback);
  const artist = metadata.data?.fields.find(v => v.field === "album_credits")?.mode === "cleared" ? "已清除" : credits.data ? credits.data.length ? credits.data.map(v => v.credited_name + v.join_phrase).join("") : "未知" : credits.error ? "读取失败" : "正在读取…";
  return <div className="release-detail-overview">
    <section aria-label="发行详情头部" data-release-id={release.id} className="min-w-0 space-y-3">
      <header className="rd-header">
        <button type="button" className="rd-cover" onClick={cover} aria-label="管理发行封面">
          {picture ? <Cover key={picture.id} id={picture.id}/> : <span>{image.error ? "封面读取失败" : image.data?.effective.mode === "cleared" ? "封面已清除" : image.data ? "无生效封面" : "读取封面…"}</span>}
        </button>
        <div className="rd-identity">
          <h2>{release.title}</h2><p className="rd-credit">已登记署名：{artist}</p>
          <p className="rd-muted">{[release.release_date, release.edition, release.label, release.catalog_number].filter(Boolean).join(" · ") || "版本资料尚未登记"}</p>
          <p className="rd-muted">{summary ? summary.disc_count + " 碟 · " + summary.track_count + " 首已登记曲目" : "碟轨数量待读取"}</p>
          <p className="rd-muted">发行版 #{release.id}</p><Status error={credits.error || image.error || summaryError} loading={false}/>
        </div>
        <div className="rd-actions"><Button type="button" variant="outline" onClick={edit}>编辑发行资料</Button><Button type="button" variant="outline" onClick={identity}>管理发行身份</Button></div>
      </header>
      {editor && <div className="rounded-md border border-border bg-card p-3">{editor}</div>}
    </section>
    <div className="rd-summary-grid">
      <Card title="收藏与音频来源" className="rd-summary-panel">
        <Status error={collection.error || related.error} loading={!collection.data || !related.data}/>
        <dl className="rd-facts">
          <Facts label="活动归属档案">{facts.archives ?? "未知"}</Facts>
          <Facts label="当前持有档案">{facts.held ?? "未知"}</Facts>
          <Facts label="登记轨位已关联音源">{summary && summary.track_count > 0 ? (summary.track_count - summary.unassociated_tracks) + " / " + summary.track_count : summary ? "尚未登记曲目" : "未知"}</Facts>
          <Facts label="持有档案的已登记轨覆盖">{facts.coverage}</Facts>
          <Facts label="独立完整原抓">{facts.complete ?? "未知"}</Facts>
          <Facts label="活动音频关联">{facts.activeAudio}</Facts>
          <Facts label="现场可播放性">未核查</Facts>
        </dl>
        {summary && summary.unassociated_tracks > 0 && <button type="button" className="rd-attention text-left" onClick={filterUnassociated}>查看 {summary.unassociated_tracks} 首未关联曲目</button>}
        {facts.archives === 0 && <p className="rd-attention">当前没有活动档案归属。仅登记发行不代表持有、缺失或丢失。</p>}
        <p className="rd-muted">覆盖、归属、持有和现场健康分别判断。</p>
        <ReleaseDetailSources releaseID={release.id} revision={revision} openArchive={openArchive} reviewSource={reviewSource}/>
        <Button type="button" variant="outline" onClick={sources}>{facts.archives === 0 ? "选择已有原始资源" : "继续整理"}</Button>
      </Card>
      <Card title="当前资料" className="rd-summary-panel">
        <Status error={metadata.error} loading={!metadata.data}/>
        <dl className="rd-facts">
          <Facts label="发行日期">{field("release_date", release.release_date)}</Facts>
          <Facts label="版本说明">{field("edition", release.edition)}</Facts>
          <Facts label="厂牌">{field("label", release.label)}</Facts>
          <Facts label="目录号">{field("catalog_number", release.catalog_number)}</Facts>
          <Facts label="流派">{field("genres")}</Facts>
        </dl>
        <p className="rd-muted">仅展示当前支持的资料，不从原始标签推测未知字段。</p>
        <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" onClick={fields}>维护元数据与来源</Button><Button type="button" variant="outline" onClick={cover}>管理封面</Button></div>
      </Card>
    </div>
  </div>;
}
