// What the side column says of an object that is not there: « What to do » is never empty, it opens the list.
import type { Etat } from './frame.svelte';
import { t } from './i18n';

export const absentState = (list: string): Etat => ({
  niveau: 'mute',
  texte: t('absent.state'),
  conseils: [{ texte: t('absent.todo'), href: list, lien: t('absent.list') }],
});
