import { Button, Card } from "./ui";
import { Status, Table, useLoad } from "./common";

type CountFields = Record<string, number | string | boolean | null>;
type Diagnostics = {
  service: CountFields; database: CountFields | null; database_available: boolean;
  mount: { available: boolean; state: string; active: number; closing: boolean; pending: boolean; has_error: boolean; retained_snapshot_resources: CountFields | null };
  virtual_config: CountFields; limits: CountFields; runtime: CountFields;
};
const fields: Record<string, string> = {
  status: "服务", port: "端口", loopback_only: "仅本机", uptime_seconds: "运行秒数", go_version: "Go", os: "平台", arch: "架构",
  schema_version: "数据库迁移版本", journal_mode: "日志模式", storages: "登记存储", ready_storages: "扫描完成的存储（历史观察）", running_scans: "未结束扫描记录", interrupted_scans: "历史中断扫描", mount_reservation: "持久挂载栅栏", snapshot_preparing: "快照准备中",
  max_handles: "句柄预算", image_mib: "图片逻辑预算 MiB", header_mib: "头部逻辑预算 MiB", builders: "打开构建槽", naming: "文件命名",
  snapshot_releases: "单快照发行版上限", snapshot_tracks: "单快照曲目上限", snapshot_preparations: "并行快照准备上限",
  active_handles: "活跃音频句柄", header_bytes: "非共享头部字节", image_count: "缓存图片数", image_bytes: "共享图片字节",
  heap_alloc_bytes: "Go 堆活跃字节", go_sys_bytes: "Go 运行时系统字节（非 RSS）", goroutines: "Goroutine 数", gomaxprocs: "GOMAXPROCS",
};
function Values({ values }: { values: CountFields }) {
  return <Table headers={["项目", "当前值"]} rows={Object.entries(values).map(([k, v]) => [fields[k] ?? k, typeof v === "boolean" ? (v ? "是" : "否") : v ?? "未知"])} />;
}
export function SystemDiagnostics() {
  const data = useLoad<Diagnostics>("/system/diagnostics");
  const v = data.data;
  return <Card title="运行配置与脱敏诊断">
    <Status error={data.error} loading={!v} />
    {v && <div className="space-y-3">
      <Values values={v.service} />
      {v.database_available && v.database ? <Values values={v.database} /> : <p role="status">数据库诊断暂不可用，不代表管理数据丢失。</p>}
      <p>挂载状态：{v.mount.state}；{v.mount.available ? "活跃操作/句柄 " + v.mount.active : "正在处理挂载操作"}；{v.mount.has_error ? "存在异常，请查看虚拟曲库页" : ""}</p>
      {v.mount.retained_snapshot_resources && <Values values={v.mount.retained_snapshot_resources} />}
      <h3 className="font-medium">当前启动配置（重启生效）</h3>
      <Values values={v.virtual_config} /><Values values={v.limits} />
      <h3 className="font-medium">Go 运行时观察</h3><Values values={v.runtime} />
      <p className="text-sm text-muted-foreground">预算为单快照逻辑资源上限，不是进程 RSS 或生产 SLA。该诊断不输出原件路径、标签、文件名及原始错误正文。启动参数调整后需正常卸载并重启服务。</p>
    </div>}
    <Button variant="outline" onClick={data.reload}>刷新运行诊断</Button>
  </Card>;
}
