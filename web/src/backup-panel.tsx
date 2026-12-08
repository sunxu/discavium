import { useRef, useState } from "react";
import { api } from "./api";
import { Field, Status, useLoad } from "./common";
import { Button, Card, Input } from "./ui";

type BackupObservation = { name: string; state: "unverified" | "incomplete" | "unsafe_entry" | "unsafe_directory" };
const inventoryLabels = { unverified: "目录文件齐备，尚未校验", incomplete: "目录未完成", unsafe_entry: "文件类型或访问异常", unsafe_directory: "目录身份异常" };

function BackupInventory() {
  const [after, setAfter] = useState("");
  const result = useLoad<BackupObservation[]>("/system/backups/inventory?after=" + encodeURIComponent(after));
  return <div className="space-y-2"><Status error={result.error} loading={!result.data} /><p className="text-sm">目录观察不代表备份完整、已恢复或独立容灾；正在创建的目录也可能暂时未完成。</p>{result.data?.map(item => <p key={item.name}>{item.name}：{inventoryLabels[item.state]}</p>)}{result.data?.length === 0 && <p>本页无目录观察。</p>}<div className="flex gap-2"><Button variant="outline" onClick={() => { setAfter(""); result.reload(); }}>刷新目录盘点</Button>{result.data?.length === 100 && <Button variant="outline" onClick={() => setAfter(result.data![99].name)}>下一页目录</Button>}</div></div>;
}

type Receipt = { name: string; directory: string; manifest: { format_version: number; schema_version: number; created_at: string; database_bytes: number; database_sha256: string } };

export function BackupPanel() {
  const [showInventory, setShowInventory] = useState(false);
  const [after, setAfter] = useState("");
  const list = useLoad<string[]>("/system/backups?after=" + encodeURIComponent(after));
  const [selected, setSelected] = useState("");
  const [verified, setVerified] = useState<Receipt | null>(null);
  const [created, setCreated] = useState<Receipt | null>(null);
  const [restored, setRestored] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const gate = useRef(false);
  function select(name: string) { setSelected(name); setVerified(null); setRestored(""); setError(""); }
  async function run(action: "create" | "verify" | "restore") {
    if (gate.current) return;
    if (action === "restore" && (!verified || verified.name !== selected)) return;
    if (action === "create" && !window.confirm("确认在当前管理目录生成一致性备份？不会复制原始音频。")) return;
    if (action === "restore" && !window.confirm("确认在当前管理目录的 restores 子目录新建隔离恢复库？不会覆盖或切换当前库。")) return;
    gate.current = true; setBusy(true); setError("");
    try {
      if (action === "create") {
        setCreated(null);
        const v = await api<Receipt>("/system/backups", "POST", {});
        setCreated(v); select(v.name); setAfter(""); list.reload();
      } else if (action === "verify") {
        setVerified(null); setRestored("");
        const v = await api<Receipt>("/system/backups/verify", "POST", { name: selected });
        setVerified(v);
      } else if (verified) {
        setRestored("");
        const v = await api<{ restored_data_dir: string }>("/system/backups/restore", "POST", { name: selected, expected_sha256: verified.manifest.database_sha256 });
        setRestored(v.restored_data_dir); setVerified(null);
      }
    } catch (e) {
      setVerified(null);
      setError(String(e) + "；若响应不确定，先检查实际目录，勿盲目重复操作。");
    } finally { gate.current = false; setBusy(false); }
  }
  return <Card title="一致性备份与隔离恢复">
    <p className="text-sm text-muted-foreground">仅备份管理数据和已管理图片，不复制原件。网页只操作当前管理目录内的 backup-*，恢复新建 restores/restore-*，不覆盖当前库、不启动服务。异盘复制及外部可信备份仍用现有 CLI。</p>
    <div className="flex flex-wrap gap-2"><Button disabled={busy} onClick={() => void run("create")}>创建一致性备份</Button><Button variant="outline" disabled={busy} onClick={() => { setAfter(""); list.reload(); }}>刷新备份列表</Button></div>
    <Status error={error || list.error} loading={busy || !list.data} />
    {created && <Field label="新备份目录"><Input readOnly value={created.directory} /></Field>}
    <p className="text-sm">候选备份（存在完成清单，不代表已验证）：</p>
    {list.data?.length === 0 && <p>本页无备份。</p>}
    <div className="flex flex-wrap gap-2">{list.data?.map(name => <Button key={name} variant={selected === name ? "default" : "outline"} disabled={busy} onClick={() => select(name)}>选择备份 {name}</Button>)}</div>
    {list.data?.length === 100 && <Button variant="outline" disabled={busy} onClick={() => setAfter(list.data![99])}>下一页备份</Button>}
    <Field label="所选备份"><Input readOnly value={selected} /></Field>
    <Button variant="outline" disabled={busy || !selected} onClick={() => void run("verify")}>验证所选备份</Button>
    {verified && <div className="space-y-2"><p role="status">备份完整性验证通过（尚未恢复）。</p><Field label="已验证备份目录"><Input readOnly value={verified.directory} /></Field><p>迁移版本 {verified.manifest.schema_version} · {verified.manifest.created_at} · {verified.manifest.database_bytes} B</p><Field label="已验证备份 SHA-256"><Input readOnly value={verified.manifest.database_sha256} /></Field><Button disabled={busy} onClick={() => void run("restore")}>确认隔离恢复</Button></div>}
    {restored && <div className="space-y-2"><p role="status">隔离恢复完成；当前运行库未切换。启动副本前须使用独立端口及挂载点。</p><Field label="新恢复管理目录"><Input readOnly value={restored} /></Field></div>}
    <p className="text-sm text-muted-foreground">保留策略：不自动删除或覆盖已有备份；异常目录应先人工核查。创建失败仅按原有规则清理本次临时目录。</p>
    <Button variant="outline" disabled={busy} onClick={() => setShowInventory(v => !v)}>{showInventory ? "收起目录盘点" : "查看目录盘点"}</Button>{showInventory && <BackupInventory />}
    <p className="text-sm text-muted-foreground">同盘备份不是异盘容灾。生成后请复制整个备份目录至独立可信存储并重新验证。大型备份超过 Web 五分钟工作预算时，使用 CLI。原件离线、旧挂载状态不明等仍由原恢复规则核查。</p>
  </Card>;
}
