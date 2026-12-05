import { useState } from "react";
import { api } from "./api";
import { BackupPanel } from "./backup-panel";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table, useLoad } from "./common";

type CountFields = Record<string, number | string | boolean | null>;
type VirtualConfig = { max_handles: number; image_mib: number; header_mib: number; builders: number; naming: string };
type Diagnostics = {
  service: CountFields; build: CountFields; database: CountFields | null; database_available: boolean;
  mount: { available: boolean; state: string; active: number; closing: boolean; pending: boolean; has_error: boolean; retained_snapshot_resources: CountFields | null };
  virtual_config: VirtualConfig; limits: CountFields; runtime: CountFields;
};
const fields: Record<string, string> = {
  status: "服务", port: "端口", loopback_only: "仅本机", uptime_seconds: "运行秒数", go_version: "Go", os: "平台", arch: "架构",
  revision: "实际构建提交", modified: "构建时工作树有修改", cgo_enabled: "CGO", embedded_web: "内嵌 Web",
  schema_version: "数据库迁移版本", journal_mode: "日志模式", storages: "登记存储", ready_storages: "扫描完成的存储（历史观察）", running_scans: "未结束扫描记录", interrupted_scans: "历史中断扫描", mount_reservation: "持久挂载栅栏", snapshot_preparing: "快照准备中",
  max_handles: "句柄预算", image_mib: "图片逻辑预算 MiB", header_mib: "头部逻辑预算 MiB", builders: "打开构建槽", naming: "文件命名",
  snapshot_releases: "单快照发行版上限", snapshot_tracks: "单快照曲目上限", snapshot_preparations: "并行快照准备上限",
  active_handles: "活跃音频句柄", header_bytes: "非共享头部字节", image_count: "缓存图片数", image_bytes: "共享图片字节",
  heap_alloc_bytes: "Go 堆活跃字节", go_sys_bytes: "Go 运行时系统字节（非 RSS）", goroutines: "Goroutine 数", gomaxprocs: "GOMAXPROCS",
};
function Values({ values }: { values: CountFields }) {
  return <Table headers={["项目", "当前值"]} rows={Object.entries(values).map(([k, v]) => [fields[k] ?? k, typeof v === "boolean" ? (v ? "是" : "否") : v ?? "未知"])} />;
}
function ConfigEditor({ port, config }: { port: number; config: VirtualConfig }) {
  const [draft, setDraft] = useState({ port: String(port), max_handles: String(config.max_handles), image_mib: String(config.image_mib), header_mib: String(config.header_mib), builders: String(config.builders), naming: config.naming });
  const [result, setResult] = useState<{ args: string[]; restart_required: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const numbers = ["port", "max_handles", "image_mib", "header_mib", "builders"] as const;
  function update(key: keyof typeof draft, value: string) { setDraft(v => ({ ...v, [key]: value })); setResult(null); setError(""); }
  async function validate() {
    if (busy) return;
    setBusy(true); setResult(null); setError("");
    try {
      if (numbers.some(k => !/^[0-9]+$/.test(draft[k]) || !Number.isSafeInteger(Number(draft[k])))) throw new Error("请输入有效整数");
      setResult(await api<{ args: string[]; restart_required: boolean }>("/system/config/validate", "POST", { port: Number(draft.port), virtual_config: { max_handles: Number(draft.max_handles), image_mib: Number(draft.image_mib), header_mib: Number(draft.header_mib), builders: Number(draft.builders), naming: draft.naming } }));
    } catch (e) { setError(String(e)); } finally { setBusy(false); }
  }
  return <Card title="启动参数草稿"><p className="text-sm text-muted-foreground">只校验参数并生成启动选项，不保存、不修改运行中配置。保留原管理目录及其他启动选项；正常卸载并停止服务后，由操作者应用这些参数。端口占用需在启动时检查。</p>
    <form className="space-y-3" onSubmit={e => { e.preventDefault(); void validate(); }}>
      <div className="grid gap-2 sm:grid-cols-2">{numbers.map(k => <Field key={k} label={k === "port" ? "草稿端口" : "草稿" + fields[k]}><Input inputMode="numeric" value={draft[k]} disabled={busy} onChange={e => update(k, e.target.value)} /></Field>)}
        <Field label="草稿文件命名"><select className="rounded border border-border p-2" value={draft.naming} disabled={busy} onChange={e => update("naming", e.target.value)}><option value="number-title">编号与标题</option><option value="title-only">仅标题</option></select></Field></div>
      <Button type="submit" disabled={busy}>校验启动参数</Button>
      <Status error={error} loading={busy} />
      {result && <div className="space-y-2"><p role="status">{result.restart_required ? "校验通过；草稿不同于当前运行配置，需人工重启生效。" : "校验通过；草稿与当前运行配置相同。"}</p><Field label="已校验启动选项"><Input readOnly value={result.args.join(" ")} /></Field></div>}
    </form>
  </Card>;
}

export function SystemDiagnostics() {
  const data = useLoad<Diagnostics>("/system/diagnostics");
  const v = data.data;
  return <div className="space-y-4"><Card title="运行配置与脱敏诊断">
    <Status error={data.error} loading={!v} />
    {v && <div className="space-y-3">
      <Values values={v.service} />
      <h3 className="font-medium">实际构建信息</h3><Values values={v.build} />
      {v.database_available && v.database ? <Values values={v.database} /> : <p role="status">数据库诊断暂不可用，不代表管理数据丢失。</p>}
      <p>挂载状态：{v.mount.state}；{v.mount.available ? "活跃操作/句柄 " + v.mount.active : "正在处理挂载操作"}；{v.mount.has_error ? "存在异常，请查看虚拟曲库页" : ""}</p>
      {v.mount.retained_snapshot_resources && <Values values={v.mount.retained_snapshot_resources} />}
      <h3 className="font-medium">当前启动配置（重启生效）</h3>
      <Values values={v.virtual_config} /><Values values={v.limits} />
      <h3 className="font-medium">Go 运行时观察</h3><Values values={v.runtime} />
      <p className="text-sm text-muted-foreground">预算为单快照逻辑资源上限，不是进程 RSS 或生产 SLA。该诊断不输出原件路径、标签、文件名及原始错误正文。启动参数调整后需正常卸载并重启服务。</p>
    </div>}
    <Button variant="outline" onClick={data.reload}>刷新运行诊断</Button>
  </Card>{v && <ConfigEditor port={Number(v.service.port)} config={v.virtual_config} />}<BackupPanel /></div>;
}
