import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
import {readGitEvidence, validateRepository} from './check-sot.mjs';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const sourceRoot = path.resolve(scriptDir, '..');
const historicalRoadmap = `${fs.readFileSync(path.join(sourceRoot, 'docs', 'roadmap.md'), 'utf8')}
Historical allocations: E0-T1..T3, E2-T4..T5, E5-T4, E6-T4, E7-T4..T7,
E9-T4, E10-T1..T5, and E11-T1..T3.`;
const baselineRegistry = JSON.parse(fs.readFileSync(path.join(sourceRoot, 'docs', 'task-identities.json'), 'utf8'));

// Lifecycle-negative fixtures must isolate their selected task even while a
// real task is active. Positive fixtures still validate the repository as-is.
function clearActiveTask(text) {
  return text
    .replace(/^(\| E\d+-T\d+ \| [^|]+ \|) (?:In Progress|In Review) \|/gm, '$1 Planned |')
    .replace(/^\| Active Task \|[^\n]+$/m, '| Active Task | None |');
}

function fixture() {
  const root = fs.mkdtempSync('/tmp/gul-sot-');
  fs.cpSync(path.join(sourceRoot, 'docs'), path.join(root, 'docs'), {recursive: true});
  fs.copyFileSync(path.join(sourceRoot, 'TESTING.md'), path.join(root, 'TESTING.md'));
  const evidenceDir = path.join('evidence', 'aquarium');
  if (fs.existsSync(path.join(sourceRoot, evidenceDir))) {
    fs.cpSync(path.join(sourceRoot, evidenceDir), path.join(root, evidenceDir), {recursive: true});
  }
  return root;
}

function write(root, relativePath, transform) {
  const target = path.join(root, relativePath);
  fs.writeFileSync(target, transform(fs.readFileSync(target, 'utf8')));
}

// A negative fixture must not depend on the lifecycle the checkout happens
// to have. Fixtures that build their own starting state use writeChanged,
// which fails when the mutation is a no-op.
function writeChanged(root, relativePath, transform) {
  const target = path.join(root, relativePath);
  const before = fs.readFileSync(target, 'utf8');
  const after = transform(before);
  assert.notEqual(after, before, `${relativePath}: fixture mutation did not apply`);
  fs.writeFileSync(target, after);
}

// Rewrites one Epic summary row whatever status and dossier it has now.
function epicSummary(epic, state, dossier) {
  return text => text.replace(
    new RegExp(`^(\\| ${epic} \\|)[^|]+(\\|[^|]+\\|)[^\\n]+$`, 'm'),
    `$1 ${state} $2 ${dossier} |`,
  );
}

function run(root, baseline = baselineRegistry) {
  return validateRepository(root, {
    gitEvidence: {mode: 'git', baselineRegistry: baseline, historicalRoadmaps: [historicalRoadmap]},
  });
}

let negativeCases = 0;

