import type {ReactNode} from "react";
import "./product-import.css";

const steps=["选择范围","集中审核","确认导入","查看结果"] as const;

// 与冻结原型一致的任务阶段：显示当前位置，而不是可以随意跳转的导航。
export function ImportStages({current}:{current:0|1|2|3}){
  return <ol className="product-import-stages" aria-label="导入步骤">{steps.map((label,i)=><li key={label} aria-current={current===i?"step":undefined}>{i+1}. {label}</li>)}</ol>;
}

// 数值直接来自当前任务状态；不可知的数值由调用方传入 null。
export function ImportStatistics({items,label,columns=3}:{items:ReadonlyArray<readonly [string,number|null]>;label:string;columns?:3|4}){
  return <div className={"product-import-stats"+(columns===4?" product-import-stats-four":"")} aria-label={label}>
    {items.map(([name,value])=><div key={name} className="product-import-stat"><strong>{value===null?"未知":value}</strong><span>{name}</span></div>)}
  </div>;
}

// 只服务导入任务的产品页面区域；不改变其他一级页面内部组件。
export function ImportPanel({title,children}:{title:string;children:ReactNode}){
  return <section className="product-import-panel"><h2>{title}</h2>{children}</section>;
}
