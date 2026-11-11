export type DiffKind = "equal" | "remove" | "add";
export type DiffPart = {kind: DiffKind; text: string; coarse?: boolean};
export type DiffRow = DiffPart & {oldLine?: number; newLine?: number; words?: DiffPart[]};

// Bound the LCS table, including for mostly different large files. A coarse
// replacement is still an exact diff; it never omits source text.
export function sequenceDiff(before: readonly string[], after: readonly string[], budget = 1_000_000): DiffPart[] {
  let start = 0;
  while (start < before.length && start < after.length && before[start] === after[start]) start++;
  let oldEnd = before.length, newEnd = after.length;
  while (oldEnd > start && newEnd > start && before[oldEnd - 1] === after[newEnd - 1]) {oldEnd--; newEnd--;}
  const out: DiffPart[] = before.slice(0, start).map(text => ({kind: "equal", text}));
  const n = oldEnd - start, m = newEnd - start;
  if ((n + 1) * (m + 1) <= budget) {
    const width = m + 1;
    const table = new Uint32Array((n + 1) * width);
    for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) {
      table[i * width + j] = before[start + i] === after[start + j] ? table[(i + 1) * width + j + 1]! + 1 : Math.max(table[(i + 1) * width + j]!, table[i * width + j + 1]!);
    }
    let i = 0, j = 0;
    while (i < n || j < m) {
      if (i < n && j < m && before[start + i] === after[start + j]) {out.push({kind: "equal", text: before[start + i]!}); i++; j++;}
      else if (i < n && (j === m || table[(i + 1) * width + j]! >= table[i * width + j + 1]!)) out.push({kind: "remove", text: before[start + i++]!});
      else out.push({kind: "add", text: after[start + j++]!});
    }
  } else {
    for (const text of before.slice(start, oldEnd)) out.push({kind: "remove", text, coarse: true});
    for (const text of after.slice(start, newEnd)) out.push({kind: "add", text, coarse: true});
  }
  for (const text of before.slice(oldEnd)) out.push({kind: "equal", text});
  return out;
}

const lines = (text: string) => text.match(/[^\n]*\n|[^\n]+$/g) ?? [];
const words = (text: string) => text.match(/\s+|[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu) ?? [];

export function textDiff(before: string, after: string): DiffRow[] {
  const parts = sequenceDiff(lines(before), lines(after));
  const rows: DiffRow[] = [];
  let oldLine = 1, newLine = 1;
  for (const part of parts) rows.push({...part, ...(part.kind !== "add" ? {oldLine: oldLine++} : {}), ...(part.kind !== "remove" ? {newLine: newLine++} : {})});
  for (let i = 0; i < rows.length;) {
    if (rows[i]!.kind === "equal") {i++; continue;}
    let end = i;
    while (end < rows.length && rows[end]!.kind !== "equal") end++;
    const removed = rows.slice(i, end).filter(row => row.kind === "remove");
    const added = rows.slice(i, end).filter(row => row.kind === "add");
    for (let j = 0; j < Math.min(removed.length, added.length); j++) {
      const wordDiff = sequenceDiff(words(removed[j]!.text), words(added[j]!.text), 40_000);
      removed[j]!.words = wordDiff.filter(part => part.kind !== "add");
      added[j]!.words = wordDiff.filter(part => part.kind !== "remove");
    }
    i = end;
  }
  return rows;
}

export function pairRows(rows: readonly DiffRow[]): {before?: DiffRow; after?: DiffRow}[] {
  const pairs: {before?: DiffRow; after?: DiffRow}[] = [];
  for (let i = 0; i < rows.length;) {
    const row = rows[i]!;
    if (row.kind === "equal") {pairs.push({before: row, after: row}); i++; continue;}
    let end = i;
    while (end < rows.length && rows[end]!.kind !== "equal") end++;
    const before = rows.slice(i, end).filter(row => row.kind === "remove");
    const after = rows.slice(i, end).filter(row => row.kind === "add");
    for (let j = 0; j < Math.max(before.length, after.length); j++) pairs.push({...(before[j] ? {before: before[j]} : {}), ...(after[j] ? {after: after[j]} : {})});
    i = end;
  }
  return pairs;
}