function expectFailure(name, mutate, pattern, baseline = baselineRegistry) {
  const root = fixture();
  try {
    mutate(root);
    const result = run(root, baseline);
    assert(result.errors.some(error => pattern.test(error)), `${name}: expected ${pattern}, got:\n${result.errors.join('\n')}`);
    negativeCases += 1;
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

{
  const root = fixture();
  try {
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

{
  const root = fixture();
  try {
    const result = validateRepository(root);
    assert.deepEqual(result.errors, []);
    assert.equal(result.warnings.length, 1);
    assert.match(result.warnings[0], /historical Task ID nondeletion was not verified/);
    assert.match(result.summary, /historical nondeletion unverified/);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

function gitValidationFixture(runGit) {
  const root = fixture();
  fs.mkdirSync(path.join(root, '.git'));
  try {
    return validateRepository(root, {gitRunner: runGit});
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

{
  const result = gitValidationFixture(args => {
    if (args[0] === 'ls-tree') return '';
    if (args[0] === 'rev-list') return 'roadmap-revision\n';
    if (args[0] === 'show') return historicalRoadmap;
    throw new Error(`Unexpected Git command: ${args.join(' ')}`);
  });
  assert.deepEqual(result.errors, []);
  assert.match(result.summary, /committed identity history verified/);
}

{
  const result = gitValidationFixture(args => {
    if (args[0] === 'ls-tree') return '100644 blob deadbeef\tdocs/task-identities.json\n';
    if (args[0] === 'show' && args[1] === 'HEAD:docs/task-identities.json') return '{malformed';
    if (args[0] === 'rev-list') return 'roadmap-revision\n';
    if (args[0] === 'show') return historicalRoadmap;
    throw new Error(`Unexpected Git command: ${args.join(' ')}`);
  });
  assert(result.errors.some(error => /malformed JSON/.test(error)));
}

{
  const result = gitValidationFixture(args => {
    if (args[0] === 'ls-tree') return '100644 blob deadbeef\tdocs/task-identities.json\n';
    if (args[0] === 'show' && args[1] === 'HEAD:docs/task-identities.json') throw new Error('unreadable');
    if (args[0] === 'rev-list') return 'roadmap-revision\n';
    if (args[0] === 'show') return historicalRoadmap;
    throw new Error(`Unexpected Git command: ${args.join(' ')}`);
  });
  assert(result.errors.includes('Cannot read the existing committed Task identity registry through Git'));
}

{
  const result = gitValidationFixture(args => {
    if (args[0] === 'ls-tree') return '';
    if (args[0] === 'rev-list') throw new Error('history unavailable');
    throw new Error(`Unexpected Git command: ${args.join(' ')}`);
  });
  assert(result.errors.includes('Cannot read committed roadmap history through Git'));
}

{
  const result = gitValidationFixture(args => {
    if (args[0] === 'ls-tree') return '';
    if (args[0] === 'rev-list') return 'roadmap-revision\n';
    if (args[0] === 'show') return '# malformed roadmap history without identities\n';
    throw new Error(`Unexpected Git command: ${args.join(' ')}`);
  });
  assert(result.errors.includes('Committed roadmap history contains no Task identities'));
}

{
  const root = fixture();
  try {
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

expectFailure('duplicate requirement is not normalized away', root => {
  write(root, 'docs/required-specs.md', text => text.replace(
    /^\| REQ-API-007 \|.*$/m, match => `${match}\n${match}`,
  ));
}, /Missing or duplicate active requirement definitions/);

{
  // Verify batched git cat-file --batch reading with UTF-8 Korean content.
  const repo = fs.mkdtempSync('/tmp/gul-sot-git-');
  try {
    const git = args => execFileSync('git', args, {cwd: repo, encoding: 'utf8'});
    git(['init', '-b', 'main']);
    git(['config', 'user.email', 'test@example.invalid']);
    git(['config', 'user.name', 'Test']);
    fs.mkdirSync(path.join(repo, 'docs'), {recursive: true});
    fs.writeFileSync(path.join(repo, 'docs', 'task-identities.json'), JSON.stringify({
      schema: 'gul.task-identities/v1',
      identityAuthority: 'Append-only permanent Task ID allocation and non-reuse only.',
      lifecycleAuthority: 'docs/roadmap.md owns Task order, status, phase, dependencies, and activation.',
      identities: [{id: 'E0-T1', roadmapPresence: 'required'}],
    }));
    fs.writeFileSync(path.join(repo, 'docs', 'roadmap.md'), '# 로드맵 v1\nE0-T1\n');
    git(['add', '.']);
    git(['commit', '-m', 'v1']);
    fs.writeFileSync(path.join(repo, 'docs', 'roadmap.md'), '# 로드맵 v2\nE0-T1 E0-T2\n');
    git(['add', 'docs/roadmap.md']);
    git(['commit', '-m', 'v2']);
    const evidence = readGitEvidence(repo);
    assert.deepEqual(evidence.errors, []);
    assert.equal(evidence.mode, 'git');
    assert.equal(evidence.baselineRegistry.identities[0].id, 'E0-T1');
    assert.equal(evidence.historicalRoadmaps.length, 2);
    assert(evidence.historicalRoadmaps.some(text => text.includes('# 로드맵 v1')));
    assert(evidence.historicalRoadmaps.some(text => text.includes('# 로드맵 v2')));
  } finally {
    fs.rmSync(repo, {recursive: true, force: true});
  }
}

expectFailure('multiple active rows', root => {
  write(root, 'docs/roadmap.md', text => text
    .replace('| E1-T3 | Pre-release | Completed |', '| E1-T3 | Pre-release | In Progress |')
    .replace('| E1-T4 | Pre-release | Completed |', '| E1-T4 | Pre-release | In Progress |'));
}, /Multiple active Tasks/);

expectFailure('active header mismatch', root => {
  write(root, 'docs/roadmap.md', text => clearActiveTask(text).replace('| E1-T5 | Pre-release | Completed |', '| E1-T5 | Pre-release | In Progress |'));
}, /Active Task header must be exactly E1-T5/);

expectFailure('active row mismatch', root => {
  write(root, 'docs/roadmap.md', text => clearActiveTask(text).replace('| Active Task | None |', '| Active Task | E1-T5 |'));
}, /Active Task header must be exactly None/);

expectFailure('next header misses first eligible task', root => {
  write(root, 'docs/roadmap.md', text => clearActiveTask(text)
    .replace('| E1-T5 | Pre-release | Completed |', '| E1-T5 | Pre-release | Planned |')
    .replace(/^\| Next \|[^\n]+$/m, '| Next | E0-T1 |'));
}, /Next header must identify first eligible Task E[0-9]+-T[0-9]+/);

for (const epic of ['E15', 'E17', 'E16']) {
  expectFailure(`pending rebuild Epic ${epic} loses dossier`, root => {
    write(root, 'docs/roadmap.md', text => text.replace(
      new RegExp(`^(\\| ${epic} \\|)[^|]+(\\|[^|]+\\|)[^\\n]+$`, 'm'),
      '$1 Planned $2 None |',
    ));
  }, new RegExp(`Pending Epic ${epic} must retain its implementation dossier link`));

  expectFailure(`rebuild Epic ${epic} cannot use the former shared dossier`, root => {
    write(root, 'docs/roadmap.md', text => text.replace(
      new RegExp(`^(\\| ${epic} \\|)[^|]+(\\|[^|]+\\|)[^\\n]+$`, 'm'),
      '$1 Planned $2 [Shared](todo/GUL-CONSUMER-REBASELINE.md) |',
    ));
  }, new RegExp(`Pending Epic ${epic} must retain its implementation dossier link`));
}

const cockpitDossier = '[Cockpit](todo/GUL-COCKPIT.md)';

// The cockpit dossier rule holds in every pending state, so these cases set
// the summary row themselves and keep passing after an Epic starts or closes.
for (const epic of ['E18', 'E19', 'E26', 'E33']) {
  for (const state of ['Planned', 'In Progress', 'In Review']) {
    expectFailure(`${state} cockpit Epic ${epic} loses dossier`, root => {
      writeChanged(root, 'docs/roadmap.md', epicSummary(epic, state, 'None'));
    }, new RegExp(`Pending Epic ${epic} must retain its implementation dossier link`));
  }

  for (const dossier of ['[Shared](todo/GUL-CONSUMER-REBASELINE.md)', '[Rebuild](todo/GUL-REBUILD.md)']) {
    expectFailure(`cockpit Epic ${epic} cannot use ${dossier}`, root => {
      writeChanged(root, 'docs/roadmap.md', epicSummary(epic, 'Planned', dossier));
    }, new RegExp(`Pending Epic ${epic} must retain its implementation dossier link`));
  }

  // Legitimate summary transitions: started, in review, and closed with its
  // link removed at closeout. One of them may already be the checkout's
  // state, so a no-op is allowed here.
  for (const [state, dossier] of [['In Progress', cockpitDossier], ['In Review', cockpitDossier], ['Completed', 'None']]) {
    const root = fixture();
    try {
      write(root, 'docs/roadmap.md', epicSummary(epic, state, dossier));
      assert.deepEqual(run(root).errors, [], `${epic} ${state}`);
    } finally {
      fs.rmSync(root, {recursive: true, force: true});
    }
  }
}

// An Epic registered after the cockpit declares its own dossier. The cockpit
// mapping must not claim it, and it still needs a dossier link while pending.
function laterEpicFixture(root, dossier) {
  writeChanged(root, 'docs/roadmap.md', text => text
    .replace(/^\| Next \| None[^\n]*$/m, '| Next | E99-T1 |')
    .replace(/^(\| E33 \|[^\n]+\n)/m, `$1| E99 | Planned | Synthetic later Epic | ${dossier} |\n`)
    .replace(/^(\| E33-T1 \|[^\n]+\n)/m, '$1| E99-T1 | Post-release | Planned | E33-T1 | Synthetic later Task |\n'));
  const target = path.join(root, 'docs', 'task-identities.json');
  const registry = JSON.parse(fs.readFileSync(target, 'utf8'));
  registry.identities.push({id: 'E99-T1', roadmapPresence: 'required'});
  fs.writeFileSync(target, `${JSON.stringify(registry, null, 2)}\n`);
}

{
  const root = fixture();
  try {
    laterEpicFixture(root, '[Rebuild](todo/GUL-REBUILD.md)');
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

expectFailure('later Epic still needs a dossier link while pending', root => {
  laterEpicFixture(root, 'None');
}, /Pending Epic E99 must retain its implementation dossier link/);

expectFailure('cockpit Task loses its registry identity', root => {
  const target = path.join(root, 'docs', 'task-identities.json');
  const registry = JSON.parse(fs.readFileSync(target, 'utf8'));
  const identities = registry.identities.filter(entry => entry.id !== 'E19-T1');
  assert.notEqual(identities.length, registry.identities.length);
  registry.identities = identities;
  fs.writeFileSync(target, `${JSON.stringify(registry, null, 2)}\n`);
}, /Roadmap Task identity is not registered: E19-T1/);

// Use a synthetic label so the deferred-owner fixture survives owner transfers.
function deferredOwnerFixture(root) {
  writeChanged(root, 'docs/roadmap.md', text => text.replace(
    /^(\| E26 \|[^\n]+\n)/m,
    '$1| Deferred-Fixture | Deferred | Synthetic deferred owner | None |\n',
  ));
  writeChanged(root, 'docs/required-specs.md', text => text.replace(
    /^(\| ID \| Deferred requirement \| Owner \|\n\|[-|]+\|\n)/m,
    '$1| REQ-FIXTURE-001 | Synthetic deferred requirement. | Deferred-Fixture |\n',
  ));
}

{
  const root = fixture();
  try {
    deferredOwnerFixture(root);
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

expectFailure('deferred requirement keeps a recorded owner', root => {
  deferredOwnerFixture(root);
  writeChanged(root, 'docs/roadmap.md', text => text.replace(/^\| Deferred-Fixture \| Deferred \|[^\n]+\n/m, ''));
}, /REQ-FIXTURE-001 has unknown owner Deferred-Fixture/);

{
  const root = fixture();
  try {
    // This fixture models entry before any E16 member has started, so it
    // clears whichever Task the checkout has active.
    write(root, 'docs/roadmap.md', text => clearActiveTask(text)
      .replace(/^(\| E15 \|)[^|]+(\|[^|]+\|)[^\n]+$/m, '$1 Completed $2 None |')
      .replace(/^(\| E16-T\d+ \|[^|]+\|)[^|]+/gm, '$1 Planned ')
      .replace(/^\| Active Task \|[^\n]+$/m, '| Active Task | None |')
      .replace(/^\| Next \|[^\n]+$/m, '| Next | E16-T1 pending Gate A and Phase 3 |'));
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

{
  const root = fixture();
  try {
    write(root, 'docs/roadmap.md', text => text.replace(
      /^\| E1 \| Completed \|([^|]+)\|[^\n]+$/m,
      '| E1 | Planned |$1| [Shared](todo/GUL-CONSUMER-REBASELINE.md) |',
    ));
    write(root, 'docs/architecture.md', text => text.replace('E1 is `Completed`', 'E1 is `Planned`'));
    assert.deepEqual(run(root).errors, []);
    write(root, 'docs/roadmap.md', text => text.replace(
      /^(\| E1 \| Planned \|[^\n]+\|) \[Shared\]\(todo\/GUL-CONSUMER-REBASELINE\.md\) \|$/m,
      '$1 [Rebuild](todo/GUL-REBUILD.md) |',
    ));
    assert(run(root).errors.some(error => /Pending Epic E1 must retain its implementation dossier link/.test(error)));
    negativeCases += 1;
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

expectFailure('rebuild qualification cannot retain retired E9 owner', root => {
  write(root, 'docs/required-specs.md', text => text.replace(
    /^(\| REQ-QA-010 \|.*)\| E16-T14 \|$/m, '$1| E9-T1 |',
  ));
}, /Active requirement REQ-QA-010 has non-release owner E9-T1/);

expectFailure('rebuild cannot depend on retired qualification', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    /^(\| E16-T14 \| Post-release \| [^|]+ \| )E16-T13 \|/m,
    '$1E9-T1 |',
  ));
}, /E16-T14 depends on retired E9-T1/);

expectFailure('retired product allocation cannot be reactivated', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    '| E15-T5 | Historical | Retired |', '| E15-T5 | Post-release | Planned |',
  ));
}, /E15-T5 must remain Historical and Retired after the E16 scope transfer/);

expectFailure('product requirement cannot retain superseded E15 owner', root => {
  write(root, 'docs/required-specs.md', text => text.replace(
    /^(\| REQ-QA-010 \|.*)\| E16-T14 \|$/m, '$1| E15-T18 |',
  ));
}, /Active requirement REQ-QA-010 has non-release owner E15-T18/);

expectFailure('product cannot depend on retired original allocation', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    /(\| E16-T2 \| Post-release \| [^|]+ \| )E16-T1( \|)/,
    '$1E15-T5$2',
  ));
}, /E16-T2 depends on retired E15-T5/);

expectFailure('current state promotes a requirement before its owner completes', root => {
  write(root, 'docs/roadmap.md', text => clearActiveTask(text).replace(
    /^(\| E14-T1 \| Pre-release \|) [^|]+ \|/m, '$1 Planned |',
  ));
  write(root, 'docs/required-specs.md', text => text.replace(
    '| REQ-HOST-005 | Exact Go toolchain',
    '| REQ-HOST-001 | Premature foundation promotion | E1-T1 |\n| REQ-HOST-005 | Exact Go toolchain',
  ));
}, /Accepted Current State requirement REQ-HOST-001 has incomplete owner E14-T1/);

expectFailure('retired E12 member becomes deferred', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    '| E12-T2 | Historical | Retired |',
    '| E12-T2 | Deferred | Deferred |',
  ));
}, /E12-T2 must remain Historical and Retired/);

expectFailure('E12 gains a second current member', root => {
  write(root, 'docs/roadmap.md', text => {
    const secondMember = text.match(/^\| E12-T2 \|.*$/m)[0]
      .replace('| Historical | Retired |', '| Pre-release | Completed |');
    return text
      .replace(/^\| E12-T2 \|.*\n/m, '')
      .replace(/^\| E12-T1 \|.*$/m, row => `${row}\n${secondMember}`);
  });
}, /E12 must have exactly one current member/);

expectFailure('missing retired row', root => {
  write(root, 'docs/roadmap.md', text => text.replace(/^\| E0-T5 \|.*\n/m, ''));
}, /Required permanent Task row is missing: E0-T5/);

expectFailure('row and registry deletion', root => {
  write(root, 'docs/roadmap.md', text => text.replace(/^\| E0-T5 \|.*\n/m, ''));
  const target = path.join(root, 'docs', 'task-identities.json');
  const registry = JSON.parse(fs.readFileSync(target, 'utf8'));
  registry.identities = registry.identities.filter(entry => entry.id !== 'E0-T5');
  fs.writeFileSync(target, `${JSON.stringify(registry, null, 2)}\n`);
}, /Committed Task identity was deleted: E0-T5/);

expectFailure('first adoption historical deletion', root => {
  const target = path.join(root, 'docs', 'task-identities.json');
  const registry = JSON.parse(fs.readFileSync(target, 'utf8'));
  registry.identities = registry.identities.filter(entry => entry.id !== 'E10-T5');
  fs.writeFileSync(target, `${JSON.stringify(registry, null, 2)}\n`);
}, /Historical Task identity is not registered: E10-T5/, null);

expectFailure('missing registered ID', root => {
  const target = path.join(root, 'docs', 'task-identities.json');
  const registry = JSON.parse(fs.readFileSync(target, 'utf8'));
  registry.identities = registry.identities.filter(entry => entry.id !== 'E12-T3');
  fs.writeFileSync(target, `${JSON.stringify(registry, null, 2)}\n`);
}, /Roadmap Task identity is not registered: E12-T3/);

expectFailure('dependency cycle', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    '| E1-T1 | Pre-release | Completed | E12-T1 |',
    '| E1-T1 | Pre-release | Completed | E1-T2 |',
  ));
}, /Task dependency cycle at E1-T1|Task dependency cycle at E1-T2/);

expectFailure('retired dependency', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    '| E1-T1 | Pre-release | Completed | E12-T1 |',
    '| E1-T1 | Pre-release | Completed | E0-T5 |',
  ));
}, /E1-T1 depends on retired E0-T5/);

