import fs from 'node:fs';
import path from 'node:path';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';

const documentNames = [
  'architecture-decision-records.md', 'architecture.md',
  'implementation-memo.md', 'required-specs.md', 'roadmap.md',
];
const taskPattern = /^E\d+-T\d+$/;
const states = new Set(['Planned', 'In Progress', 'In Review', 'Completed', 'Blocked', 'Deferred', 'Retired']);
const phases = new Set(['Historical', 'Pre-release', 'Post-release', 'Deferred']);
const registrySchema = 'gul.task-identities/v1';
const presenceValues = new Set(['required', 'reserved']);

function compareTaskIds(left, right) {
  const [, leftEpic, leftTask] = left.match(/^E(\d+)-T(\d+)$/).map(Number);
  const [, rightEpic, rightTask] = right.match(/^E(\d+)-T(\d+)$/).map(Number);
  return leftEpic - rightEpic || leftTask - rightTask;
}

export function extractAllocatedTaskIds(text) {
  const ids = new Set();
  for (const match of text.matchAll(/\bE(\d+)-T(\d+)\.\.T?(\d+)\b/g)) {
    const epic = Number(match[1]);
    const first = Number(match[2]);
    const last = Number(match[3]);
    if (first <= last) for (let task = first; task <= last; task += 1) ids.add(`E${epic}-T${task}`);
  }
  for (const match of text.matchAll(/\bE\d+-T\d+\b/g)) ids.add(match[0]);
  return ids;
}

export function readGitEvidence(root, runGit = null) {
  const result = {
    mode: 'git', baselineRegistry: null, historicalRoadmaps: [], errors: [], warnings: [],
  };
  if (!fs.existsSync(path.join(root, '.git'))) {
    result.mode = 'source-export';
    result.warnings.push('Source export has no Git metadata; current structure was checked, but historical Task ID nondeletion was not verified.');
    return result;
  }
  const execute = runGit || (args => execFileSync('git', args, {
    cwd: root, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'],
  }));

  let registryEntry = null;
  try {
    registryEntry = execute(['ls-tree', 'HEAD', '--', 'docs/task-identities.json']);
  } catch {
    result.errors.push('Cannot inspect the committed Task identity registry through Git');
  }
  if (registryEntry && registryEntry.trim()) {
    let baseline = null;
    try {
      baseline = execute(['show', 'HEAD:docs/task-identities.json']);
    } catch {
      result.errors.push('Cannot read the existing committed Task identity registry through Git');
    }
    if (baseline !== null) {
      try {
        result.baselineRegistry = JSON.parse(baseline);
      } catch (error) {
        result.errors.push(`Committed Task identity registry is malformed JSON: ${error.message}`);
      }
    }
  }

  let revisions = [];
  try {
    revisions = execute(['rev-list', 'HEAD', '--', 'docs/roadmap.md']).trim().split('\n').filter(Boolean);
  } catch {
    result.errors.push('Cannot read committed roadmap history through Git');
  }
  if (!result.errors.some(error => error === 'Cannot read committed roadmap history through Git') && !revisions.length) {
    result.errors.push('Committed roadmap history is unavailable');
  }
  for (const revision of revisions) {
    try {
      result.historicalRoadmaps.push(execute(['show', `${revision}:docs/roadmap.md`]));
    } catch {
      result.errors.push(`Cannot read committed roadmap revision ${revision} through Git`);
    }
  }
  return result;
}

function parseRegistry(raw, errors, label) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    errors.push(`${label} must be a JSON object`);
    return new Map();
  }
  if (raw.schema !== registrySchema) errors.push(`${label} has unsupported schema ${String(raw.schema)}`);
  if (raw.identityAuthority !== 'Append-only permanent Task ID allocation and non-reuse only.') {
    errors.push(`${label} must declare the permanent identity-only authority`);
  }
  if (raw.lifecycleAuthority !== 'docs/roadmap.md owns Task order, status, phase, dependencies, and activation.') {
    errors.push(`${label} must defer lifecycle authority to docs/roadmap.md`);
  }
  if (!Array.isArray(raw.identities)) {
    errors.push(`${label} identities must be an array`);
    return new Map();
  }
  const entries = new Map();
  let previous = null;
  for (const entry of raw.identities) {
    if (!entry || typeof entry !== 'object' || Array.isArray(entry) || !taskPattern.test(entry.id || '')) {
      errors.push(`${label} has an invalid Task identity entry`);
      continue;
    }
    if (!presenceValues.has(entry.roadmapPresence)) errors.push(`${label} has invalid roadmapPresence for ${entry.id}`);
    if (Object.keys(entry).sort().join(',') !== 'id,roadmapPresence') {
      errors.push(`${label} entry ${entry.id} must contain only id and roadmapPresence`);
    }
    if (entries.has(entry.id)) errors.push(`${label} has duplicate Task identity ${entry.id}`);
    if (previous && compareTaskIds(previous, entry.id) >= 0) errors.push(`${label} identities are not in canonical numeric order at ${entry.id}`);
    entries.set(entry.id, entry.roadmapPresence);
    previous = entry.id;
  }
  if (!entries.size) errors.push(`${label} has no Task identities`);
  return entries;
}

