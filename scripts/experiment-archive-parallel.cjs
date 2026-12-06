// 一次性同 Runner、同测试二进制配对对照；不改变产品代码或断言。
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const { performance } = require("node:perf_hooks");
const selected = {
  "release_test.go": ["TestReleaseCoreMigration", "TestMetadataMigrationFromV8", "TestMetadataMigrationFromV9", "TestIndependentReleaseCore"],
  "verification_test.go": ["TestVerificationMigrationFromV1"],
  "release_relations_test.go": ["TestReleaseRelations"],
  "metadata_fields_test.go": ["TestMetadataFields"],
  "metadata_effective_test.go": ["TestMetadataRestore"],
  "cover_test.go": ["TestCoverStorage"],
  "musicbrainz_binding_test.go": ["TestReviewedMusicBrainzBinding"],
  "musicbrainz_field_adopt_test.go": ["TestReviewedMusicBrainzFields"],
  "musicbrainz_import_test.go": ["TestReviewedMusicBrainzImport"],
  "musicbrainz_initial_source_test.go": ["TestMusicBrainzInitialScalarProvenance"],
  "metadata_release_batch_test.go": ["TestCrossReleaseMetadataBatch"],
  "local_candidate_finite_test.go": ["TestLocalCandidateFiniteAcceptance"],
};
const names = Object.values(selected).flat();
const common = process.env.CI_COMMON_TESTS.trim().split(/\s+/);
assert.equal(common.length, 15);
assert.ok(names.every(n => !common.includes(n)));
const skip = "^(" + common.join("|") + ")$";
const pkg = "internal/archive";
function run(bin, args, env = process.env) {
  const p = spawnSync(bin, args, { env, encoding: "utf8", maxBuffer: 32 * 1024 * 1024, timeout: 180000 });
  if (p.error || p.status !== 0) {
    console.error(p.stdout, p.stderr);
    throw p.error || Error(bin + " failed: " + p.status);
  }
  return p.stdout;
}
const exe = path.resolve(process.env.RUNNER_TEMP, "archive-parallel-experiment.exe");
for (const [file, tests] of Object.entries(selected)) {
  const name = path.join(pkg, file);
  let source = fs.readFileSync(name, "utf8");
  for (const test of tests) {
    const anchor = "func " + test + "(t *testing.T) {";
    assert.equal(source.split(anchor).length, 2);
    source = source.replace(anchor, anchor + "\n\tstage5OptInParallel(t)");
  }
  fs.writeFileSync(name, source);
}
fs.writeFileSync(path.join(pkg, "stage5_parallel_experiment_test.go"),
  'package archive\n\nimport ("os"; "testing")\n\nfunc stage5OptInParallel(t *testing.T) {\n if os.Getenv("DISCAVIUM_STAGE5_PARALLEL") == "1" { t.Parallel() }\n}\n');
run("gofmt", ["-w", ...Object.keys(selected).map(f => path.join(pkg, f)), path.join(pkg, "stage5_parallel_experiment_test.go")]);
run("go", ["test", "-mod=readonly", "-c", "-o", exe, "./internal/archive"]);
function measure(mode, iteration) {
  const start = performance.now();
  const out = run(exe, ["-test.v", "-test.count=1", "-test.parallel=2", "-test.skip=" + skip, "-test.timeout=2m"], {...process.env, DISCAVIUM_STAGE5_PARALLEL: mode === "parallel" ? "1" : "0"});
  const elapsed = performance.now() - start;
  const result = [...out.matchAll(/^\s*--- (PASS|SKIP): (Test[^\s(]+) \(/gm)].map(m => m[1]+":"+m[2]).sort();
  assert.ok(result.length >= 60, "实际测试覆盖不足");
  for (const n of names) assert.equal(result.filter(x=>x==="PASS:"+n).length, 1);
  const paused = [...out.matchAll(/^=== PAUSE\s+(Test[^\s]+)\s*$/gm)].map(m=>m[1]).sort();
  assert.deepEqual(paused, mode === "parallel" ? names.slice().sort() : []);
  for (const n of common) assert.ok(!result.some(x=>x.endsWith(":"+n)));
  fs.writeFileSync(path.join(process.env.RUNNER_TEMP, "archive-"+iteration+"-"+mode+".log"), out);
  console.log("CI_ARCHIVE_PARALLEL_SAMPLE "+JSON.stringify({iteration,mode,elapsed_ms: Math.round(elapsed), top_pass: result.filter(x=>x.startsWith("PASS:")&&!x.includes("/")).length, top_skip:result.filter(x=>x.startsWith("SKIP:")&&!x.includes("/")).length, parallel_tests:paused.length}));
  return {elapsed,result};
}
const pairs=[];
for(let i=1;i<=3;i++){
  const order=i===2?["parallel","serial"]:["serial","parallel"];
  const values={};
  for(const mode of order) values[mode]=measure(mode,i);
  assert.deepEqual(values.serial.result,values.parallel.result);
  if(i>1) assert.deepEqual(values.serial.result,pairs[0].result);
  const reduction=values.serial.elapsed-values.parallel.elapsed;
  pairs.push({result:values.serial.result,serial:values.serial.elapsed,parallel:values.parallel.elapsed,reduction,pct:100*reduction/values.serial.elapsed});
}
const median=xs=>xs.slice().sort((a,b)=>a-b)[1];
const ms=median(pairs.map(x=>x.reduction)),pct=median(pairs.map(x=>x.pct));
console.log("CI_ARCHIVE_PARALLEL_RESULT "+JSON.stringify({pairs:pairs.map(({result,...x})=>x), median_saved_ms:ms,median_saved_pct:pct,coverage_equal:true,selected:names.length,parallelism:2,decision:ms>=2000&&pct>=10&&pairs.every(x=>x.reduction>0)?"CANDIDATE":"KEEP_SERIAL"}));
