import {test} from 'node:test';
import assert from 'node:assert/strict';
import {reviewedEditionFields,editionSummary,editionReceiptMatches,retainEditionSelection} from '../src/musicbrainz-edition-selection.ts';
const options=[{field:'release_date',value:'2020-02'},{field:'label',value:null},{field:'catalog_number',value:'001A'},{field:'region',value:'JP'},{field:'barcode',value:'001234'},{field:'medium',value:'CD'}];
test('empty selection never defaults to adoption',()=>{assert.deepEqual(reviewedEditionFields(options,[]),[]);assert.ok(editionSummary(options,[]).every(r=>r[1].includes('未采用')));});
test('explicit field selection is canonical and preserves candidate strings',()=>{assert.deepEqual(reviewedEditionFields(options,['barcode','release_date']),['release_date','barcode']);assert.equal(editionSummary(options,['barcode'])[4][1],'001234（采用 · MusicBrainz）');});
test('unknown, unsupported and duplicate fields reject',()=>{for(const selected of [['label'],['unknown'],['barcode','barcode']])assert.throws(()=>reviewedEditionFields(options,selected));});
test('receipt rejects mismatched selection, silently adopted field, changed value or missing evidence',()=>{const r={edition_fields:['barcode'],edition_options:options,release:{release_date:null,label:null,catalog_number:null},edition_details:{region:null,barcode:'001234',medium:null}};assert.equal(editionReceiptMatches(r,['barcode']),true);assert.equal(editionReceiptMatches(r,[]),false);assert.equal(editionReceiptMatches({...r,edition_details:{...r.edition_details,medium:'CD'}},['barcode']),false);assert.equal(editionReceiptMatches({...r,edition_details:{...r.edition_details,barcode:'1234'}},['barcode']),false);assert.equal(editionReceiptMatches({...r,edition_options:[]},['barcode']),false);});

test('edition-level selection survives selecting a medium only while release evidence is identical',()=>{
  const a={id:'release-a',evidence:'same',options},selected=['release_date','catalog_number','region','barcode','medium'];
  assert.deepEqual(retainEditionSelection(a,{...a},selected),selected);
  assert.deepEqual(retainEditionSelection(a,{...a},[]),[]);
  assert.deepEqual(retainEditionSelection(a,{...a},['barcode']),['barcode']);
  assert.deepEqual(retainEditionSelection(a,{...a,id:'other'},selected),[]);
  assert.deepEqual(retainEditionSelection(a,{...a,evidence:'changed'},selected),[]);
  assert.deepEqual(retainEditionSelection(a,{...a,options:options.map(o=>o.field==='medium'?{...o,value:null}:o)},selected),[]);
  assert.deepEqual(retainEditionSelection(a,a,['label']),[]);
});
