import test from 'node:test';
import assert from 'node:assert/strict';
import {remainingLocalSuggestions,selectRemainingLocalSuggestions} from '../src/local-review-selection.ts';
const candidates=[{sourceID:1,targetID:11},{sourceID:2,targetID:12},{sourceID:3,targetID:13},{sourceID:4,targetID:14}];
test('batch extends reliable group without replacing manual selections or explicit exclusions',()=>{
 const prior={1:12,3:0};
 assert.deepEqual(remainingLocalSuggestions(candidates,prior),[{sourceID:4,targetID:14}]);
 assert.deepEqual(selectRemainingLocalSuggestions(candidates,prior),{1:12,3:0,4:14});
 assert.deepEqual(prior,{1:12,3:0});
});
test('duplicate source or target is never eligible for batch',()=>{
 const ambiguous=[...candidates,{sourceID:1,targetID:15},{sourceID:5,targetID:12}];
 assert.deepEqual(selectRemainingLocalSuggestions(ambiguous,{}),{3:13,4:14});
});
test('empty or previously cancelled group is not automatically selected back',()=>{
 assert.deepEqual(selectRemainingLocalSuggestions(candidates,{1:0,2:0,3:0,4:0}),{1:0,2:0,3:0,4:0});
 assert.deepEqual(selectRemainingLocalSuggestions([],{}),{});
});
