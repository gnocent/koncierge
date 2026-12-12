// A line by line difference of two texts: the lines they share (the longest
// common subsequence of their lines) stay, the others are removed from the first
// or added by the second.

export type DiffKind = 'same' | 'add' | 'del';

export interface DiffLine {
  kind: DiffKind;
  text: string;
  /** Line numbers in the first and the second text; absent where the line is not. */
  from?: number;
  to?: number;
}

/** Past this many cells the middle of the texts is not matched line by line: it is replaced as a whole. */
const MAX_CELLS = 4_000_000;

export function lineDiff(a: string, b: string): DiffLine[] {
  const x = a.split('\n');
  const y = b.split('\n');
  const out: DiffLine[] = [];
  let start = 0;
  while (start < x.length && start < y.length && x[start] === y[start]) start++;
  let endX = x.length;
  let endY = y.length;
  while (endX > start && endY > start && x[endX - 1] === y[endY - 1]) {
    endX--;
    endY--;
  }
  for (let i = 0; i < start; i++) out.push({ kind: 'same', text: x[i], from: i + 1, to: i + 1 });

  const n = endX - start;
  const m = endY - start;
  if (n * m > MAX_CELLS) {
    for (let i = start; i < endX; i++) out.push({ kind: 'del', text: x[i], from: i + 1 });
    for (let j = start; j < endY; j++) out.push({ kind: 'add', text: y[j], to: j + 1 });
  } else {
    // lcs[i][j]: how many lines the tails x[start+i..] and y[start+j..] share.
    const w = m + 1;
    const lcs = new Uint32Array((n + 1) * w);
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        lcs[i * w + j] = x[start + i] === y[start + j] ? lcs[(i + 1) * w + j + 1] + 1 : Math.max(lcs[(i + 1) * w + j], lcs[i * w + j + 1]);
      }
    }
    let i = 0;
    let j = 0;
    while (i < n || j < m) {
      if (i < n && j < m && x[start + i] === y[start + j]) {
        out.push({ kind: 'same', text: x[start + i], from: start + i + 1, to: start + j + 1 });
        i++;
        j++;
      } else if (j < m && (i === n || lcs[i * w + j + 1] >= lcs[(i + 1) * w + j])) {
        out.push({ kind: 'add', text: y[start + j], to: start + j + 1 });
        j++;
      } else {
        out.push({ kind: 'del', text: x[start + i], from: start + i + 1 });
        i++;
      }
    }
  }
  for (let k = 0; k < x.length - endX; k++) out.push({ kind: 'same', text: x[endX + k], from: endX + k + 1, to: endY + k + 1 });
  return out;
}
