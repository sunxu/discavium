// Display evidence only; never use these values as a new matching or write rule.
export type OrdinaryDurationEvidence={sample_rate?:number;total_samples?:number};
export function sourceDurationMS(v:OrdinaryDurationEvidence|undefined):number|null{
  const n=v?.total_samples,r=v?.sample_rate;
  if(typeof n!=="number"||typeof r!=="number"||!Number.isSafeInteger(n)||!Number.isSafeInteger(r)||n<=0||r<=0||!Number.isSafeInteger(n*1000))return null;
  return Math.round(n*1000/r);
}
export function durationLabel(ms:number|null):string{
  if(ms===null||!Number.isSafeInteger(ms)||ms<0)return "未提供 / 未比对";
  return Math.floor(ms/60000)+":"+String(Math.floor(ms/1000)%60).padStart(2,"0")+"."+String(ms%1000).padStart(3,"0");
}
export type OrdinaryFilter="all"|"pending"|"difference";
export function trackVisible(query:string,filter:OrdinaryFilter,terms:(string|number|null|undefined)[],pending:boolean,difference:boolean):boolean{
  if(filter==="pending"&&!pending||filter==="difference"&&!difference)return false;
  const norm=(s:string)=>s.normalize("NFC").toLowerCase().trim();
  const needle=norm(query);
  // Keep title phrases together; a different disc with the same track number
  // must not be selected by a title search. Search across the displayed fields.
  return !needle||terms.some(v=>v!=null&&norm(String(v)).includes(needle))||norm(terms.filter(v=>v!=null).join(" ")).includes(needle);
}
export function selectVisibleNewFixed<T extends {include:boolean;fixed:boolean;fixedExcluded?:boolean}>(rows:T[],visible:ReadonlySet<number>):T[]{
  return rows.map((v,i)=>visible.has(i)&&v.include&&!v.fixedExcluded?{...v,fixed:true}:v);
}
