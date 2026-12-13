import { Button } from "./ui";
import { editionFieldLabels, reviewedEditionFields } from "./musicbrainz-edition-selection";
import type { EditionOption } from "./musicbrainz-edition-selection";

export function EditionSelectionPanel({title,options,selected,local,disabled,onChange}:{title:string;options:EditionOption[];selected:string[];local?:Record<string,string|undefined|null>;disabled:boolean;onChange:(v:string[])=>void}){
  const available=options.filter(v=>v.value!=null&&Object.hasOwn(editionFieldLabels,v.field)).map(v=>v.field);
  function choose(fields:string[]){onChange(reviewedEditionFields(options,fields));}
  return <fieldset disabled={disabled} className="space-y-2" aria-label="发行资料采用">
    <legend className="font-medium">发行资料采用</legend>
    <p className="text-sm">发行名称：{title}（所选外部发行身份）。可选资料默认不采用；本地原始值始终保留在来源证据中。</p>
    <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={!available.length} onClick={()=>choose(available)}>采用全部可表达资料</Button><Button type="button" variant="outline" disabled={!selected.length} onClick={()=>choose([])}>不采用可选资料</Button></div>
    <div className="grid gap-2 sm:grid-cols-2">{options.map(o=><label key={o.field} className="flex items-start gap-2 rounded border border-border p-2"><input type="checkbox" aria-label={"采用"+editionFieldLabels[o.field]} checked={selected.includes(o.field)} disabled={o.value==null} onChange={e=>choose(e.target.checked?[...selected,o.field]:selected.filter(f=>f!==o.field))}/><span className="min-w-0 break-words"><strong>{editionFieldLabels[o.field]}</strong><br/>本地原值：{local?.[o.field]||"未知 / 未确认"}<br/>MusicBrainz：{o.value??"未知或不可单值表达"}<br/>{selected.includes(o.field)?"采用":"未采用"}</span></label>)}</div>
  </fieldset>;
}