expectFailure('reserved dependency', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    '| E1-T1 | Pre-release | Completed | E12-T1 |',
    '| E1-T1 | Pre-release | Completed | E10-T1 |',
  ));
}, /E1-T1 depends on reserved E10-T1/);

expectFailure('invalid owner', root => {
  write(root, 'docs/required-specs.md', text => text.replace(/\| E12-T1 \|/, '| E99-T99 |'));
}, /has unknown owner E99-T99/);

expectFailure('duplicate task', root => {
  write(root, 'docs/roadmap.md', text => text.replace(
    /^\| E0-T5 \|.*$/m,
    match => `${match}\n${match}`,
  ));
}, /Duplicate Task: E0-T5/);

expectFailure('topological tasks still interleave an Epic', root => {
  write(root, 'docs/roadmap.md', text => {
    const moved = text.match(/^\| E1-T5 \|.*\n/m)[0];
    return text.replace(moved, '').replace(/^\| E13-T1 \|.*\n/m, row => `${row}${moved}`);
  });
}, /First-release Epic E1 is interleaved across Task blocks/);

expectFailure('Epic summary order differs from execution', root => {
  write(root, 'docs/roadmap.md', text => {
    const first = text.match(/^\| E12 \|.*$/m)[0];
    const second = text.match(/^\| E1 \|.*$/m)[0];
    return text.replace(/^\| (E12|E1) \|.*$/gm, row => row === first ? second : first);
  });
}, /Epic summary order must match first-release Task blocks/);

