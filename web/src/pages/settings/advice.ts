// The verdict of the settings screen and its « Que faire ? »: the first case that is true wins. Pure: the words are given.
import type { SettingsOverview } from '../../lib/settings';
import { defaultsAdvice } from './adviceDefaults.ts';
import { formAdvice } from './adviceForm.ts';
import { limitsAdvice } from './adviceLimits.ts';
import { pastAdvice } from './advicePast.ts';
import type { Words } from './facts';

export interface Advice {
  texte: string;
  /** The names the sentence says, in bold. */
  gras?: string[];
  href?: string;
  voir?: { more: string };
  texteTestid?: string;
  testid?: string;
  /** Commands to run on the server, written under the sentence. */
  commandes?: string[];
}

export interface State {
  niveau: 'ok' | 'warn' | 'bad' | 'mute';
  nom: string;
  texte: string;
  bulle?: string;
  conseils: Advice[];
}

/** One part's own case: what it says of the screen, or nothing. */
export type Piste = (o: SettingsOverview, say: Words, about?: About) => Omit<State, 'texte'> | null;

const RESTART = ['systemctl restart koncierge', 'docker restart koncierge'];

/** What the server saved and what it runs, in a few words; `when` says when the saved version was written. */
function versionLine(o: SettingsOverview, say: Words, when: string): string {
  const { saved, applied, fallback, version } = o;
  if (saved === 0) return say('settings.version.none');
  if (fallback?.current_refused) return fallback.degraded ? say('settings.version.degraded', { saved }) : say('settings.version.refused', { saved, applied: fallback.applied });
  if (applied === saved) return version ? say('settingsFrame.verdict.by', { n: saved, who: version.actor, when }) : say('settings.version.same', { n: saved });
  if (o.restart_required) return say('settingsFrame.verdict.waiting', { saved, applied: applied || '—' });
  if (o.pending.length === 0) return say('settings.version.sameText', { saved, applied });
  return say('settings.version.differ', { saved, applied: applied || '—' });
}

/** What the open section tells beside the overview. */
export interface About {
  /** The draft of the open section, when there is one. */
  draft?: { conflict: boolean; errors: number; weaker: boolean; how: 'hot' | 'partial' | 'restart' };
  /** The clusters of production written without a second agreement, when the clusters are open. */
  unguarded?: string[];
}

/** « a, b et c », three names at most, then how many more. */
function named(names: string[], say: Words, count: (key: 'settingsFrame.advice.more', n: number) => string): string {
  const all = names.length > 3 ? [...names.slice(0, 3), count('settingsFrame.advice.more', names.length - 3)] : names;
  return all.length > 1 ? `${all.slice(0, -1).join(', ')} ${say('settingsFrame.advice.and')} ${all[all.length - 1]}` : (all[0] ?? '');
}

export function advice(o: SettingsOverview, say: Words, when: string, about: About = {}, count: (key: 'settingsFrame.advice.more' | 'settingsFrame.advice.unguarded', n: number) => string = (key) => key): State {
  const texte = versionLine(o, say, when);
  const fallback = o.fallback;

  // 1. The start did not take what is saved, or the file alone is read.
  if (fallback?.degraded || fallback?.current_refused || o.masking_closed || o.from_yaml) {
    const mode = fallback?.degraded ? 'degraded' : fallback?.current_refused ? 'refused' : null;
    const nom = say(mode === 'degraded' ? 'settingsFrame.verdict.degraded' : mode ? 'settingsFrame.verdict.refused' : o.from_yaml ? 'settingsFrame.verdict.file' : 'settingsFrame.verdict.masking');
    const place = mode === 'refused' ? fallback!.refused.find((r) => r.section) : undefined;
    const conseil: Advice = { texte: mode ? say(`settings.fallback.${mode}.todo`) : say(o.from_yaml ? 'settings.fromYaml.body' : 'settings.maskingClosed') };
    if (place) {
      // The line is that of the current text only.
      const line = place.version === o.saved && place.line ? `&line=${place.line}` : '';
      conseil.href = `/settings?section=${encodeURIComponent(place.section!)}${line}`;
      const name = say(`settings.name.${place.section}` as Parameters<Words>[0]);
      conseil.voir = { more: line ? say('settings.fallback.go', { name, n: place.line! }) : say('settings.fallback.goSection', { name }) };
    } else if (mode === 'degraded') {
      conseil.href = '/settings?view=exchange';
      conseil.voir = { more: say('settings.view.exchange') };
    }
    return { niveau: 'bad', nom, texte, conseils: [conseil] };
  }

  // 2. The open draft, when it is held back.
  const draft = formAdvice(o, say, about);
  const unsaved = say('settingsFrame.draft.nothing');
  if (draft?.niveau === 'bad' || draft?.niveau === 'warn') return { ...draft, texte: unsaved };

  // 3. An application at once failed. Saving an unchanged text writes nothing: the next save that goes through tries again.
  const failed = o.sections.filter((s) => s.state === 'failed');
  if (failed.length) {
    const sentence = `${say('settings.failed.body')} ${failed.map((s) => `${say(`settings.name.${s.key}` as Parameters<Words>[0])}${s.error ? ` (${s.error})` : ''}`).join(', ')}`;
    return { niveau: 'bad', nom: say('settings.failed.title'), texte, conseils: [{ texte: sentence }] };
  }

  // 4. A restart waits.
  if (o.restart_required) {
    const waiting = o.pending.map((k) => say(`settings.name.${k}` as Parameters<Words>[0])).join(', ');
    return {
      niveau: 'warn',
      nom: say('settingsFrame.verdict.restart'),
      texte,
      bulle: waiting ? say('settingsFrame.verdict.waiting.names', { names: waiting }) : undefined,
      conseils: [
        {
          texte: `${say('settingsFrame.advice.restart', { n: o.saved })} ${o.confirmed ? say('settingsFrame.advice.restart.refused.named', { n: o.confirmed }) : say('settingsFrame.advice.restart.refused')}`,
          texteTestid: 'settings-restart',
          commandes: RESTART,
          href: `/settings?view=versions&version=${o.saved}${o.applied ? `&against=${o.applied}` : ''}`,
          voir: { more: say('settings.restart.see') },
        },
      ],
    };
  }

  // A draft with nothing against it, then the section that is open.
  if (draft) return { ...draft, texte: unsaved };
  const own = limitsAdvice(o, say) ?? defaultsAdvice(o, say) ?? pastAdvice(o, say);
  if (own) return { ...own, texte };
  if (about.unguarded?.length) {
    const names = about.unguarded;
    const sentence = `${say('settingsFrame.advice.nothing')} ${count('settingsFrame.advice.unguarded', names.length)} ${named(names, say, count)}.`;
    return { niveau: 'ok', nom: say('settingsFrame.verdict.applied'), texte, conseils: [{ texte: sentence, gras: names.slice(0, 3), texteTestid: 'settings-advice-unguarded' }] };
  }
  return { niveau: 'ok', nom: say('settingsFrame.verdict.applied'), texte, conseils: [] };
}
