import {test} from 'node:test';
import assert from 'node:assert/strict';
import {externalIdentityText} from '../src/release-detail-facts.ts';
test('identity lifecycle presentation distinguishes import, bind, ended, unregistered, conflict and unknown',()=>{
  const expected={imported:'MusicBrainz 导入身份',bound:'MusicBrainz 已绑定',ended:'MusicBrainz 历史绑定已解除',unregistered:'未登记 MusicBrainz 身份',conflict:'外部身份凭据冲突，需核查'};
  for(const [state,label] of Object.entries(expected))assert.equal(externalIdentityText({state,history_count:0}),label);
  assert.equal(externalIdentityText(undefined),'身份待读取');
});
