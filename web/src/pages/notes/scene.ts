// What the object of the note does, in one band: the consumer group and the topics it reads, or the topic and those who read it. The
// first is drawn, two at most; the rest is counted. Pure: no DOM.
export interface Band {
  /** Those drawn, two at most; with more than two, one and the count of the others. */
  shown: string[];
  more: number;
}

export function band(names: string[]): Band {
  return names.length > 2 ? { shown: names.slice(0, 1), more: names.length - 1 } : { shown: names, more: 0 };
}