expectFailure('missing Epic summary', root => {
  write(root, 'docs/roadmap.md', text => text.replace(/^\| E13 \|.*\n/m, ''));
}, /Epic summary order must match first-release Task blocks/);

expectFailure('migrated fake requirement cannot retain retired owner', root => {
  write(root, 'docs/required-specs.md', text => text.replace(
    /^(\| REQ-CONSUMER-002 \|.*)\| E13-T1 \|$/m, '$1| E12-T2 |',
  ));
}, /Active requirement REQ-CONSUMER-002 has non-release owner E12-T2/);

const wireStartMarker = '<!-- contract-operation-map:start -->';
const wireEndMarker = '<!-- contract-operation-map:end -->';
const streamRow = '| `StreamEvents` | `GET` | `/v2/sessions/{session_id}/events` | text/event-stream |';

{
  const root = fixture();
  try {
    writeChanged(root, 'docs/architecture.md', text => text.replace(
      `${streamRow}\n${wireEndMarker}`, wireEndMarker,
    ).replace(
      '| `Health` | `GET` | `/v2/health` | JSON |',
      line => `${streamRow}\n${line}`,
    ));
    assert.deepEqual(run(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

for (const [name, change, pattern] of [
  ['missing start marker', text => text.replace(wireStartMarker, ''), /exactly one ordered Dolgorae v2 operation map marker pair/],
  ['missing end marker', text => text.replace(wireEndMarker, ''), /exactly one ordered Dolgorae v2 operation map marker pair/],
  ['duplicate marker', text => text.replace(wireStartMarker, `${wireStartMarker}\n${wireStartMarker}`), /exactly one ordered Dolgorae v2 operation map marker pair/],
  ['reversed markers', text => text.replace(/<!-- contract-operation-map:(start|end) -->/g, (_, marker) =>
    marker === 'start' ? wireEndMarker : wireStartMarker), /exactly one ordered Dolgorae v2 operation map marker pair/],
  ['missing StreamEvents', text => text.replace(`${streamRow}\n`, ''), /Missing Dolgorae v2 operation: StreamEvents/],
  ['wrong HTTP method', text => text.replace(streamRow, streamRow.replace('`GET`', '`POST`')), /Unexpected Dolgorae v2 operation: StreamEvents \| POST/],
  ['wrong path template', text => text.replace(streamRow, streamRow.replace('{session_id}', '{turn_id}')), /Unexpected Dolgorae v2 operation: StreamEvents/],
  ['wrong wire profile', text => text.replace(streamRow, streamRow.replace('text/event-stream', 'JSON')), /Unexpected Dolgorae v2 operation: StreamEvents/],
  ['duplicate wire tuple', text => text.replace(streamRow, `${streamRow}\n${streamRow}`), /Duplicate Dolgorae v2 operation: StreamEvents/],
  ['malformed wire row', text => text.replace(streamRow, streamRow.replace(' | text/event-stream', '')), /Malformed Dolgorae v2 operation map row/],
  ['legacy gRPC operation', text => text.replace(wireEndMarker, '| `GetRun` | `gRPC` | `RunService.GetRun` | Protobuf |\n' + wireEndMarker), /Unexpected Dolgorae v2 operation: GetRun/],
]) {
  expectFailure(`v2 operation map: ${name}`, root => {
    writeChanged(root, 'docs/architecture.md', change);
  }, pattern);
}

let releaseNegativeCases = 0;
const promotedFixture = 'promoted: [fixture acceptance](implementation-memo.md#release-acceptance-fixture)';
const incompleteFixture = 'accepted-incomplete: [fixture decision](implementation-memo.md#release-acceptance-fixture)';

function releaseFixture() {
  const root = fixture();
  write(root, 'docs/implementation-memo.md', text => text + '\n## Release acceptance fixture\n\nSynthetic fixture only.\n');
  write(root, 'docs/required-specs.md', text => {
    const required = text.slice(text.indexOf('### 5.1 '), text.indexOf('## 6.'));
    const ids = [...required.matchAll(/^\| (REQ-[A-Z0-9-]+) \|.*\| E(\d+)-T\d+ \|$/gm)]
      .filter(match => Number(match[2]) <= 17)
      .map(match => match[1]);
    const start = text.indexOf('## 7. Current State ledger');
    const end = text.indexOf('## 8.', start);
    const current = text.slice(start, end).replace(/^\| REQ-[A-Z0-9-]+ \|[^\n]+\n/gm, '').trimEnd();
    const dispositions = ids.map(id =>
      `| ${id} | Whole fixture scope | Synthetic evidence | ${promotedFixture} |`).join('\n');
    return text.slice(0, start) + current + '\n' + dispositions + '\n\n' + text.slice(end);
  });
  write(root, 'docs/roadmap.md', text => clearActiveTask(text)
    .replace(/^Release scope: .+$/m, 'Release scope: E0..E17')
    .replace(/^(\| E(\d+)-T\d+ \| [^|]+ \|) (?!Deferred \||Retired \|)[^|]+ \|/gm,
      (_, prefix, epic) => `${prefix} ${Number(epic) <= 17 ? 'Completed' : 'Planned'} |`)
    .replace(/^(\| E(\d+) \|) (?!Deferred \||Retired \|)[^|]+(\|[^|]+\|)[^\n]+$/gm,
      (line, prefix, epic, description) => Number(epic) >= 18 && Number(epic) <= 33
        ? `${prefix} Planned ${description} [Cockpit](todo/GUL-COCKPIT.md) |`
        : line)
    .replace(/^(\| E(?:[0-9]|1[0-7]) \|) (?!Deferred \||Retired \|)[^|]+ \|/gm, '$1 Completed |')
    .replace(/^\| Next \|[^\n]+$/m, '| Next | E18-T1 |'));
  return root;
}

function runRelease(root) {
  return validateRepository(root, {
    releaseReadiness: true,
    gitEvidence: {mode: 'git', baselineRegistry, historicalRoadmaps: [historicalRoadmap]},
  });
}

function currentDisposition(root, id, value) {
  write(root, 'docs/required-specs.md', text => text.replace(
    new RegExp(`^\\| ${id} \\| Whole fixture scope \\| Synthetic evidence \\|[^\\n]+$`, 'm'),
    `| ${id} | Whole fixture scope | Synthetic evidence | ${value} |`));
}

function releaseFailure(name, mutate, expected) {
  const root = releaseFixture();
  try {
    mutate(root);
    const {errors} = runRelease(root);
    if (typeof expected === 'function') {
      expected(errors);
    } else {
      assert(errors.some(error => expected.test(error)), `${name}: expected ${expected}, got:\n${errors.join('\n')}`);
    }
    releaseNegativeCases += 1;
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

{
  const root = releaseFixture();
  try {
    assert.deepEqual(runRelease(root).errors, []);
    const roadmap = fs.readFileSync(path.join(root, 'docs/roadmap.md'), 'utf8');
    assert.match(roadmap, /^Release scope: E0\.\.E17$/m);
    assert.match(roadmap, /^\| Active Task \| None \|$/m);
    assert.match(roadmap, /^\| Next \| E18-T1 \|$/m);
    assert.match(roadmap, /\| Deferred \| Deferred \|/);
    assert.match(roadmap, /\| Historical \| Retired \|/);
    assert.match(roadmap, /^\| E9 \| Retired \|/m);
    for (let epic = 18; epic <= 33; epic += 1) {
      assert.match(roadmap, new RegExp(`^\\| E${epic} \\| Planned \\|`, 'm'));
      const tasks = [...roadmap.matchAll(new RegExp(`^\\| E${epic}-T\\d+ \\| [^|]+ \\| ([^|]+) \\|`, 'gm'))];
      assert(tasks.length > 0 && tasks.every(match => match[1] === 'Planned'));
    }
    const spec = fs.readFileSync(path.join(root, 'docs/required-specs.md'), 'utf8');
    const current = spec.slice(spec.indexOf('## 7. Current State ledger'), spec.indexOf('## 8.'));
    assert.doesNotMatch(current, /^\| REQ-PODWAY-00[1-4] \|/m);
    writeChanged(root, 'docs/roadmap.md', text => `Release scope: E0..E33\n\n${text}`);
    assert.deepEqual(runRelease(root).errors, []);
    currentDisposition(root, 'REQ-FILE-011', '');
    write(root, 'docs/required-specs.md', text => text.replace(
      /^(\| REQ-FILE-011 \| Per-file Git status[^\n]+) \|$/m,
      `$1 ${incompleteFixture} |`));
    assert.deepEqual(runRelease(root).errors, []);
  } finally { fs.rmSync(root, {recursive: true, force: true}); }
}

releaseFailure('historical component evidence cannot promote', root => {
  currentDisposition(root, 'REQ-HOST-001', '');
}, /Release requirement REQ-HOST-001 lacks an explicit/);

releaseFailure('missing Current State row', root => {
  write(root, 'docs/required-specs.md', text => text.replace(/^\| REQ-HOST-001 \| Whole fixture scope[^\n]+\n/m, ''));
}, /Release requirement REQ-HOST-001 lacks an explicit/);

releaseFailure('undispositioned Recommended', root => {
  currentDisposition(root, 'REQ-FILE-011', '');
}, /Recommended requirement REQ-FILE-011 lacks an explicit/);

releaseFailure('Release cannot use accepted-incomplete', root => {
  currentDisposition(root, 'REQ-HOST-001', incompleteFixture);
}, /invalid promoted evidence for REQ-HOST-001/);

for (const value of ['promoted', 'promoted: [missing](implementation-memo.md#absent)', 'promoted: [external](https://example.invalid/evidence)']) {
  releaseFailure('missing or invalid evidence', root => currentDisposition(root, 'REQ-HOST-001', value), /invalid promoted evidence/);
}
for (const state of ['Planned', 'Blocked', 'In Progress', 'In Review']) {
  releaseFailure('incomplete required Task ' + state, root => {
    writeChanged(root, 'docs/roadmap.md', text => {
      const roadmap = text.replace('| E16-T16 | Post-release | Completed |', `| E16-T16 | Post-release | ${state} |`);
      assert.match(roadmap, new RegExp(`E16-T16 \\| Post-release \\| ${state} \\|`));
      if (['In Progress', 'In Review'].includes(state)) {
        return roadmap.replace('| Active Task | None |', '| Active Task | E16-T16 |');
      }
      return state === 'Planned' ? roadmap.replace('| Next | E18-T1 |', '| Next | E16-T16 |') : roadmap;
    });
  }, errors => {
    const expected = `Release readiness: required Task E16-T16 is ${state}`;
    assert(errors.includes(expected));
    assert(errors.every(error => error === expected || /(?:incomplete owner E16-T16)$/.test(error)), errors.join('\n'));
  });
}

releaseFailure('incomplete Epic after all members complete', root => {
  writeChanged(root, 'docs/roadmap.md', epicSummary('E16', 'In Progress', '[Rebuild](todo/GUL-REBUILD.md)'));
}, errors => assert.deepEqual(errors, ['Release readiness: required Epic E16 is not Completed']));

for (const [name, replacement, expected] of [
  ['missing', '', 'Roadmap §8 must contain exactly one Release scope declaration'],
  ['declaration only in a fenced block', '```markdown\nRelease scope: E0..E17\n```', 'Roadmap §8 must contain exactly one Release scope declaration'],
  ['duplicate', 'Release scope: E0..E17\nRelease scope: E0..E17', 'Roadmap §8 must contain exactly one Release scope declaration'],
  ['invalid', 'Release scope: E0-E17', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['trailing comma', 'Release scope: E0..E17,', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['missing space after comma', 'Release scope: E0..E17,E34', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['double space after comma', 'Release scope: E0..E17,  E34', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['semicolon separator', 'Release scope: E0..E17; E34', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['empty item', 'Release scope: E0..E17, , E34', 'invalid Release scope format (expected Release scope: E<number>[..E<number>][, ...])'],
  ['reversed', 'Release scope: E17..E0', 'reversed Release scope E17..E0'],
  ['reversed sub-range', 'Release scope: E0..E8, E17..E12', 'reversed Release scope E17..E12'],
  ['unregistered endpoint', 'Release scope: E0..E11', 'unregistered Release scope endpoint in E0..E11'],
  ['unregistered standalone item', 'Release scope: E0..E8, E10', 'unregistered Release scope Epic E10'],
  ['duplicate standalone epic', 'Release scope: E16, E16', 'duplicate or overlapping Release scope Epic E16'],
  ['duplicate epic in range and standalone', 'Release scope: E0..E17, E12', 'duplicate or overlapping Release scope Epic E12'],
  ['overlapping sub-ranges', 'Release scope: E0..E15, E12..E17', 'duplicate or overlapping Release scope Epic E12 in E12..E17'],
  ['retired-only range', 'Release scope: E9..E9', 'Release scope selects no executable Tasks'],
  ['retired-only single epic', 'Release scope: E9', 'Release scope selects no executable Tasks'],
]) {
  releaseFailure(`release scope: ${name}`, root => {
    writeChanged(root, 'docs/roadmap.md', text => text.replace(/^Release scope: .+$/m, replacement));
  }, errors => assert.deepEqual(errors, [`Release readiness: ${expected}`]));
}

// Positive non-contiguous and single-Epic Release scope cases (including E0..E31, E34, E35).
{
  const root = releaseFixture();
  try {
    // Single Epic scope
    writeChanged(root, 'docs/roadmap.md', text => text.replace(/^Release scope: .+$/m, 'Release scope: E16'));
    assert.deepEqual(runRelease(root).errors, []);

    // Non-contiguous multi-range + standalone Epics: E0..E31, E34, E35 (skipping Planned E32, E33)
    write(root, 'docs/required-specs.md', text => {
      const required = text.slice(text.indexOf('### 5.1 '), text.indexOf('## 6.'));
      const ids = [...required.matchAll(/^\| (REQ-[A-Z0-9-]+) \|.*\| E(\d+)-T\d+ \|$/gm)]
        .filter(match => {
          const epic = Number(match[2]);
          return epic <= 31 || epic === 34 || epic === 35;
        })
        .map(match => match[1]);
      const start = text.indexOf('## 7. Current State ledger');
      const end = text.indexOf('## 8.', start);
      const current = text.slice(start, end).replace(/^\| REQ-[A-Z0-9-]+ \|[^\n]+\n/gm, '').trimEnd();
      const dispositions = ids.map(id =>
        `| ${id} | Whole fixture scope | Synthetic evidence | ${promotedFixture} |`).join('\n');
      return text.slice(0, start) + current + '\n' + dispositions + '\n\n' + text.slice(end);
    });
    writeChanged(root, 'docs/roadmap.md', text => text
      .replace(/^Release scope: .+$/m, 'Release scope: E0..E31, E34, E35')
      .replace(/^(\| E(\d+)-T\d+ \| [^|]+ \|) (?!Deferred \||Retired \|)[^|]+ \|/gm,
        (_, prefix, epic) => {
          const num = Number(epic);
          const state = (num <= 31 || num === 34 || num === 35) ? 'Completed' : 'Planned';
          return `${prefix} ${state} |`;
        })
      .replace(/^(\| E(\d+) \|) (?!Deferred \||Retired \|)[^|]+(\|[^|]+\|[^\n]+)$/gm,
        (line, prefix, epic, rest) => {
          const num = Number(epic);
          if (num <= 31 || num === 34 || num === 35) return `${prefix} Completed ${rest}`;
          return `${prefix} Planned ${rest}`;
        })
      .replace(/^\| Next \|[^\n]+$/m, '| Next | E32-T1 |'));
    assert.deepEqual(runRelease(root).errors, []);
  } finally {
    fs.rmSync(root, {recursive: true, force: true});
  }
}

releaseFailure('non-contiguous scope brings in incomplete standalone Epic E18', root => {
  writeChanged(root, 'docs/roadmap.md', text => text.replace(/^Release scope: .+$/m, 'Release scope: E0..E17, E18'));
}, errors => assert.deepEqual(errors, [
  ...Array.from({length: 10}, (_, i) => `Release readiness: required Task E18-T${i + 1} is Planned`),
  'Release readiness: required Epic E18 is not Completed',
  ...Array.from({length: 9}, (_, i) => `Release readiness: Release requirement REQ-COCKPIT-${String(i + 2).padStart(3, '0')} lacks an explicit v0.1 disposition (owner E18-T${i + 2})`),
]));

releaseFailure('wider scope brings only E18 into readiness', root => {
  writeChanged(root, 'docs/roadmap.md', text => text.replace(/^Release scope: .+$/m, 'Release scope: E0..E18'));
}, errors => assert.deepEqual(errors, [
  ...Array.from({length: 10}, (_, i) => `Release readiness: required Task E18-T${i + 1} is Planned`),
  'Release readiness: required Epic E18 is not Completed',
  ...Array.from({length: 9}, (_, i) => `Release readiness: Release requirement REQ-COCKPIT-${String(i + 2).padStart(3, '0')} lacks an explicit v0.1 disposition (owner E18-T${i + 2})`),
]));

releaseFailure('out-of-scope row shape is still checked', root => {
  writeChanged(root, 'docs/required-specs.md', text => text.replace(
    /^(\| REQ-PODWAY-001 \|[^\n]+) \| E22-T1 \|$/m, '  $1 | extra | E22-T1 |',
  ));
}, errors => assert.deepEqual(errors, ['Release readiness: invalid required row REQ-PODWAY-001']));

releaseFailure('out-of-scope owner is still checked', root => {
  writeChanged(root, 'docs/required-specs.md', text => text.replace(
    /^(\| REQ-PODWAY-001 \|[^\n]+) \| E22-T1 \|$/m, '  $1 | E22-T99 |',
  ));
}, errors => assert.deepEqual(errors, ['REQ-PODWAY-001 has unknown owner E22-T99']));

releaseFailure('out-of-scope duplicate with row indentation and cell padding is still checked', root => {
  writeChanged(root, 'docs/required-specs.md', text => text.replace(
    /^(\| (REQ-PODWAY-001 \|[^\n]+))$/m, '$1\n  |  $2',
  ));
}, errors => assert.deepEqual(errors, [
  'Missing or duplicate active requirement definitions',
  'Release readiness: malformed or duplicate required row REQ-PODWAY-001',
]));

releaseFailure('out-of-scope DAG is still checked', root => {
  writeChanged(root, 'docs/roadmap.md', text => text.replace(
    '| E22-T2 | Post-release | Planned | E22-T1 |', '| E22-T2 | Post-release | Planned | E22-T99 |',
  ));
}, errors => assert.deepEqual(errors, ['E22-T2 depends on missing E22-T99']));

releaseFailure('duplicate disposition row', root => {
  write(root, 'docs/required-specs.md', text => text.replace(/^(\| REQ-HOST-001 \| Whole fixture scope[^\n]+)$/m, '$1\n$1'));
}, /duplicate Current State row REQ-HOST-001/);

releaseFailure('unknown disposition ID', root => {
  write(root, 'docs/required-specs.md', text => text.replace(/^(\| REQ-HOST-001 \| Whole fixture scope[^\n]+)$/m,
    `$1\n| REQ-UNKNOWN-999 | Whole fixture scope | Synthetic evidence | ${promotedFixture} |`));
}, /invalid Current State row REQ-UNKNOWN-999/);

releaseFailure('malformed disposition row', root => {
  currentDisposition(root, 'REQ-HOST-001', promotedFixture + ' | extra');
}, /invalid Current State row REQ-HOST-001/);

releaseFailure('promotion without accepted behavior or evidence', root => {
  write(root, 'docs/required-specs.md', text => text.replace('| REQ-HOST-001 | Whole fixture scope | Synthetic evidence |', '| REQ-HOST-001 | | |'));
}, /missing Current State or evidence for REQ-HOST-001/);

function changeRequiredRow(root, transform) {
  write(root, 'docs/required-specs.md', text => {
    const start = text.indexOf('### 5.1 ');
    const end = text.indexOf('## 6.', start);
    const required = text.slice(start, end).replace(/^\| REQ-HOST-001 \|[^\n]+$/m, transform);
    return text.slice(0, start) + required + text.slice(end);
  });
}
for (const row of [
  '| REQ-HOST-001 | | criterion | E14-T1 |',
  '| REQ-HOST-001 | requirement | | E14-T1 |',
  '| REQ-HOST-001 | requirement | criterion | E14-T1 | extra |',
]) {
  releaseFailure('damaged required definition', root => changeRequiredRow(root, () => row), /invalid required row REQ-HOST-001/);
}
for (const blank of [1, 2]) {
  releaseFailure('missing Recommended reason or fallback', root => {
    write(root, 'docs/required-specs.md', text => text.replace(/^\| REQ-FILE-011 \| Per-file Git status[^\n]+$/m, line => {
      const cells = line.split('|');
      cells[blank + 1] = ' ';
      return cells.join('|');
    }));
  }, /invalid recommended row REQ-FILE-011/);
}
for (const fence of ['```markdown', '~~~markdown']) {
  releaseFailure('fenced heading is not an evidence anchor', root => {
    write(root, 'docs/implementation-memo.md', text => text + `\n${fence}\n## Fenced-only decision\n${fence.slice(0, 3)}\n`);
    currentDisposition(root, 'REQ-HOST-001', 'promoted: [example](implementation-memo.md#fenced-only-decision)');
  }, /invalid promoted evidence for REQ-HOST-001/);
}
{
  const root = releaseFixture();
  try {
    write(root, 'docs/implementation-memo.md', text => text + '\n## Collision decision\n## Collision decision\n## Collision decision-1\n');
    currentDisposition(root, 'REQ-HOST-001', 'promoted: [decision](implementation-memo.md#collision-decision-1-1)');
    assert.deepEqual(runRelease(root).errors, []);
  } finally { fs.rmSync(root, {recursive: true, force: true}); }
}

console.log(`SOT validator fixtures passed: Git baseline, first-adoption, source-export, ${negativeCases} structural and ${releaseNegativeCases} release-readiness negative cases`);
