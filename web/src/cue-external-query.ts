// 只从原始 CUE 专辑级字段读取查询提示，不从曲目或其他字段猜测。
export type CUEExternalQuery={title:string;artist:string;catalog:string;barcode:string;offset:number};
export type CUEQueryDraft={scope:string;query:CUEExternalQuery};
export function cueQueryDefaults(fields:{key:string;value:string}[]):CUEExternalQuery{
  const single=(key:string)=>{
    const values=[...new Set(fields.filter(f=>f.key===key).map(f=>f.value.trim().normalize("NFC")))];
    return values.length===1&&values[0].length<=256?values[0]:"";
  };
  return {title:single("TITLE"),artist:single("PERFORMER"),catalog:single("CATALOG"),barcode:single("REM BARCODE"),offset:0};
}
export function resolveCUEQuery(scope:string,fields:{key:string;value:string}[],draft?:CUEQueryDraft):CUEExternalQuery{
  return draft?.scope===scope?draft.query:cueQueryDefaults(fields);
}
