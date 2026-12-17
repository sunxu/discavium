// 最近一次浏览器发起的操作反馈，与服务端已确认成功快照、正式收藏事实分离。
type AttemptState = "failed" | "cancelled" | "ready" | "confirmed" | "unresolved";
type Attempt = {mbid:string; at:string; state:AttemptState};
const labels:Record<AttemptState,string> = {failed:"获取或确认失败，保留旧目录",cancelled:"已取消，目录未变更",ready:"资料已获取，尚未确认",confirmed:"已确认更新",unresolved:"确认结果待核实，必须重试同一请求"};
function key(id:number) {
 const scope=document.documentElement.dataset.recoveryScope;
 return scope&&/^[0-9a-f]{64}$/.test(scope)?"discavium:scope:"+scope+":directory-attempt:"+id:undefined;
}
export function recordDirectoryAttempt(id:number,mbid:string|undefined,state:AttemptState,at:string) {
 const k=key(id);if(!k||!mbid)return;
 try {
  const raw=localStorage.getItem(k),old=raw?JSON.parse(raw) as Attempt:null;
  if(old?.mbid===mbid&&Date.parse(old.at)>Date.parse(at))return;
  localStorage.setItem(k,JSON.stringify({mbid,at,state} satisfies Attempt));
 }catch{/* 反馈不可用不影响已确认的服务端资料。 */}
}
export function DirectoryAttemptStatus({id,mbid}:{id:number;mbid?:string}){
 const k=key(id);if(!k||!mbid)return null;
 let a:Attempt;
 try{const raw=localStorage.getItem(k);if(!raw)return null;a=JSON.parse(raw) as Attempt;}catch{return null;}
 if(!a||typeof a!=="object"||a.mbid!==mbid||!Object.hasOwn(labels,a.state)||!Number.isFinite(Date.parse(a.at)))return null;
 return <p className="text-sm text-muted-foreground">最近尝试（本浏览器）：<time dateTime={a.at}>{new Date(a.at).toLocaleString()}</time> · {labels[a.state]}</p>;
}
