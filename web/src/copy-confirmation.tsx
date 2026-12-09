import { reviewStorage } from "./recovery-storage";
import { useRef, useState } from "react";
import { api, APIError } from "./api";
import { Button, Input } from "./ui";
import { Field, Paged, Status, Table } from "./common";

type CopyObservation = { id: number; location_id: number; version_id: number; binding_id: number; original_file_id: number; storage_id: number; scan_id: number; current_registration: boolean; digest: string; byte_length: number; observed_at: string; outcome: string };
export type CopyComparison = { left: CopyObservation; right: CopyObservation; bytes: string; identity_observation: string; device_observation: string; independent_fault_domain: string; current_health: string; confirmable: boolean; domain_declaration_allowed: boolean; token: string };
type Request = { request_key: string; left_id: number; right_id: number; token: string; confirmed: boolean; domain_note: string };
type Receipt = { id: number; request_key: string; preview: CopyComparison; domain_note: string; confirmed_at: string; ended_at: string | null };
type Detail = { confirmation: Receipt; state: string };
export const copyRequestKey = "discavium:copy-confirmation";
const endpoint = "/copy-confirmations";
function readPending(): Request | null {
  try {
    const v = JSON.parse(reviewStorage.getItem(copyRequestKey) ?? "null") as Request | null;
    return v?.confirmed === true && typeof v.request_key === "string" && typeof v.token === "string" && Number.isSafeInteger(v.left_id) && Number.isSafeInteger(v.right_id) && typeof v.domain_note === "string" ? v : null;
  } catch { return null; }
}
function Evidence({ value }: { value: Receipt }) {
  return <div className="space-y-2"><p>确认时刻：{value.confirmed_at}；{value.ended_at ? "已撤销于 " + value.ended_at : "尚未人工撤销"}。不代表当前健康。</p>
    <Table headers={["登记位置", "固定版本", "校验 ID", "SHA-256", "读取时间"]} rows={[value.preview.left,value.preview.right].map(v=>[v.location_id,v.version_id,v.id,v.digest,v.observed_at])}/>
    <p>独立故障域：{value.domain_note ? "人工声明（未独立技术验证）：" + value.domain_note : "未知，未声明"}。当前字节健康：未验证。</p>
  </div>;
}
export function CopyConfirmationPanel({ comparison }: { comparison: CopyComparison | null }) {
  const [pending,setPending] = useState<Request | null>(readPending);
  const [ackToken,setAckToken] = useState("");
  const [note,setNote] = useState({ token:"",text:"" });
  const [receipt,setReceipt] = useState<Receipt>();
  const [detail,setDetail] = useState<Detail>();
  const [showHistory,setShowHistory] = useState(false);
  const [revision,setRevision] = useState(0);
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState("");
  const gate = useRef(false);
  async function perform(task:()=>Promise<void>) {
    if(gate.current) return;
    gate.current=true;setBusy(true);setError("");
    try { await task(); } catch(e) {setError(String(e));}
    finally {gate.current=false;setBusy(false);}
  }
  function send(input:Request) {
    void perform(async()=>{
      reviewStorage.setItem(copyRequestKey,JSON.stringify(input));setPending(input);
      try {
        const v=await api<Receipt>(endpoint,"POST",input);
        if(v.id<=0||v.request_key!==input.request_key||v.preview.left.id!==input.left_id||v.preview.right.id!==input.right_id||v.preview.token!==input.token||v.domain_note!==input.domain_note) throw new Error("副本确认凭据不匹配，保留原请求");
        reviewStorage.removeItem(copyRequestKey);setPending(null);setReceipt(v);setDetail(undefined);setAckToken("");setNote({token:"",text:""});setShowHistory(true);setRevision(n=>n+1);
      } catch(e) {
        if(e instanceof APIError&&[400,403,404,409,413,415].includes(e.status)) {
          reviewStorage.removeItem(copyRequestKey);setPending(null);setAckToken("");setNote({token:"",text:""});
        }
        throw e;
      }
    });
  }
  function confirm() {
    if(!comparison?.confirmable||pending||busy||ackToken!==comparison.token) return;
    const domain_note=comparison.domain_declaration_allowed&&note.token===comparison.token?note.text.trim():"";
    if(!window.confirm("确认保存这两份不同文件的固定历史字节证据？不合并档案，不证明当前健康。"+(domain_note?"独立故障域仅为你的人工声明。":""))) return;
    send({request_key:crypto.randomUUID(),left_id:comparison.left.id,right_id:comparison.right.id,token:comparison.token,confirmed:true,domain_note});
  }
  function inspect(id:number) {
    void perform(async()=>{
      setDetail(undefined);
      const v=await api<Detail>(endpoint+"/"+id);
      if(v.confirmation.id!==id) throw new Error("副本确认对象不匹配");
      setDetail(v);
    });
  }
  function end(id:number) {
    if(busy||!window.confirm("确认撤销此副本证据关系？保留全部历史，不删除文件或校验记录。"))return;
    void perform(async()=>{
      await api(endpoint+"/"+id,"DELETE");
      setReceipt(undefined);setDetail(await api<Detail>(endpoint+"/"+id));setRevision(n=>n+1);
    });
  }
  return <div className="space-y-2 border-t border-border pt-3">
    <h3 className="font-medium">副本人工确认</h3>
    <p className="text-sm text-muted-foreground">仅保存字节等价且当前登记仍匹配的不同文件证据。不同观察设备不证明独立故障域；同设备或别名禁止声明独立。任何确认均不自动切换来源或增加收藏。</p>
    <Status error={error} loading={busy}/>
    {pending ? <><p>存在待恢复的副本确认请求；仅重试原固定请求。</p><Button disabled={busy} onClick={()=>send(pending)}>重试同一副本确认请求</Button></> : comparison && <>{comparison.confirmable ? <>
      <Field label="我已审核这两份固定校验记录并明确确认字节副本证据"><input type="checkbox" checked={ackToken===comparison.token} disabled={busy} onChange={e=>setAckToken(e.target.checked?comparison.token:"")}/></Field>
      {comparison.domain_declaration_allowed ? <Field label="人工确认独立故障域的实际依据（可留空，未验证）"><Input value={note.token===comparison.token?note.text:""} maxLength={1024} disabled={busy} onChange={e=>setNote({token:comparison.token,text:e.target.value})}/></Field> : <p>同设备观察：不能声明独立故障域。</p>}
      <Button disabled={busy||ackToken!==comparison.token} onClick={confirm}>确认副本证据</Button>
    </> : <p>当前对照不具备确认资格：字节不同、身份可能相同或登记证据已失效。</p>}</>}
    {receipt&&<><p role="status">已收到副本确认历史凭据 #{receipt.id}</p><Evidence value={receipt}/></>}
    <Button variant="outline" disabled={busy} onClick={()=>setShowHistory(v=>!v)}>{showHistory?"收起副本确认历史":"查看副本确认历史"}</Button>
    {showHistory&&<Paged<Receipt> key={revision} path={endpoint} id={v=>v.id} headers={["确认时间","登记位置","人工声明","撤销时间","操作"]} cells={v=>[v.confirmed_at,v.preview.left.location_id+" / "+v.preview.right.location_id,v.domain_note?"有人工依据":"未声明",v.ended_at??"—",<Button variant="outline" disabled={busy} onClick={()=>inspect(v.id)}>核查副本确认 #{v.id}</Button>]}/>}
    {detail&&<><p role="status">登记核查：{detail.state==="ended"?"已撤销":detail.state==="registration_matches"?"登记仍匹配（不代表当前健康）":"已失效或未知，需重新核查"}</p><Evidence value={detail.confirmation}/>
      {detail.confirmation.ended_at===null&&<Button variant="outline" disabled={busy} onClick={()=>end(detail.confirmation.id)}>撤销副本确认 #{detail.confirmation.id}</Button>}
    </>}
  </div>;
}