function section(text, start, end, errors) {
  const first = text.indexOf(start);
  const last = text.indexOf(end, first + start.length);
  if (first < 0 || last < 0) {
    errors.push(`Missing required section: ${start}`);
    return '';
  }
  return text.slice(first, last);
}

const v2WireOperations = new Set([
  'Health | GET | /v2/health | JSON',
  'Capabilities | GET | /v2/capabilities | JSON',
  'ListRoles | GET | /v2/roles | JSON',
  'GetRole | GET | /v2/roles/{name} | JSON',
  'ListSessions | GET | /v2/sessions | JSON',
  'CreateSession | POST | /v2/sessions | JSON',
  'GetSession | GET | /v2/sessions/{session_id} | JSON',
  'CloseSession | DELETE | /v2/sessions/{session_id} | JSON',
  'ResumeSession | POST | /v2/sessions/{session_id}/resume | JSON',
  'SubmitTurn | POST | /v2/sessions/{session_id}/turns | JSON',
  'InterruptTurn | POST | /v2/sessions/{session_id}/turns/{turn_id}/interrupt | JSON',
  'GetTimeline | GET | /v2/sessions/{session_id}/timeline | JSON',
  'ListInteractions | GET | /v2/sessions/{session_id}/interactions | JSON',
  'AnswerInteraction | POST | /v2/sessions/{session_id}/interactions/{interaction_id}/answer | JSON',
  'ListMailbox | GET | /v2/sessions/{session_id}/mailbox | JSON',
  'PostMailbox | POST | /v2/sessions/{session_id}/mailbox | JSON',
  'WaitSessions | POST | /v2/sessions/wait | JSON',
  'AcquireWriterLease | POST | /v2/workspaces/lease | JSON',
  'ReleaseWriterLease | DELETE | /v2/workspaces/lease | JSON',
  'TransferWriterLease | POST | /v2/workspaces/lease/transfer | JSON',
  'CreateArtifact | POST | /v2/artifacts | application/octet-stream request, JSON response',
  'GetArtifact | GET | /v2/artifacts/{artifact_id} | Binary response',
  'StreamEvents | GET | /v2/sessions/{session_id}/events | text/event-stream',
]);

function validateV2WireMap(architecture, errors) {
  const markers = [...architecture.matchAll(/<!-- contract-operation-map:(start|end) -->/g)];
  const [start, end] = markers;
  if (markers.length !== 2 || start[1] !== 'start' || end[1] !== 'end') {
    errors.push('Architecture must contain exactly one ordered Dolgorae v2 operation map marker pair');
    return;
  }
  const mapStart = architecture.indexOf('### 6.4 ');
  const mapEnd = architecture.indexOf('### 6.5 ', mapStart);
  if (mapStart < 0 || mapEnd < 0 || start.index < mapStart || end.index >= mapEnd
      || !markers.every(marker => architecture[marker.index - 1] === '\n'
        && architecture[marker.index + marker[0].length] === '\n')) {
    errors.push('Architecture must place the Dolgorae v2 operation map markers on their own lines in §6.4');
    return;
  }

  const [header, divider, ...rows] = architecture.slice(start.index + start[0].length, end.index)
    .split('\n').map(line => line.trim()).filter(Boolean);
  if (header !== '| Client method | HTTP method | Path template | Wire profile |'
      || !/^\|(?:\s*:?-{3,}:?\s*\|){4}$/.test(divider || '')) {
    errors.push('Malformed Dolgorae v2 operation map header');
  }
  const seen = new Set();
  for (const line of rows) {
    const cells = line.split('|').map(cell => cell.trim());
    if (cells.length !== 6 || cells[0] || cells[5] || cells.slice(1, 5).some(cell => !cell)) {
      errors.push(`Malformed Dolgorae v2 operation map row: ${line}`);
      continue;
    }
    const tuple = cells.slice(1, 5).map(cell => cell.replace(/^`([^`]+)`$/, '$1')).join(' | ');
    if (seen.has(tuple)) errors.push(`Duplicate Dolgorae v2 operation: ${tuple}`);
    if (!v2WireOperations.has(tuple)) errors.push(`Unexpected Dolgorae v2 operation: ${tuple}`);
    seen.add(tuple);
  }
  for (const tuple of v2WireOperations) {
    if (!seen.has(tuple)) errors.push(`Missing Dolgorae v2 operation: ${tuple}`);
  }
}

const epicSummaryPattern = /^\| (E\d+) \| ([^|]+) \| ([^|]+) \| ([^|]+) \|$/gm;

function* linesOutsideFences(text) {
  let fence = null;
  for (const line of text.split('\n')) {
    const marker = line.match(/^ {0,3}(`{3,}|~{3,})(.*)$/);
    if (fence) {
      if (marker && marker[1][0] === fence[0] && marker[1].length >= fence.length && !marker[2].trim()) fence = null;
      continue;
    }
    if (marker) {
      fence = marker[1];
      continue;
    }
    yield line;
  }
}

