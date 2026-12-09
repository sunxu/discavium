import type { ReactNode } from "react";
import "./product-local-review.css";

// 普通分轨与 CUE 使用同一个版本比较表结构；证据由各自业务适配器提供。
export function LocalEditionGrid({columns,rows,kind="fields"}:{columns:{key:number;header:ReactNode}[];rows:{key:string;label:ReactNode;local:ReactNode;values:ReactNode[]}[];kind?:"fields"|"tracks"}){
  return <div className={"product-local-scroll product-local-"+kind}><table className="product-local-compare"><thead><tr><th scope="col">比较项目</th><th scope="col">本地资料</th>{columns.map(v=><th key={v.key} scope="col">{v.header}</th>)}</tr></thead><tbody>{rows.length?rows.map(r=><tr key={r.key}><th scope="row">{r.label}</th><td>{r.local}</td>{r.values.map((v,i)=><td key={columns[i].key}>{v}</td>)}</tr>):<tr><td colSpan={2+columns.length}>当前展示范围无差异，可切换全部字段。</td></tr>}</tbody></table></div>;
}
