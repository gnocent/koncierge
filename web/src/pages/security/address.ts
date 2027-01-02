// The addresses of the security screens. Pure: what an older address says is rewritten once, when the screen opens.

/** What to change in the address (`null` removes a parameter), for `router.set`; `null` when it stands as it is. */
export function securityAddress(query: URLSearchParams): Record<string, string | null> | null {
  const change: Record<string, string | null> = {};
  const tab = query.get('tab');
  const acls = tab !== 'users' && tab !== 'quotas';
  let as = query.get('as');
  let open = query.get('open');
  if (open?.startsWith('l:')) {
    // A ribbon led from an account to an operation: the account is what it showed.
    const from = open.slice(2).split('|')[0];
    open = from.startsWith('p:') && from !== 'p:others' ? from : null;
    change.open = open;
  } else if (open === 'p:others' || /^r:[^:]+:named$/.test(open ?? '')) {
    open = null;
    change.open = null;
  }
  if (as === 'draw') change.as = null;
  if (tab === 'users' && query.get('sort') === 'iterations' && as !== 'table') change.as = as = 'table';
  // The table of the ACLs is by account, or keeps the axis by team; an account is chosen among the accounts.
  const by = query.get('by');
  if (acls && by !== 'account' && (as === 'table' ? by !== 'team' : open === 'who' || open?.startsWith('p:'))) change.by = 'account';
  if (query.has('offset')) change.offset = null;
  return Object.keys(change).length ? change : null;
}
