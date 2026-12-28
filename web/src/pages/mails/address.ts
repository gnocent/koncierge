// What the address of the mails says. Pure. The link parameters of a draft (`cluster object episode team at`) are read by the draft itself.

export type MailSpan = '24h' | '7d' | '30d';
export const SPANS: Record<MailSpan, number> = { '24h': 86_400_000, '7d': 7 * 86_400_000, '30d': 30 * 86_400_000 };

export interface Address {
  /** Without a parameter: what was sent. */
  tab: 'sent' | 'draft';
  /** The draft in hand. */
  draft?: number;
  /** The mail of the journal chosen. */
  id?: number;
  by: 'to' | 'genre';
  table: boolean;
  span: MailSpan;
  /** The line opened. */
  channel?: string;
}

/** A positive whole number, `undefined` for anything else. */
function num(v: string | null): number | undefined {
  const n = Number(v);
  return v && Number.isInteger(n) && n > 0 ? n : undefined;
}

export function readAddress(query: URLSearchParams): Address {
  const tab = query.get('tab');
  // `draft=` and `tpl=` are the old addresses of the draft, which had no `tab`.
  const draft = tab === 'draft' || (tab !== 'sent' && (query.has('draft') || !!query.get('tpl')));
  const span = query.get('span');
  const out: Address = {
    tab: draft ? 'draft' : 'sent',
    by: query.get('by') === 'genre' ? 'genre' : 'to',
    table: query.get('as') === 'table',
    span: span === '24h' || span === '30d' ? span : '7d',
  };
  const id = num(query.get('id'));
  const asked = num(query.get('draft'));
  const channel = query.get('ch');
  if (draft && asked) out.draft = asked;
  if (!draft && id) out.id = id;
  if (!draft && channel) out.channel = channel;
  return out;
}
