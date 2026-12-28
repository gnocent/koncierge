// The address of the tab Settings of a broker. Pure: no DOM, no router.
export interface Address {
  /** « What differs » when `view` is absent. */
  view: 'gaps' | 'all';
  /** The setting chosen; null: the screen chooses. */
  lu: string | null;
  /** The word and the domain of « All ». */
  q: string;
  dom: string | null;
}

export function readAddress(query: URLSearchParams): Address {
  const all = query.get('view') === 'all';
  return { view: all ? 'all' : 'gaps', lu: query.get('lu') || null, q: all ? (query.get('q') ?? '') : '', dom: all ? query.get('dom') || null : null };
}