function requirementTableLines(text) {
  return text.split('\n')
    .map(line => line.trimStart().replace(/^\|\s*(?=REQ-)/, '| '))
    .filter(line => line.startsWith('| REQ-'));
}

function readReleaseScope(roadmap, epics, errors) {
  const sections = [...linesOutsideFences(roadmap)].join('\n').split(/^## /m).filter(part => part.startsWith('8. '));
  const declarations = sections.flatMap(part => part.split('\n').filter(line => /^\s*Release scope\b/.test(line)));
  if (sections.length !== 1 || declarations.length !== 1) {
    errors.push('Release readiness: Roadmap §8 must contain exactly one Release scope declaration');
    return new Set();
  }

  const range = declarations[0].match(/^Release scope: (E(?:0|[1-9]\d*))\.\.(E(?:0|[1-9]\d*))$/);
  if (!range) {
    errors.push('Release readiness: invalid Release scope format (expected Release scope: E<number>..E<number>)');
    return new Set();
  }
  const [, first, last] = range;
  if (!epics.has(first) || !epics.has(last)) {
    errors.push(`Release readiness: unregistered Release scope endpoint in ${first}..${last}`);
    return new Set();
  }
  const firstNumber = Number(first.slice(1));
  const lastNumber = Number(last.slice(1));
  if (firstNumber > lastNumber) {
    errors.push(`Release readiness: reversed Release scope ${first}..${last}`);
    return new Set();
  }
  return new Set([...epics.keys()].filter(id => {
    const number = Number(id.slice(1));
    return number >= firstNumber && number <= lastNumber;
  }));
}

// Explicit whole-v0.1 dispositions are separate from historical component rows.
// This checks recorded prerequisites; it cannot judge an acceptance decision.
export function validateReleaseReadiness(root, spec, roadmap) {
  const errors = [];
  const required = section(spec, '### 5.1 ', '## 6.', errors);
  const recommended = section(spec, '| ID | Recommended because |', 'Every other requirement', errors);
  const accepted = section(spec, '## 7. Current State ledger', '## 8.', errors);
  function rows(text, label) {
    const result = new Map();
    for (const line of requirementTableLines(text)) {
      const cells = line.split(/(?<!\\)\|/).slice(1, -1).map(cell => cell.trim());
      const id = cells[0];
      if (!/^REQ-[A-Z0-9-]+$/.test(id) || result.has(id) || !line.endsWith('|')) {
        errors.push(`Release readiness: malformed or duplicate ${label} row ${id}`);
      }
      result.set(id, cells);
    }
    return result;
  }
  const requiredRows = rows(required, 'required');
  const recommendedRows = rows(recommended, 'recommended');
  const acceptedRows = rows(accepted, 'Current State');
  if (!requiredRows.size || !recommendedRows.size) errors.push('Release readiness: missing requirement inventory');
  for (const [id, cells] of requiredRows) {
    if (cells.length !== 4 || cells.some(value => !value) || !taskPattern.test(cells[3])) errors.push(`Release readiness: invalid required row ${id}`);
  }

  const tasks = new Map();
  for (const line of roadmap.split('\n')) {
    const cells = line.split('|').map(cell => cell.trim());
    if (cells.length === 7 && taskPattern.test(cells[1])) tasks.set(cells[1], cells[3]);
  }
  const epics = new Map([...roadmap.matchAll(epicSummaryPattern)]
    .map(match => [match[1], match[2].trim()]));
  const scope = readReleaseScope(roadmap, epics, errors);
  const releaseEpics = new Set();
  for (const [id, state] of tasks) {
    const epic = id.split('-')[0];
    if (!scope.has(epic) || ['Deferred', 'Retired'].includes(state)) continue;
    releaseEpics.add(epic);
    if (state !== 'Completed') errors.push(`Release readiness: required Task ${id} is ${state}`);
  }
  for (const epic of releaseEpics) {
    if (epics.get(epic) !== 'Completed') errors.push(`Release readiness: required Epic ${epic} is not Completed`);
  }
  if (scope.size && !releaseEpics.size) errors.push('Release readiness: Release scope selects no executable Tasks');
  if (!tasks.size) errors.push('Release readiness: missing Task inventory');

  let memo = '';
  try { memo = fs.readFileSync(path.join(root, 'docs', 'implementation-memo.md'), 'utf8'); }
  catch { errors.push('Release readiness: cannot read acceptance evidence owner'); }
  const anchors = new Set();
  for (const line of linesOutsideFences(memo)) {
    const match = line.match(/^#{1,6} (.+)$/);
    if (!match) continue;
    const base = match[1].toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').trim().replace(/\s/g, '-');
    let anchor = base;
    let suffix = 0;
    while (anchors.has(anchor)) anchor = `${base}-${++suffix}`;
    anchors.add(anchor);
  }
  function disposition(value, kind, id) {
    if (!value) return false;
    const match = value.match(/^(promoted|accepted-incomplete): \[[^\]\n]+\]\(implementation-memo\.md#([a-z0-9_-]+)\)$/);
    if (!match || match[1] !== kind || !anchors.has(match[2])) {
      errors.push(`Release readiness: invalid ${kind} evidence for ${id}`);
      return false;
    }
    return true;
  }
  for (const [id, cells] of acceptedRows) {
    if (!requiredRows.has(id) || ![3, 4].includes(cells.length)) errors.push(`Release readiness: invalid Current State row ${id}`);
  }
  for (const [id, cells] of recommendedRows) {
    if (!requiredRows.has(id) || ![3, 4].includes(cells.length) || !cells[1] || !cells[2]) errors.push(`Release readiness: invalid recommended row ${id}`);
  }
  for (const [id, cells] of requiredRows) {
    const owner = cells[3];
    if (!owner || !scope.has(owner.split('-')[0])) continue;
    const current = acceptedRows.get(id);
    const exception = recommendedRows.get(id)?.[3];
    const promoted = disposition(current?.[3], 'promoted', id);
    const excepted = exception ? disposition(exception, 'accepted-incomplete', id) : false;
    if (promoted && excepted) errors.push(`Release readiness: conflicting dispositions for ${id}`);
    if (!promoted && !excepted) {
      const tier = recommendedRows.has(id) ? 'Recommended' : 'Release';
      errors.push(`Release readiness: ${tier} requirement ${id} lacks an explicit v0.1 disposition (owner ${owner})`);
    }
    if (promoted && (!current[1] || !current[2])) errors.push(`Release readiness: missing Current State or evidence for ${id}`);
    if ((promoted || excepted) && tasks.get(owner) !== 'Completed') errors.push(`Release readiness: disposition for ${id} has incomplete owner ${owner}`);
  }
  return {errors: [...new Set(errors)], warnings: []};
}

export function validateRepository(root, options = {}) {
  const errors = [];
  const warnings = [];
  const documents = new Map();
  for (const name of documentNames) {
    try {
      documents.set(name, fs.readFileSync(path.join(root, 'docs', name), 'utf8'));
    } catch (error) {
      errors.push(`Cannot read docs/${name}: ${error.message}`);
    }
  }
  let registryRaw = null;
  try {
    registryRaw = JSON.parse(fs.readFileSync(path.join(root, 'docs', 'task-identities.json'), 'utf8'));
  } catch (error) {
    errors.push(`Cannot read docs/task-identities.json: ${error.message}`);
  }
  if (errors.length) return {errors, warnings};

  const roadmap = documents.get('roadmap.md');
  const architecture = documents.get('architecture.md');
  validateV2WireMap(architecture, errors);
  const tasks = new Map();
  for (const line of roadmap.split('\n')) {
    const cells = line.split('|').map(cell => cell.trim());
    if (!/^\|\s*E\d+-T\d+\b/.test(line)) continue;
    if (cells.length !== 7 || cells[0] || cells[6] || !taskPattern.test(cells[1]) || cells.slice(2, 6).some(cell => !cell)) {
      errors.push(`Malformed Task row: ${line}`);
      continue;
    }
    const [id, phase, state, prerequisites] = cells.slice(1, 5);
    if (tasks.has(id)) errors.push(`Duplicate Task: ${id}`);
    if (!states.has(state) || !phases.has(phase)) errors.push(`Invalid phase/status: ${id}: ${phase}/${state}`);
    if ((phase === 'Deferred') !== (state === 'Deferred')) errors.push(`Deferred phase/status mismatch: ${id}`);
    if (phase === 'Pre-release' && /Provider released/.test(prerequisites)) errors.push(`Pre-release Task ${id} waits for provider release`);
    tasks.set(id, {phase, state, deps: prerequisites.match(/E\d+-T\d+/g) || [], position: tasks.size});
  }
  if (!tasks.size) errors.push('No canonical Task DAG rows found');

  const currentE12Members = [...tasks]
    .filter(([id, task]) => id.startsWith('E12-') && !['Deferred', 'Retired'].includes(task.state))
    .map(([id]) => id);
  if (currentE12Members.length !== 1 || currentE12Members[0] !== 'E12-T1'
      || tasks.get('E12-T1')?.phase !== 'Pre-release' || tasks.get('E12-T1')?.state !== 'Completed') {
    errors.push('E12 must have exactly one current member: completed Pre-release Task E12-T1');
  }
  for (const id of ['E12-T2', 'E12-T3']) {
    const task = tasks.get(id);
    if (task?.phase !== 'Historical' || task?.state !== 'Retired') {
      errors.push(`${id} must remain Historical and Retired`);
    }
  }

  // The split preserves the original unstarted product allocations as history.
  // New product work uses E16 identities; retired IDs are never reactivated.
  for (let ordinal = 5; ordinal <= 20; ordinal += 1) {
    const id = `E15-T${ordinal}`;
    const task = tasks.get(id);
    if (task?.phase !== 'Historical' || task?.state !== 'Retired') {
      errors.push(`${id} must remain Historical and Retired after the E16 scope transfer`);
    }
  }

  // A topological Task order can still require leaving and re-entering an Epic.
  // Retired and deferred identities are not members of first-release execution.
  const epicBlocks = [];
  for (const [id, task] of tasks) {
    if (['Deferred', 'Retired'].includes(task.state)) continue;
    const epic = id.split('-')[0];
    if (epic === epicBlocks.at(-1)) continue;
    if (epicBlocks.includes(epic)) errors.push(`First-release Epic ${epic} is interleaved across Task blocks`);
    epicBlocks.push(epic);
  }
  const epicSummaries = [...roadmap.matchAll(epicSummaryPattern)];
  const summaryRows = new Set(epicSummaries.map(match => match[0]));
  for (const line of roadmap.split('\n')) {
    if (/^\|\s*E\d+\b(?!-)/.test(line) && !summaryRows.has(line)) errors.push(`Malformed Epic row: ${line}`);
  }
  const summaryIds = epicSummaries.map(match => match[1]);
  if (summaryIds.length !== new Set(summaryIds).size) errors.push('Duplicate Epic summary row');
  for (const [, epic, state, , dossier] of epicSummaries) {
    if (!states.has(state.trim())) errors.push(`Invalid Epic summary status: ${epic}: ${state.trim()}`);
    if (![...tasks.keys()].some(id => id.startsWith(`${epic}-`))) errors.push(`Epic summary ${epic} has no Task rows`);
    // E18..E33 are the cockpit Epics registered on 2026-11-29, numbered in
    // Initiative execution order (D46). An Epic registered later declares
    // its own dossier, so only a link is required.
    const epicNumber = Number(epic.slice(1));
    const expectedDossier = ['E15', 'E17', 'E16'].includes(epic)
      ? '[Rebuild](todo/GUL-REBUILD.md)'
      : epicNumber > 33
        ? null
        : epicNumber >= 18
          ? '[Cockpit](todo/GUL-COCKPIT.md)'
          : '[Shared](todo/GUL-CONSUMER-REBASELINE.md)';
    if (['Planned', 'In Progress', 'In Review'].includes(state.trim())) {
      if (expectedDossier === null) {
        if (!/^\[[^\]]+\]\(todo\/[^)\s]+\.md\)$/.test(dossier.trim())) {
          errors.push(`Pending Epic ${epic} must retain its implementation dossier link`);
        }
      } else if (dossier.trim() !== expectedDossier) {
        errors.push(`Pending Epic ${epic} must retain its implementation dossier link: ${expectedDossier}`);
      }
    }
  }
  const releaseSummaryOrder = summaryIds.filter(epic => epicBlocks.includes(epic));
  if (releaseSummaryOrder.join(',') !== epicBlocks.join(',')) {
    errors.push(`Epic summary order must match first-release Task blocks: ${epicBlocks.join(', ')}`);
  }

  const active = [...tasks].filter(([, task]) => ['In Progress', 'In Review'].includes(task.state));
  if (active.length > 1) errors.push(`Multiple active Tasks: ${active.map(([id]) => id).join(', ')}`);
  const activeHeaders = [...roadmap.matchAll(/^\| Active Task \| ([^|]+) \|$/gm)].map(match => match[1].trim());
  const expectedActive = active.length === 1 ? active[0][0] : 'None';
  if (activeHeaders.length !== 1 || activeHeaders[0] !== expectedActive) {
    errors.push(`Active Task header must be exactly ${expectedActive}; found ${activeHeaders.length === 1 ? activeHeaders[0] : `${activeHeaders.length} headers`}`);
  }

  if (!active.length) {
    const nextEligible = [...tasks].find(([, task]) => task.state === 'Planned'
      && task.deps.every(dependency => tasks.get(dependency)?.state === 'Completed'))?.[0];
    const nextHeaders = [...roadmap.matchAll(/^\| Next \| ([^|]+) \|$/gm)].map(match => match[1].trim());
    if (nextEligible && (nextHeaders.length !== 1 || !new RegExp(`\\b${nextEligible}\\b`).test(nextHeaders[0]))) {
      errors.push(`Next header must identify first eligible Task ${nextEligible}`);
    }
  }

  const e12State = epicSummaries.find(match => match[1] === 'E12')?.[2].trim();
  const e1State = epicSummaries.find(match => match[1] === 'E1')?.[2].trim();
  const currentSnapshot = section(architecture, '## 19. Current snapshot', '### 19.1 ', errors);
  if (e12State === 'Completed' && !currentSnapshot.includes('E12 is `Completed`')) {
    errors.push('Architecture current snapshot must identify E12 as Completed');
  }
  if (e1State && !currentSnapshot.includes(`E1 is \`${e1State}\``)) {
    errors.push(`Architecture current snapshot must identify E1 as ${e1State}`);
  }
  if (tasks.get('E1-T1')?.state === 'Completed' && !currentSnapshot.includes('E1-T1 is `Completed`')) {
    errors.push('Architecture current snapshot must identify E1-T1 as Completed');
  }
  const currentTopology = section(architecture, '### 19.4 ', '### 19.5 ', errors);
  for (const [boundary, sentence] of [
    ['Dolgorae v2 manager and engine', 'Production commands assemble the Dolgorae v2 manager and engine.'],
    ['verified Dolgorae v2 socket transport', "The engine uses the daemon's verified local Unix domain socket over HTTP/1.1 with JSON, SSE and binary artifact bodies."],
    ['Gul-owned SQLite v23 database', 'The shared host opens the Gul-owned SQLite v23 database.'],
    ['authenticated Gul ConnectRPC mounting', 'Gul ConnectRPC services are generated and mounted behind the shared authentication boundary.'],
  ]) {
    if (!currentTopology.split('\n').includes(sentence)) errors.push(`Architecture §19.4 is missing the ${boundary} boundary`);
  }
  if (tasks.get('E1-T2')?.state === 'Completed') {
    const architectureCommands = section(architecture, '### 17.1 ', '## 18.', errors);
    const memoCommands = section(documents.get('implementation-memo.md'), '## 10.', '## 11.', errors);
    for (const boundary of [
      'One checked React bundle and shared browser/shell asset delivery exist.',
    ]) {
      if (!currentTopology.includes(boundary)) {
        errors.push(`E1-T2 shared-bundle boundary is missing: ${boundary}`);
      }
    }
    if (tasks.get('E1-T5')?.state === 'Planned') {
      if (!architecture.includes('No Wails host exists.')) errors.push('Architecture must retain the pre-E1-T5 Wails absence boundary');
    } else if (!architecture.includes(tasks.get('E8-T3')?.state === 'Planned' ? 'An isolated Wails shell foundation reuses the shared core and checked bundle; authenticated attach is not enabled.' : 'The Wails shell uses the shared authenticated HTTPS host and verified attachment.')) {
      errors.push('Architecture must distinguish the isolated Wails shell from authenticated attach');
    }
    if (tasks.get('E1-T5')?.state !== 'Planned' && !documents.get('required-specs.md').includes(tasks.get('E8-T3')?.state === 'Planned' ? 'The Wails shell has no authenticated attach.' : 'the E8-T3 host provides verified authenticated Wails attachment;')) {
      errors.push('Required Specifications must distinguish the E1-T5 shell foundation from E8-T3 authenticated attachment');
    }
    if (!documents.get('required-specs.md').includes('not partial promotion of E14-owned REQ-HOST-001/002')) {
      errors.push('E1-T2 requirement non-promotion boundary is missing from Required Specifications');
    }
    const frontendCommandSequence = '`generate-frontend`, `frontend-check`';
    if (!architectureCommands.includes(frontendCommandSequence)) errors.push('Architecture command facade is missing generate-frontend/frontend-check');
    if (!memoCommands.includes(frontendCommandSequence)) errors.push('Implementation memo command contract is missing generate-frontend/frontend-check');
    if (!memoCommands.includes('frontend bundle drift')) {
      errors.push('Implementation memo test-int contract is missing frontend bundle drift');
    }
  } else if (!architecture.includes('No Wails host or frontend exists.')) {
    errors.push('Architecture must retain the pre-E1-T2 frontend absence boundary');
  }
  if (tasks.get('E1-T3')?.state !== 'Planned') {
    const architectureCommands = section(architecture, '### 17.1 ', '## 18.', errors);
    const memoCommands = section(documents.get('implementation-memo.md'), '## 10.', '## 11.', errors);
    const apiCommands = '`generate-api`, `api-check`';
    if (!architectureCommands.includes(apiCommands)) errors.push('Architecture command facade is missing generate-api/api-check');
    if (!memoCommands.includes(apiCommands)) errors.push('Implementation memo command contract is missing generate-api/api-check');
  }

  const registry = parseRegistry(registryRaw, errors, 'Task identity registry');
  const evidence = options.gitEvidence || readGitEvidence(root, options.gitRunner);
  errors.push(...(evidence.errors || []));
  warnings.push(...(evidence.warnings || []));
  let baseline = new Map();
  if (evidence.baselineRegistry) baseline = parseRegistry(evidence.baselineRegistry, errors, 'Committed Task identity registry');
  const historicalIds = new Set();
  for (const historicalRoadmap of evidence.historicalRoadmaps || []) {
    for (const id of extractAllocatedTaskIds(historicalRoadmap)) historicalIds.add(id);
  }
  if (evidence.mode === 'git' && (evidence.historicalRoadmaps || []).length && !historicalIds.size) {
    errors.push('Committed roadmap history contains no Task identities');
  }
  for (const [id, presence] of baseline) {
    if (!registry.has(id)) errors.push(`Committed Task identity was deleted: ${id}`);
    else if (registry.get(id) !== presence) errors.push(`Committed Task identity was changed: ${id}: ${presence} -> ${registry.get(id)}`);
  }
  const hasAllocationEvidence = evidence.mode === 'git';
  for (const id of historicalIds) if (!registry.has(id)) errors.push(`Historical Task identity is not registered: ${id}`);
  for (const [id, presence] of registry) {
    if (presence === 'required' && !tasks.has(id)) errors.push(`Required permanent Task row is missing: ${id}`);
    if (presence === 'reserved' && tasks.has(id)) errors.push(`Reserved Task identity appears in the executable DAG: ${id}`);
    if (presence === 'reserved' && hasAllocationEvidence && !baseline.has(id) && !historicalIds.has(id)) errors.push(`Reserved Task identity has no committed allocation evidence: ${id}`);
  }
  for (const id of tasks.keys()) if (!registry.has(id)) errors.push(`Roadmap Task identity is not registered: ${id}`);

  for (const [id, task] of tasks) {
    for (const dep of task.deps) {
      if (registry.get(dep) === 'reserved') {
        errors.push(`${id} depends on reserved ${dep}`);
        continue;
      }
      const parent = tasks.get(dep);
      if (!parent) {
        errors.push(`${id} depends on missing ${dep}`);
        continue;
      }
      if (parent.state === 'Retired') errors.push(`${id} depends on retired ${dep}`);
      if (task.phase !== 'Deferred' && parent.state === 'Deferred') errors.push(`Required Task ${id} depends on deferred ${dep}`);
      if (task.phase === 'Pre-release' && parent.phase === 'Post-release') errors.push(`Pre-release Task ${id} depends on post-release ${dep}`);
      if (parent.position >= task.position) errors.push(`${id} is ordered before prerequisite ${dep}`);
    }
  }
  const visited = new Set();
  const visiting = new Set();
  function visit(id) {
    if (visiting.has(id)) {
      errors.push(`Task dependency cycle at ${id}`);
      return;
    }
    if (visited.has(id)) return;
    visiting.add(id);
    for (const dep of tasks.get(id).deps) if (tasks.has(dep)) visit(dep);
    visiting.delete(id);
    visited.add(id);
  }
  for (const id of tasks.keys()) visit(id);

  const spec = documents.get('required-specs.md');
  const current = section(spec, '### 5.1 ', '## 6.', errors);
  const deferred = section(spec, '## 6. Deferred State ledger', '## 7.', errors);
  const requirementPattern = /^\| (REQ-[A-Z0-9-]+) \|/;
  const requirementIds = ledger => requirementTableLines(ledger).map(line => line.match(requirementPattern)?.[1]).filter(Boolean);
  const currentIds = requirementIds(current);
  const deferredIds = requirementIds(deferred);
  const requirementOwners = new Map();
  for (const [label, ids] of [['active', currentIds], ['deferred', deferredIds]]) {
    if (!ids.length || ids.length !== new Set(ids).size) errors.push(`Missing or duplicate ${label} requirement definitions`);
  }
  for (const id of currentIds) if (deferredIds.includes(id)) errors.push(`Requirement is both active and deferred: ${id}`);
  const deferredOwners = new Set([...roadmap.matchAll(/^\| (Deferred-[A-Za-z0-9-]+) \| Deferred \|/gm)].map(match => match[1]));
  for (const [ledger, isDeferred] of [[current, false], [deferred, true]]) {
    for (const line of requirementTableLines(ledger)) {
      const cells = line.split('|').map(cell => cell.trim());
      if (cells.length < 4 || !/^REQ-[A-Z0-9-]+$/.test(cells[1])) continue;
      const owner = cells[cells.length - 2];
      requirementOwners.set(cells[1], owner);
      const task = tasks.get(owner);
      if (!task && !(isDeferred && deferredOwners.has(owner))) errors.push(`${cells[1]} has unknown owner ${owner}`);
      if (task && !isDeferred && ['Deferred', 'Retired'].includes(task.state)) errors.push(`Active requirement ${cells[1]} has non-release owner ${owner}`);
    }
  }
  const acceptedState = section(spec, '## 7. Current State ledger', '## 8.', errors);
  for (const id of requirementIds(acceptedState)) {
    const owner = requirementOwners.get(id);
    if (!owner) {
      errors.push(`Accepted Current State requirement ${id} has no active requirement owner`);
    } else if (tasks.get(owner)?.state !== 'Completed') {
      errors.push(`Accepted Current State requirement ${id} has incomplete owner ${owner}`);
    }
  }

  const adrs = documents.get('architecture-decision-records.md');
  const index = new Set([...adrs.matchAll(/^\| (ADR-\d{4}) \|/gm)].map(match => match[1]));
  const bodies = [...adrs.matchAll(/^### (ADR-\d{4}):/gm)].map(match => match[1]);
  const bodySet = new Set(bodies);
  if (bodies.length !== bodySet.size || index.size !== bodySet.size || [...index].some(id => !bodySet.has(id))) errors.push('ADR index/body mismatch or duplicate');

  const files = documentNames.map(name => path.join(root, 'docs', name));
  const todoRoot = path.join(root, 'docs', 'todo');
  if (fs.existsSync(todoRoot)) for (const name of fs.readdirSync(todoRoot)) if (name.endsWith('.md')) files.push(path.join(todoRoot, name));
  for (const file of files) {
    const text = fs.readFileSync(file, 'utf8');
    for (const [, destination] of text.matchAll(/\[[^\]]*\]\(([^)\s]+)\)/g)) {
      if (/^[a-z][a-z0-9+.-]*:/i.test(destination) || destination.startsWith('#')) continue;
      const target = decodeURIComponent(destination.split('#')[0]);
      if (target && !fs.existsSync(path.resolve(path.dirname(file), target))) errors.push(`Missing link in ${path.relative(root, file)}: ${destination}`);
    }
  }

  if (options.releaseReadiness) errors.push(...validateReleaseReadiness(root, spec, roadmap).errors);

  const requiredCount = [...tasks.values()].filter(task => !['Deferred', 'Retired'].includes(task.state)).length;
  const deferredCount = [...tasks.values()].filter(task => task.state === 'Deferred').length;
  const reservedCount = [...registry.values()].filter(presence => presence === 'reserved').length;
  return {
    errors,
    warnings,
    summary: `${requiredCount} executable Tasks, ${deferredCount} deferred, ${active.length} active, ${currentIds.length} active requirements, ${deferredIds.length} deferred requirements, ${index.size} ADRs, ${registry.size} permanent Task IDs (${reservedCount} reserved); DAG, Epic blocks/order, phases, owners, identities, and links valid; ${evidence.mode === 'source-export' ? 'historical nondeletion unverified' : 'committed identity history verified'}`,
  };
}

function runCli() {
  const root = process.argv[2];
  if (!root || process.argv.length > 4 || (process.argv[3] && process.argv[3] !== '--release-readiness')) {
    console.error('Usage: node scripts/check-sot.mjs <repository-root> [--release-readiness]');
    process.exit(2);
  }
  const result = validateRepository(path.resolve(root), {releaseReadiness: process.argv[3] === '--release-readiness'});
  if (result.errors.length) {
    console.error(`SOT checks failed:\n${result.errors.map(error => `- ${error}`).join('\n')}`);
    process.exit(1);
  }
  for (const warning of result.warnings) console.warn(`SOT check warning: ${warning}`);
  console.log(`SOT checks passed${process.argv[3] ? ' (recorded release prerequisites only; final gates and authorization remain separate)' : ''}: ${result.summary}`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) runCli();
