// The catch-up in words: one figure everywhere, the lag over what is read less what is produced (the server says it,
// `catchup` of a group, a node, a link, a family, a pair: CatchUp), with its base said beside it, over the window the
// speeds really are computed over. The delay (`delay`, the lag over the speed of reading) is another figure, the one the
// state of health rests on: it is never worded here.
import type { CatchUp } from './api';
import { catchWord, producedWords, readWords, windowWords, type RateWindow } from './flow';
import { duration } from './format';
import { t } from './i18n';

export { catchWord };

/** What a catch-up says of itself where there is room: the figure, its base, the hypothesis or the reason why there is none. */
export interface CatchView {
  state: CatchUp['state'];
  /** The figure: ≈ 14 min, does not catch up, up to date, or a dash. */
  word: string;
  /** The speeds that give it, at the current speed and over their window; empty when none is known. */
  base: string;
  /** The same, shorter, for a cell of a list. */
  baseShort: string;
  /** A group that does not catch up and has a usual speed: what it would take at that speed, a hypothesis, never given with an exact time. */
  hypothesis?: { tag: string; time: string; line: string; base: string; short: string };
  /** Why there is no figure (stopped, not measured), or no hypothesis; a sentence for a head, a few words for a cell. */
  note: string;
  noteShort: string;
}

export function catchView(c: CatchUp | undefined, over: RateWindow, beyondEnd = false): CatchView | undefined {
  if (!c) return undefined;
  const win = windowWords(over);
  const v: CatchView = { state: c.state, word: catchWord(c, beyondEnd), base: '', baseShort: '', note: '', noteShort: '' };
  if ((c.state === 'eta' || c.state === 'never' || c.state === 'keeping_pace') && c.read !== undefined && c.produced !== undefined) {
    // A group of several topics says it of the topic that decides, named; the sums are the slope's.
    const several = c.topic_read !== undefined && c.topic_produced !== undefined;
    const vars = { read: readWords(several ? c.topic_read! : c.read), produced: producedWords(several ? c.topic_produced! : c.produced), win };
    v.base = several && c.topic ? t('catchup.baseTopic', { topic: c.topic, ...vars }) : t('catchup.base', vars);
    // The short form carries no topic name: of a state other than `eta` (which names it beside), it is the figures of the whole group, as the columns say.
    v.baseShort = t('catchup.baseShort', several && c.state !== 'eta' ? { read: readWords(c.read), produced: producedWords(c.produced), win } : vars);
  }
  switch (c.state) {
    case 'never': {
      const h = c.hypothesis;
      if (!h) {
        v.note = t('catchup.noHabit');
        v.noteShort = t('catchup.noHabitShort');
        break;
      }
      // The usual speed is the one of the whole group: with several topics, the production is that of all of them, and the
      // base of the figure, which is of one topic, says which.
      const many = (h.topics ?? 1) > 1;
      const hypVars = { read: readWords(h.read_p95), produced: producedWords(h.produced), win, n: h.topics ?? 1 };
      const base = t(many ? 'catchup.hypBaseGroup' : 'catchup.hypBase', hypVars);
      const time = h.eta_ms ? t('catchup.about', { d: duration(h.eta_ms) }) : '';
      v.hypothesis = {
        tag: t('catchup.hypothesis'),
        time,
        line: time ? t('catchup.hypAt', { d: time }) : t('catchup.hypNever', { read: readWords(h.read_p95) }),
        base,
        short: time ? t('catchup.hypShort') : t('catchup.hypNever', { read: readWords(h.read_p95) }),
      };
      break;
    }
    case 'keeping_pace':
      // Within 5 % of what is produced: no time, no hypothesis; the base is said beside the word.
      v.note = t('catchup.keepingPaceNote');
      v.noteShort = t('catchup.keepingPaceShort');
      break;
    case 'stopped':
      v.word = '—';
      v.note = t('catchup.stopped');
      v.noteShort = t('catchup.stoppedShort');
      break;
    case 'unknown':
      v.word = '—';
      v.note = t('catchup.unknown');
      v.noteShort = t('catchup.unknownShort');
      break;
  }
  return v;
}
