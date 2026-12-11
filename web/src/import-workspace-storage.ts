// 只压缩未提交工作区的 JSON 字符串词元，不改变证据、选择、身份或请求。
// 重复标签、字段名与目录路径只保存一次；冻结批次仍使用原独立恢复合同。
const tokenPattern=/"(?:\\.|[^"\\])*"/g;
const packedPattern=/"(?:\\.|[^"\\])*"|~(\d+)~/g;
const maxRaw=16*1024*1024;
const maxStored=2*1024*1024;
const utf8=(v:string)=>new TextEncoder().encode(v).length;

export function packImportWorkspace(value:unknown):string{
  const raw=JSON.stringify(value);
  if(utf8(raw)>maxRaw)throw Error("工作区超过原始草稿预算");
  if(utf8(raw)<=maxStored)return raw;
  const counts=new Map<string,number>();
  for(const match of raw.matchAll(tokenPattern))counts.set(match[0],(counts.get(match[0])??0)+1);
  const tokens=[...counts].filter(([s,n])=>n>1&&s.length>8).sort((a,b)=>(b[0].length-6)*(b[1]-1)-(a[0].length-6)*(a[1]-1)).map(v=>v[0]);
  const ids=new Map(tokens.map((s,i)=>[s,i]));
  const data=raw.replace(tokenPattern,s=>ids.has(s)?"~"+ids.get(s)+"~":s);
  const packed=JSON.stringify({format:"discavium-workspace-v1",tokens,data});
  if(utf8(packed)>maxStored)throw Error("压缩工作区仍超过保存预算");
  return packed;
}

export function unpackImportWorkspace(stored:string):unknown{
  if(utf8(stored)>maxStored)throw Error("工作区恢复数据超限");
  const value=JSON.parse(stored);
  if(value?.format!=="discavium-workspace-v1")return value;
  const {tokens,data}=value;
  if(!Array.isArray(tokens)||typeof data!=="string"||tokens.some(t=>typeof t!=="string"||!/^"(?:\\.|[^"\\])*"$/.test(t)))throw Error("工作区压缩格式无效");
  let bytes=0;
  const raw=data.replace(packedPattern,(match,index)=>{
    const replacement=index===undefined?match:tokens[Number(index)];
    if(typeof replacement!=="string")throw Error("工作区词元引用无效");
    bytes+=replacement.length;
    if(bytes>maxRaw)throw Error("工作区恢复数据超限");
    return replacement;
  });
  if(utf8(raw)>maxRaw)throw Error("工作区恢复数据超限");
  return JSON.parse(raw);
}
