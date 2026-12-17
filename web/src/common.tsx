import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { api } from "./api";
import { Button } from "./ui";

export function useLoad<T>(path: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let active = true;
    setData(undefined);
    setError("");
    api<T>(path).then(value => { if (active) setData(value); }).catch(e => { if (active) setError(String(e)); });
    return () => { active = false; };
  }, [path, revision]);
  return { data, error, reload: () => setRevision(v => v + 1) };
}
export function Status({ error, loading }: { error: string; loading: boolean }) {
  return error ? <p role="alert" className="rounded-md bg-red-50 p-3 text-sm text-red-800">{error}</p> : loading ? <p className="text-muted-foreground">正在读取…</p> : null;
}
export function TechnicalEvidence({children}: {children:ReactNode}) {
  return <details className="text-sm"><summary className="cursor-pointer">技术标识</summary><div className="break-all select-text">{children}</div></details>;
}

// 仅需要固定列宽的浏览表显式启用；其他既有表格行为不变。
export type TableLayout = { label: string; minWidth: number; columns: number[] };
export function Table({ headers, rows, scrollClassName = "overflow-x-auto", layout }: { headers: string[]; rows: ReactNode[][]; scrollClassName?: string; layout?: TableLayout }) {
  return <div className={scrollClassName + (layout ? " min-w-0 max-w-full focus-visible:outline-2 focus-visible:outline-offset-[-2px]" : "")} role={layout?"region":undefined} aria-label={layout?.label} tabIndex={layout?0:undefined}><table className="w-full text-left text-sm" style={layout?{minWidth:layout.minWidth,tableLayout:"fixed"}:undefined}>{layout&&<colgroup>{layout.columns.map((width,i)=><col key={i} style={{width:width+"%"}}/>)}</colgroup>}<thead><tr className="border-b border-border text-muted-foreground">{headers.map((h, i) => <th key={i} className="px-2 py-2 font-medium">{h}</th>)}</tr></thead><tbody>{rows.map((row, i) => <tr className="border-b border-border last:border-0" key={i}>{row.map((cell, j) => <td key={j} className={layout?"px-2 py-2 align-top [overflow-wrap:anywhere]":"px-2 py-2 break-all"}>{cell}</td>)}</tr>)}</tbody></table>{rows.length === 0 && <p className="py-3 text-muted-foreground">暂无记录</p>}</div>;
}
export function Paged<T>({ path, id, headers, cells, refreshKey = 0, emptyMessage, emptyContent, objectRow, layout, onLoaded, compactPagination=false }: { compactPagination?:boolean; onLoaded?:()=>void;path: string; id: (v: T) => number; headers?: string[]; cells?: (v: T) => ReactNode[]; refreshKey?: number; emptyMessage?: string; emptyContent?: ReactNode; objectRow?: (v: T) => ReactNode; layout?: TableLayout }) {
  const [history, setHistory] = useState([0]);
  const after = history[history.length - 1];
  const result = useLoad<T[]>(path + (path.includes("?") ? "&" : "?") + "limit=50&after=" + after);
  useEffect(()=>{ if(refreshKey) result.reload(); }, [refreshKey]);
  useEffect(()=>{if(result.data)onLoaded?.();},[result.data]);
  const showEmptyGuide=!!emptyContent&&!result.error&&result.data?.length===0&&history.length===1;
  return <><Status error={result.error} loading={!result.data} />{result.data && (showEmptyGuide?emptyContent:emptyMessage && result.data.length===0 ? <p role="status" className="py-6 text-center text-sm text-muted-foreground">{emptyMessage}</p> : objectRow ? <ul aria-label="发行版列表" className="divide-y divide-border">{result.data.map(v=><li key={id(v)} className="py-3">{objectRow(v)}</li>)}</ul> : <Table headers={headers ?? []} rows={result.data.map(v=>cells?.(v) ?? [])} layout={layout} />)}{!showEmptyGuide&&<div className="mt-3 flex gap-2">{(!compactPagination||history.length>1||(result.data?.length??0)>=50)&&<><Button type="button" variant="outline" disabled={history.length === 1 || !result.data} onClick={() => setHistory(v => v.slice(0, -1))}>上一页</Button><Button type="button" variant="outline" disabled={!result.data || result.data.length < 50} onClick={() => { const list = result.data; if (list?.length) setHistory(v => [...v, id(list[list.length - 1])]); }}>下一页</Button></>}<Button type="button" variant="outline" onClick={result.reload}>刷新</Button></div>}</>;
}
export function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="block space-y-1 text-sm font-medium"><span>{label}</span>{children}</label>;
}
export function useMutation(done: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function run(action: () => Promise<unknown>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await action();
      done();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, run };
}

export function positiveID(raw: string): number {
  const n = Number(raw);
  if (!/^[0-9]+$/.test(raw.trim()) || !Number.isSafeInteger(n) || n <= 0) throw new Error("请输入有效正整数 ID 或编号");
  return n;
}
export function optionalNumber(raw: string): number | null {
  return raw.trim() ? positiveID(raw) : null;
}
export function optionalText(raw: string): string | null {
  return raw.trim() ? raw : null;
}

const coverageLabels: Record<string, string> = { unknown: "未确认", partial: "部分归属", whole: "整版全部归属" };
const tagFieldLabels: Record<string, string> = { missing: "缺失", blank: "空值", single: "单值", multiple: "多值" };
export function coverageLabel(value: string): string { return coverageLabels[value] ?? "未知状态（" + value + "）"; }
export function tagFieldLabel(value: string): string { return tagFieldLabels[value] ?? "未知状态（" + value + "）"; }
