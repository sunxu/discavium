import type { ArtistCredit, CoverView, Release } from "./api";
import { Button, Card } from "./ui";
import { Status, useLoad } from "./common";

// 仅在当前发行详情读取两个现有资源，不在发行列表逐项请求封面及署名。
export function ReleaseSummary({ release }: { release: Release }) {
  const credits = useLoad<ArtistCredit[]>("/releases/" + release.id + "/credits");
  const cover = useLoad<CoverView>("/releases/" + release.id + "/cover");
  const image = cover.data?.effective.image;
  return <Card title="发行资料摘要">
    <div className="flex flex-wrap gap-4">
      <div className="flex h-32 w-32 shrink-0 items-center justify-center overflow-hidden rounded-md border border-border bg-muted">
        {image ? <img className="h-full w-full object-contain" src={"/api/cover-images/" + image.id} alt="发行摘要正面封面" /> : <span className="p-2 text-center text-sm text-muted-foreground">{cover.error ? "封面读取失败" : cover.data ? "无生效封面" : "读取封面…"}</span>}
      </div>
      <div className="min-w-0 flex-1 space-y-2">
        <h3 className="break-words text-xl font-semibold">{release.title}</h3>
        <p>已登记署名：{credits.data ? credits.data.length ? credits.data.map(v => v.credited_name + v.join_phrase).join("") : "未知" : credits.error ? "读取失败" : "读取中…"}</p>
        <p>发行日期：{release.release_date ?? "未知"} · 版本：{release.edition ?? "未知"}</p>
        <p>厂牌：{release.label ?? "未知"} · 目录号：{release.catalog_number ?? "未知"}</p>
        <p className="text-sm text-muted-foreground">登记资料与生效本地封面；不表示实际收藏或原件健康。收藏事实及字段来源在下方核查。</p>
      </div>
    </div>
    <Status error={credits.error || cover.error} loading={false}/>
    <Button variant="outline" onClick={() => { credits.reload(); cover.reload(); }}>刷新摘要署名与封面</Button>
  </Card>;
}
