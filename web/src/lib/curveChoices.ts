// The blocks of the three settings of a curve (comparison, usual band, marks) and what a click on one writes in the address: the same
// under a curve and in the control of the foot.
import type { Choice } from '../components/Blocks.svelte';
import { COMPARES } from './curveCompare';
import type { Why } from './curveFoot.svelte';
import { t, type Key } from './i18n';
import { MARKS_SCOPES, type MarksScope } from './marks';
import { router } from './router.svelte';
import type { NoBand } from './usualBand';

export const compareChoices = (off: Partial<Record<(typeof COMPARES)[number], Why>>): Choice<string>[] => [
  { value: 'none', text: t('curve.cmp.none') },
  ...COMPARES.map((c) => {
    const why = off[c];
    return { value: c, text: t(`curve.cmp.${c}`), tag: why ? t(`curve.cmp.off.${why}`) : undefined, off: !!why, why: why ? t(`curve.cmp.why.${why}`) : undefined };
  }),
];
export const pickCompare = (v: string) => router.set({ cmp: v === 'none' ? null : v });

export const usualChoices = (off: boolean, why?: NoBand | 'absent'): Choice<string>[] => [
  { value: 'none', text: t('curve.usual.none') },
  { value: 'band', text: t('curve.usual.band'), tag: why ? t(`curve.usual.off.${why}`) : undefined, off, why: why ? t(`curve.usual.why.${why}`) : undefined },
];
export const pickUsual = (v: string) => router.set({ usual: v === 'band' ? 'band' : null });

export const marksChoices = (): Choice<MarksScope>[] => MARKS_SCOPES.map((s) => ({ value: s, text: t(`marks.${s}` as Key) }));
