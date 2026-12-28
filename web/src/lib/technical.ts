/** What a count of topics says apart from the technical ones (Kafka, Streams, Connect, registry): the same number as the list of the topics, and the phrase that tells the rest. */
export interface TopicsOf {
  /** The topics of the applications: the topics minus the technical ones. */
  n: number;
  /** « 12 topics and 2 technical (…) », absent when none is technical. */
  tip?: string;
}

type Tn = (key: any, n: number, vars?: Record<string, string | number>) => string;

/** `say` writes a number as the interface does (thousands separator); it is passed with `tn`, which is what asks for the phrase. */
export function topicsOf(topics: number, technical = 0, tn?: Tn, say: (n: number) => string = String): TopicsOf {
  const n = Math.max(0, topics - technical);
  return tn && technical > 0 ? { n, tip: tn('tech.tip', technical, { topics: tn('ov.topics.n', n, { n: say(n) }), n: say(technical) }) } : { n };
}

/** The topics of an object (a family, a team): all of them, as the list of its topics shows them; the bubble tells how many are technical. */
export function topicsAll(topics: number, technical = 0, tn?: Tn, say: (n: number) => string = String): TopicsOf {
  return tn && technical > 0 ? { n: topics, tip: tn('tech.in', technical, { n: say(technical) }) } : { n: topics };
}
