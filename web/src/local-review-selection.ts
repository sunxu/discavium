// Only extend an explicitly invoked reliable group. Neither prior choices nor
// explicit exclusions are replaced; an occupied target is never selected twice.
export type LocalReliableCandidate={sourceID:number;targetID:number};
export function remainingLocalSuggestions(reliable:LocalReliableCandidate[],choices:Record<number,number>):LocalReliableCandidate[]{
  const used=new Set(Object.values(choices).filter(n=>n>0));
  return reliable.filter(v=>v.sourceID>0&&v.targetID>0&&!Object.hasOwn(choices,v.sourceID)&&!used.has(v.targetID)&&reliable.filter(x=>x.sourceID===v.sourceID).length===1&&reliable.filter(x=>x.targetID===v.targetID).length===1);
}
export function selectRemainingLocalSuggestions(reliable:LocalReliableCandidate[],choices:Record<number,number>):Record<number,number>{
  return {...choices,...Object.fromEntries(remainingLocalSuggestions(reliable,choices).map(v=>[v.sourceID,v.targetID]))};
}
