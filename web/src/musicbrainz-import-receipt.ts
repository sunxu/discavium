/** 外部发行登记与重放共用精确回执边界；不把同名版或其他归组当作原请求。 */
export type MusicBrainzImportRequest = {
  request_key:string; release_mbid:string; evidence_key:string;
  expected_group_id?:number; edition_fields?:string[];
};
type ReceiptIdentity = {
  request_key:string; release:{id:number;group_id:number|null};
  preview:{evidence_key:string;source:{id:string}};
  edition_fields?:string[];
};
export function importReceiptMatches(request:MusicBrainzImportRequest, receipt:ReceiptIdentity):boolean {
  return receipt.request_key===request.request_key &&
    receipt.preview?.evidence_key===request.evidence_key &&
    receipt.preview?.source?.id===request.release_mbid &&
    Number.isSafeInteger(receipt.release?.id) && receipt.release.id>0 &&
    (request.expected_group_id===undefined || receipt.release.group_id===request.expected_group_id) &&
    (request.edition_fields===undefined || JSON.stringify(receipt.edition_fields)===JSON.stringify(request.edition_fields));
}
