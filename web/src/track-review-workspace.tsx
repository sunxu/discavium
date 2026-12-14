import type { ReactNode } from "react";
import "./track-review-workspace.css";

// Presentation only. Each controller owns its actual evidence, mappings,
// eligibility, ACK and frozen request. Nothing in this component adopts data.
export type TrackReviewRow={
  id:string|number;
  position:ReactNode;
  source:ReactNode;
  target:ReactNode;
  state:ReactNode;
  current?:boolean;
  selected?:boolean;
};

export function TrackReviewWorkspace({label,title="曲目对应",summary,actions,tools,rows,empty="没有符合条件的曲目。",children}:{label:string;title?:string;summary?:ReactNode;actions?:ReactNode;tools?:ReactNode;rows:TrackReviewRow[];empty?:string;children?:ReactNode}){
  return <section aria-label={label} className="tf-track-workspace">
    <h3 className="tf-track-title">{title}</h3>
    <div className="tf-track-toolbar">
      <div className="tf-track-overview">{summary}</div>
      {actions&&<div className="tf-track-actions">{actions}</div>}
    </div>
    {tools&&<div className="tf-track-tools">{tools}</div>}
    <div className="tf-track-scroll" aria-label="曲目对应列表">
      <table className="tf-track-table" role="table">
        <thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">轨位</th><th scope="col" role="columnheader">原始来源</th><th scope="col" role="columnheader">目标曲目</th><th scope="col" role="columnheader">审核状态 / 操作</th></tr></thead>
        <tbody role="rowgroup">{rows.map(r=><tr key={r.id} role="row" data-current={!!r.current} data-selected={!!r.selected}>
          <th scope="row" role="rowheader">{r.position}</th>
          <td role="cell" data-label="原始来源">{r.source}</td>
          <td role="cell" data-label="目标曲目">{r.target}</td>
          <td role="cell" data-label="审核状态 / 操作">{r.state}</td>
        </tr>)}</tbody>
      </table>
      {!rows.length&&<p className="product-review-empty">{empty}</p>}
    </div>
    {children&&<div className="tf-track-footer">{children}</div>}
  </section>;
}
