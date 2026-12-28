// Whether the joined line of a head (the verdict, then five figures at most: `components/frame/Indicators.svelte`) holds in a width with
// nothing cut. Pure but for the measure of a text. A screen that has shorter words takes them when this says no.
import type { Indicateur, Verdict } from '../components/frame/Indicators.svelte';
import { textWidth } from './fitText.ts';

/** The sizes of `Indicators.svelte`: `--t4` for a figure, `--t2` under it; `--s3` and `--s4` around, with the edges. */
const BIG = '600 18px sans-serif';
const SMALL = '13px sans-serif';
const VERDICT = 5 + 12 + 16;
const FIGURE = 1 + 12 + 12;
const EDGES = 2;

export function lineFits(verdict: Verdict, items: Pick<Indicateur, 'valeur' | 'libelle' | 'unite' | 'tendance' | 'indisponible'>[], width: number): boolean {
  const widest = (big: string, small: string) => Math.ceil(Math.max(textWidth(big, BIG), textWidth(small, SMALL)));
  const head = VERDICT + widest(verdict.nom, verdict.texte);
  const five = items.slice(0, 5);
  const figures = five.reduce((a, it) => a + FIGURE + widest(`${it.indisponible ? '—' : it.valeur}${it.unite ? ` ${it.unite}` : ''}${it.tendance ? ' ↑' : ''}`, it.libelle), 0);
  // The verdict never takes more than its share of the line.
  return head <= width * (five.length <= 2 ? 0.62 : 0.45) && EDGES + head + figures <= width;
}
