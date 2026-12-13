// 服务端返回的候选值是唯一可采用值；不从显示文本或原始证据自行推断。
export type EditionOption={field:string;value:string|null};
export const editionFieldLabels:Record<string,string>={release_date:"日期",label:"厂牌",catalog_number:"目录号",region:"地区",barcode:"条码",medium:"介质"};
export function reviewedEditionFields(options:EditionOption[],selected:string[]):string[]{
  if(new Set(selected).size!==selected.length||selected.some(f=>!Object.hasOwn(editionFieldLabels,f)||options.filter(o=>o.field===f&&typeof o.value==="string"&&o.value.trim()).length!==1))throw Error("原发行资料选择已失效，请重新审核");
  return options.filter(o=>selected.includes(o.field)).map(o=>o.field);
}
export function editionSummary(options:EditionOption[],selected:string[]):[string,string][]{
  return options.map(o=>[editionFieldLabels[o.field]??o.field,selected.includes(o.field)&&o.value!=null?o.value+"（采用 · MusicBrainz）":o.value==null?"未知或不可单值表达 · 未采用":"未采用（候选："+o.value+"）"]);
}
export function editionReceiptMatches(receipt:{edition_fields?:string[];release:Record<string,unknown>;edition_details?:Record<string,unknown>;edition_options?:EditionOption[]},selected:string[]):boolean{
  if(!Array.isArray(receipt.edition_fields)||JSON.stringify(receipt.edition_fields)!==JSON.stringify(selected)||!receipt.edition_details||!Array.isArray(receipt.edition_options))return false;
  const options=receipt.edition_options;
  if(options.length!==Object.keys(editionFieldLabels).length)return false;
  try{reviewedEditionFields(options,selected);}catch{return false;}
  return Object.keys(editionFieldLabels).every(field=>{
    const value=(field==="region"||field==="barcode"||field==="medium")?receipt.edition_details![field]:receipt.release[field];
    const candidates=options.filter(o=>o.field===field);
    return candidates.length===1&&(selected.includes(field)?value===candidates[0].value&&typeof value==="string"&&!!value.trim():value===null);
  });
}

// 这六个选项均为发行级（介质也是所有 media 的唯一共同格式），目标碟不是采用范围。
// 发行或完整资料证据变化时不自动恢复任何采用。
export function retainEditionSelection(prior:{id:string;evidence:string;options:EditionOption[]}|undefined,next:{id:string;evidence:string;options:EditionOption[]},selected:string[]):string[]{
  if(!prior||!prior.evidence||prior.id!==next.id||prior.evidence!==next.evidence||JSON.stringify(prior.options)!==JSON.stringify(next.options))return [];
  try{return reviewedEditionFields(next.options,selected);}catch{return [];}
}
