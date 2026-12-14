import {test} from "node:test";
import assert from "node:assert/strict";
import {importCoverReceiptMatches,sameCoverSelection} from "../src/import-cover-selection.ts";
import {validImportCoverSelection,createReviewRows,acceptEvidence,approveChoice,freezeSelection,changeMembers,reviewCoverScope,chooseReviewCover,reconcileReviewCover} from "../src/import-review-state.ts";
const digest="a".repeat(64),source={location_id:1,original_file_id:2,version_id:3},member={...source,archive_member_id:4};
const file={...source,relative_path:"cover.png",storage_id:1,size:100,format:"png",parse_state:"not_applicable",observation_state:"observed_unverified"};
const selection={kind:"directory",source,expected_sha256:digest};
const image={id:5,sha256:digest,mime:"image/png",width:4,height:3,byte_length:100};
const change={id:6,mode:"selected",image,source_kind:"directory",source:{location_id:1,archive_member_id:4,content_version_id:3,track_id:null,picture_index:null},restored_from_id:null,changed_at:"now"};
const receipt={owner_kind:"release",owner_id:7,inherited:false,current:change,effective:change};
test("cover selection binds all three source IDs and exact image digest",()=>{
 assert.equal(validImportCoverSelection(selection,[file]),true);
 for(const k of ["location_id","original_file_id","version_id"])assert.equal(validImportCoverSelection({...selection,source:{...source,[k]:99}},[file]),false);
 assert.equal(validImportCoverSelection({...selection,expected_sha256:""},[file]),false);
 assert.equal(validImportCoverSelection({...selection,picture_index:0},[file]),false);
 assert.equal(validImportCoverSelection({...selection,kind:"embedded",picture_index:0},[file]),true);
 assert.equal(validImportCoverSelection({...selection,kind:"embedded",picture_index:-1},[file]),false);
});
test("cover receipt binds release, member, image and source",()=>{
 assert.equal(importCoverReceiptMatches(selection,receipt,[member],7),true);
 assert.equal(importCoverReceiptMatches(selection,receipt,[member],8),false);
 assert.equal(importCoverReceiptMatches(selection,receipt,[{...member,archive_member_id:99}],7),false);
 assert.equal(importCoverReceiptMatches(selection,{...receipt,current:{...change,image:{...image,sha256:"b".repeat(64)}}},[member],7),false);
 assert.equal(importCoverReceiptMatches(selection,{...receipt,effective:{...change,id:9}},[member],7),false);
 assert.equal(importCoverReceiptMatches(selection,undefined,[member],7),false);
 assert.equal(importCoverReceiptMatches(undefined,receipt,[member],7),false);
 assert.equal(importCoverReceiptMatches(undefined,undefined,[member],7),true);
});
test("same bytes from another source are not the same adopted evidence",()=>{
 assert.equal(sameCoverSelection(selection,structuredClone(selection)),true);
 assert.equal(sameCoverSelection(selection,{...selection,source:{...source,version_id:8}}),false);
});
test("freeze preserves explicit cover; member edit revokes cover selection",()=>{
 let [row]=createReviewRows([{name:"Album",storage_id:1,directory:".",members:[file],reasons:[]}]);
 row=acceptEvidence(row,row.revision,[{file,fields:null,disc:{raw:{values:[],state:"missing"},number:null,total:null},track:{raw:{values:[],state:"missing"},number:null,total:null},duplicate_position:false,tag_state:"not_applicable"}]);
 row=approveChoice(row,{local_match:{release_id:7,review_key:"r",coverage:"unknown",mappings:[]},cover:selection},"Album");
 row={...row,selected:true};
 assert.deepEqual(freezeSelection([row])[0].payload.cover,selection);
 assert.throws(()=>freezeSelection([{...row,choice:{...row.choice,cover:{...selection,source:{...source,version_id:9}}}}]),/封面来源已失效/);
 assert.equal(changeMembers(row,[{...file,original_file_id:9}]).choice,undefined);
});

test("pre-review cover is frozen only for the exact reviewed target and members",()=>{
 let [row]=createReviewRows([{name:"Album",storage_id:1,directory:".",members:[file],reasons:[]}]);
 row=acceptEvidence(row,row.revision,[{file,fields:null,disc:{raw:{values:[],state:"missing"},number:null,total:null},track:{raw:{values:[],state:"missing"},number:null,total:null},duplicate_position:false,tag_state:"not_applicable"}]);
 const match={release_id:7,review_key:"r",coverage:"unknown",mappings:[]};
 row={...row,editLocal:match};
 const scope=reviewCoverScope(row);
 row=chooseReviewCover(row,scope,selection);
 assert.equal(row.choice,undefined);
 assert.deepEqual(approveChoice(row,{local_match:match},"Album").choice.cover,selection);
 assert.equal(approveChoice(row,{local_match:{...match,release_id:8}},"Album").choice.cover,undefined);
 assert.equal(approveChoice(row,{local_match:{...match,review_key:"changed"}},"Album").choice.cover,undefined);
 const changed=reconcileReviewCover({...row,editLocal:{...match,release_id:8}});
 assert.equal(changed.coverDraft,undefined);
 assert.equal(chooseReviewCover(changed,scope,selection),changed);
 assert.equal(reconcileReviewCover({...changed,editLocal:match}).coverDraft,undefined);
 assert.equal(changeMembers(row,[{...file,original_file_id:9}]).coverDraft,undefined);
});
