// The addresses of the former list of consumer groups, written as those of this one. Pure.

/** The parameters that nothing reads any more. */
const GONE = ['color', 'group_by', 'tsort', 'side', 'pick'];

/** What to change in the address, `null` for what leaves it; `null` when nothing is to change. */
export function translate(query: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  const as = query.get('as');
  if (['read', 'lag'].includes(query.get('by') ?? '')) out.by = null;
  if (query.has('sort') && as !== 'table') out.as = 'table';
  else if (as === 'time' || as === 'topology') {
    out.as = null;
    if (as === 'topology') out.by = query.get('side') === 'brokers' ? 'broker' : 'host';
  }
  const pick = query.get('pick');
  if (pick) out.lu = `${query.get('side') === 'brokers' ? 'broker' : 'host'}:${pick}`;
  for (const p of GONE) if (query.has(p)) out[p] = null;
  return Object.keys(out).length ? out : null;
}
