import { reviewStorage } from "./recovery-storage";

const prefix="discavium:fixed-source-replacement:";
// 新请求必须让位于同一发行或档案的未决替换。已冻结的旧请求仍可按原文重放。
export function assertReplacementClear(archiveID:number, releaseID?:number) {
  for(const key of reviewStorage.keys()){
    if(!key.startsWith(prefix))continue;
    const target=Number(key.slice(prefix.length));
    const raw=reviewStorage.getItem(key);
    if(raw===null)continue;
    const plan=JSON.parse(raw);
    const source=plan?.request?.archive_id;
    const actual=plan?.kind==="cue"?plan?.request?.replacement?.review?.expected_release_id:plan?.request?.replacement?.match?.release_id;
    if(!Number.isSafeInteger(target)||target<=0||!Number.isSafeInteger(source)||source<=0||actual!==target)throw Error("存在无法核实的冻结替换请求，请先恢复原请求。");
    if(target===releaseID||source===archiveID)throw Error("存在未决固定音源替换，请先在发行详情恢复原请求。");
  }
}
