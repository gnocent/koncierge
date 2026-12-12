// v34 P6 w3: what the before / after says of itself, as a pure function (no clock, no format, no store). The text comes through `say`
// (the page gives `t` or `tn`); the keys are `compare.state.*` and `compare.advice.*` of `lib/i18n/home.ts`.
import type { Etat, Niveau } from '../frame.svelte';
import type { Say } from './state';

type Advice = NonNullable<Etat['conseils']>[number];

/** A broker present at the first date and absent at the second, with what it held. */
export interface LeftBroker {
  id: number;
  rack?: string;
  replicas: number;
  leaders: number;
}

export interface CompareFacts {
  /** The first date does not precede the second. */
  order: boolean;
  /** The history holds no reading at one of the dates. */
  noCapture: boolean;
  /** Nothing changed between the dates. */
  empty: boolean;
  /** Brokers gone (the first ones are named). */
  left: LeftBroker[];
  /** Partitions without a leader, and under min.insync.replicas, at the second date (sum of the brokers gone). */
  offline: number;
  underMin: number;
  /** The source does not answer: the brokers that are mute, and when the « after » values were read (formatted). */
  mute?: { ids: number[]; at: string };
}

const NAMED = 3;

export function compareState(f: CompareFacts, say: Say): Etat {
  if (f.order) return { niveau: 'mute', texte: say('compare.state.order'), conseils: [{ texte: say('compare.advice.order'), texteTestid: 'compare-advice-order' }] };
  if (f.noCapture) return { niveau: 'mute', texte: say('compare.state.noCapture'), conseils: [{ texte: say('compare.advice.noCapture'), texteTestid: 'compare-advice-nocapture' }] };
  const conseils: Advice[] = [];
  if (f.mute) {
    conseils.push({ texte: say('compare.advice.mute', { at: f.mute.at }), texteTestid: 'compare-advice-mute' });
    conseils.push({ texte: say('compare.advice.muteBrokers', { ids: f.mute.ids.join(', '), n: f.mute.ids.length }, f.mute.ids.length), texteTestid: 'compare-advice-mute-brokers' });
  }
  for (const b of f.left.slice(0, NAMED)) {
    conseils.push({ texte: say(b.rack ? 'compare.advice.leftRack' : 'compare.advice.left', { id: b.id, rack: b.rack ?? '', replicas: b.replicas, leaders: b.leaders }), texteTestid: `compare-advice-left-${b.id}` });
  }
  if (f.left.length > NAMED) conseils.push({ texte: say('compare.advice.leftMore', { n: f.left.length - NAMED }, f.left.length - NAMED) });
  if (f.underMin) conseils.push({ texte: say('compare.advice.underMin', { n: f.underMin }, f.underMin), texteTestid: 'compare-advice-undermin' });
  if (f.empty && !f.left.length) {
    conseils.push({ texte: say('compare.advice.same'), texteTestid: 'compare-advice-same' }, { texte: say('compare.advice.widen') });
    return { niveau: f.mute ? 'mute' : 'ok', texte: f.mute ? say('compare.state.mute', { at: f.mute.at }) : say('compare.state.same'), conseils };
  }
  if (!f.left.length) conseils.push({ texte: say('compare.advice.noneLeft'), texteTestid: 'compare-advice-none-left' }, { texte: say('compare.advice.moves') });
  const niveau: Niveau = f.mute ? 'mute' : f.left.length ? 'bad' : 'ok';
  const texte = f.mute
    ? say('compare.state.mute', { at: f.mute.at })
    : f.left.length
      ? f.offline
        ? say('compare.state.leftOffline', { n: f.left.length, off: f.offline }, f.left.length)
        : say('compare.state.left', { n: f.left.length }, f.left.length)
      : say('compare.state.changed');
  return { niveau, texte, conseils };
}
