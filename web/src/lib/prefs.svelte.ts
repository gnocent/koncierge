// User preferences kept in the browser: language and theme (accounts also keep them server side, session.svelte.ts), and the
// zone of the hours, which only the browser keeps.
import type { Lang, Theme } from './api';

function load<T extends string>(key: string, allowed: readonly T[], def: T): T {
  try {
    const v = localStorage.getItem(key);
    if (v && (allowed as readonly string[]).includes(v)) return v as T;
  } catch {
    /* storage unavailable */
  }
  return def;
}

function save(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* storage unavailable */
  }
}

/** The zone the hours are written in: the clock of the browser, or UTC. */
export type TimeZoneMode = 'local' | 'utc';

const browserLang: Lang = navigator.language?.toLowerCase().startsWith('en') ? 'en' : 'fr';

class Prefs {
  lang = $state<Lang>(load('koncierge.lang', ['fr', 'en'] as const, browserLang));
  theme = $state<Theme>(load('koncierge.theme', ['light', 'dark', 'auto'] as const, 'auto'));
  zone = $state<TimeZoneMode>(load('koncierge.zone', ['local', 'utc'] as const, 'local'));
  /** The mesh behind the application: kept in this browser only (not in the account). */
  mesh = $state(load('koncierge.mesh', ['1', '0'] as const, '1') === '1');
  /** The hands-free dictation: kept in this browser only, the right setting depends on the microphone and on the room. */
  handsFree = $state(load('koncierge.handsfree', ['1', '0'] as const, '1') === '1');
  /** The reading aloud of the explanations and of the answers of the assistant: this browser only, and off until chosen. */
  voix = $state(load('koncierge.voix', ['1', '0'] as const, '0') === '1');
  reducedMotion = $state(matchMedia('(prefers-reduced-motion: reduce)').matches);
  private systemDark = $state(matchMedia('(prefers-color-scheme: dark)').matches);
  dark = $derived(this.theme === 'dark' || (this.theme === 'auto' && this.systemDark));

  constructor() {
    matchMedia('(prefers-color-scheme: dark)').addEventListener('change', (e) => (this.systemDark = e.matches));
    matchMedia('(prefers-reduced-motion: reduce)').addEventListener('change', (e) => (this.reducedMotion = e.matches));
  }

  /** Called after a change made by the user (the session saves it in the profile). */
  onChange: (lang: Lang, theme: Theme) => void = () => {};

  setLang(l: Lang) {
    this.apply(l, this.theme);
    this.onChange(this.lang, this.theme);
  }

  cycleTheme() {
    this.apply(this.lang, this.theme === 'auto' ? 'light' : this.theme === 'light' ? 'dark' : 'auto');
    this.onChange(this.lang, this.theme);
  }

  setZone(z: TimeZoneMode) {
    this.zone = z;
    save('koncierge.zone', z);
  }

  setMesh(on: boolean) {
    this.mesh = on;
    save('koncierge.mesh', on ? '1' : '0');
  }

  setHandsFree(on: boolean) {
    this.handsFree = on;
    save('koncierge.handsfree', on ? '1' : '0');
  }

  setVoix(on: boolean) {
    this.voix = on;
    save('koncierge.voix', on ? '1' : '0');
  }

  /** Applies preferences (from the browser or the account profile). An account that says nothing of the one or of the other keeps what this browser has. */
  apply(l?: Lang, th?: Theme) {
    const lang: Lang = l === 'fr' || l === 'en' ? l : this.lang;
    // An account that never chose a theme may have it stored empty (""): it follows the system, as a browser that never chose does.
    const theme: Theme = th === undefined ? this.theme : th === 'light' || th === 'dark' ? th : 'auto';
    this.lang = lang;
    this.theme = theme;
    save('koncierge.lang', lang);
    save('koncierge.theme', theme);
    document.documentElement.lang = lang;
  }
}

export const prefs = new Prefs();

/** Length of a JS-driven animation: none when the system asks for less motion. */
export const motion = (ms: number): number => (prefs.reducedMotion ? 0 : ms);

/**
 * The visits of a person to the page of the alerts of a cluster ("since my last visit"), kept in this browser: another one starts
 * from 24 h. Never throws.
 */
export function readVisits(cluster: string): { visit: number; previous: number } | null {
  try {
    const v = JSON.parse(localStorage.getItem(`koncierge.alerts.visit.${cluster}`) ?? 'null');
    return v && Number.isFinite(v.visit) && Number.isFinite(v.previous) ? { visit: v.visit, previous: v.previous } : null;
  } catch {
    return null;
  }
}

export function writeVisits(cluster: string, v: { visit: number; previous: number }) {
  save(`koncierge.alerts.visit.${cluster}`, JSON.stringify(v));
}
