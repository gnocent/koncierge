// The one state of a topic as the server says it (schema TopicState): its word, its colour, its stroke and its rank. The only place of
// the front that says them. Pure: no Svelte, no DOM.
import type { Niveau } from './frame.svelte';

/** In the order that the server takes the first true one: the rank of a code is its place here. */
export const STATE_CODES = ['offline', 'under_min_isr', 'under_replicated', 'late', 'abandoned', 'watch', 'unmeasured', 'no_reader', 'ok'] as const;
export type TopicStateCode = (typeof STATE_CODES)[number];

/** Several codes share a word: a pill of the foot holds all of them. */
export type StateWord = 'offline' | 'underReplicated' | 'late' | 'watch' | 'unmeasured' | 'noReader' | 'ok';
/** The edge of a tile: a frank one for what is at fault, dashed without a reader, hatched without a measure. */
export type StateStroke = 'bad' | 'warn' | 'dashed' | 'hatched' | 'plain';

export const TOPIC_STATES: Record<TopicStateCode, { word: StateWord; niveau: Niveau; stroke: StateStroke }> = {
  offline: { word: 'offline', niveau: 'bad', stroke: 'bad' },
  under_min_isr: { word: 'underReplicated', niveau: 'bad', stroke: 'bad' },
  under_replicated: { word: 'underReplicated', niveau: 'warn', stroke: 'warn' },
  late: { word: 'late', niveau: 'bad', stroke: 'bad' },
  abandoned: { word: 'late', niveau: 'bad', stroke: 'bad' },
  watch: { word: 'watch', niveau: 'warn', stroke: 'warn' },
  unmeasured: { word: 'unmeasured', niveau: 'mute', stroke: 'hatched' },
  no_reader: { word: 'noReader', niveau: 'mute', stroke: 'dashed' },
  ok: { word: 'ok', niveau: 'ok', stroke: 'plain' },
};

export const RED_STATES: TopicStateCode[] = STATE_CODES.filter((c) => TOPIC_STATES[c].niveau === 'bad');

/** One pill for each word: its codes, their count, the stroke of the worst one present; none for what no topic is in, unless it is kept. */
export function statePills(counts: Partial<Record<TopicStateCode, number>>, on: readonly TopicStateCode[]) {
  return [...new Set(STATE_CODES.map((c) => TOPIC_STATES[c].word))]
    .map((word) => {
      const codes = STATE_CODES.filter((c) => TOPIC_STATES[c].word === word);
      const worst = codes.find((c) => counts[c]) ?? codes[0];
      return { word, codes, count: codes.reduce((a, c) => a + (counts[c] ?? 0), 0), stroke: TOPIC_STATES[worst].stroke, on: codes.every((c) => on.includes(c)) };
    })
    .filter((p) => p.count || p.on);
}

export const stateKey = (code: TopicStateCode) => `tboard.state.${TOPIC_STATES[code].word}` as const;
export const stateRank = (code: TopicStateCode): number => STATE_CODES.indexOf(code);
