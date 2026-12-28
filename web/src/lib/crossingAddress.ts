// The former addresses of a consumer group read on one topic (/g/G/t/T): the question is now the page of the group, filtered on
// that topic. Pure: what the address asked, and the query that asks it there. The rules of the type of the group are the page's.

/** The sub-views of the former lag pane that were drawings in time. */
const IN_TIME = ['time', 'curves', 'heatmap'];

/** The query of the page of the group, from the topic and the query of a former address. */
export function crossingAddress(topic: string, query: URLSearchParams): Record<string, string | undefined> {
  const [view, sub] = [query.get('view'), query.get('sub')];
  const [member, skip] = [query.get('member'), query.get('skip')];
  const lu = `topic:${topic}`;
  const place = ((): Record<string, string | undefined> => {
    if (member !== null) return { view: 'topics', form: 'table', lu: `member:${member}` };
    if (skip !== null) return { view: 'topics', skip: skip.split(',').map((p) => `${topic}/${p}`).join(','), lu };
    switch (view) {
      case null:
      case 'tiles':
      case 'time':
      case 'topics':
        if (sub === 'messages') return { view: 'topics', form: 'table', lu };
        if (sub === 'flow') return { view: 'description', lu };
        // No choice: the partition of the topic the closest to a loss is the one to open.
        if (sub === 'retention') return { view: 'topics', sub: 'retention' };
        return view === 'topics' && sub !== null && IN_TIME.includes(sub) ? { lu } : { view: 'topics', lu };
      case 'partitions':
        return { view: 'topics', form: 'table', lu };
      case 'flow':
        return { view: 'description', lu };
      case 'retention':
        return { view: 'topics', sub: 'retention' };
      case 'rebalances':
      case 'activity':
        return { view: 'activity', lu };
      case 'members':
      case 'messages':
        return { view: 'members', lu };
      case 'access':
        return { view: 'access', lu };
      default:
        return { lu };
    }
  })();
  const kept = Object.fromEntries(['at', 'win', 'plan', 'rb', 'hl'].flatMap((k) => (query.has(k) ? [[k, query.get(k)!]] : [])));
  return { ...kept, q: topic, ...place };
}
