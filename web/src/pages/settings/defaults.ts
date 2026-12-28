// What the sections still at their default draw (today, then, the steps to get there), and how the bootstrap of the file is laid in four
// boxes. Pure: the words are keys of the catalogue, the pictograms those of lib/pictos.ts.
import type { Picto } from '../../lib/pictos';

export const DEFAULTED = ['masking', 'auth.ldap', 'assistant', 'export'] as const;
export type Defaulted = (typeof DEFAULTED)[number];
export const isDefaulted = (key: string | undefined): key is Defaulted => (DEFAULTED as readonly string[]).includes(key ?? '');

/** One line of a scene: what comes in and what it gives; `stop` when it does not get there. */
export interface Flux {
  picto: Picto;
  from: string;
  to: string;
  stop?: 'shut' | 'plain';
}
export interface Step {
  picto?: Picto;
  id: string;
  /** The step without which nothing is saved: the trial of a real account. */
  must?: boolean;
}
export interface Sketch {
  then: Flux[];
  today: Flux[];
  steps: Step[];
  /** How it is put in service, after the steps. */
  end: { sign: Picto | 'flash' | 'round'; id: string }[];
  /** The facts of the right column: label and value, both keys of the catalogue. */
  facts: [string, string][];
  more: boolean;
}

const k = (s: string) => `settingsDefaults.${s}`;
const flux = (key: string, name: string, picto: Picto, stop?: Flux['stop']): Flux => ({ picto, from: k(`${key}.${name}`), to: k(`${key}.${name}.to`), ...(stop ? { stop } : {}) });
const steps = (pictos: Picto[], must?: number): Step[] => pictos.map((picto, i) => ({ picto, id: String(i + 1), ...(i === must ? { must: true } : {}) }));
const facts = (key: string, names: string[]): [string, string][] => names.map((n) => [k(`${key}.fact.${n}`), k(`${key}.fact.${n}.value`)]);
const restart = { sign: 'round' as const, id: 'restart' };

export const SKETCHES: Record<Defaulted, Sketch> = {
  masking: {
    today: [flux('masking', 'card', 'messages')],
    then: [flux('masking', 'masked', 'lock'), flux('masking', 'email', 'lock'), flux('masking', 'exempt', 'people', 'plain')],
    steps: steps(['messages', 'lock', 'people']),
    end: [{ sign: 'flash', id: 'now' }],
    facts: facts('masking', ['rules', 'exempt', 'applies']),
    more: true,
  },
  'auth.ldap': {
    // The line of today is the account that reads the screen: its name is given by the panel.
    today: [{ picto: 'people', from: '', to: k('auth.ldap.me') }],
    then: [flux('auth.ldap', 'operators', 'team'), flux('auth.ldap', 'readers', 'team'), flux('auth.ldap', 'none', 'people', 'shut')],
    steps: steps(['subnet', 'team', 'certificate'], 2),
    end: [{ sign: 'lock', id: 'file' }, restart],
    facts: facts('auth.ldap', ['applies']),
    more: false,
  },
  assistant: {
    today: [flux('assistant', 'question', 'brain')],
    then: [flux('assistant', 'answer', 'brain'), flux('assistant', 'alert', 'bell'), flux('assistant', 'voice', 'micro')],
    steps: steps(['subnet', 'micro', 'plug']),
    end: [restart],
    facts: facts('assistant', ['panel', 'voice', 'mcp', 'applies']),
    more: true,
  },
  export: {
    today: [flux('export', 'kept', 'chart-line')],
    then: [flux('export', 'otlp', 'chart-line'), flux('export', 'elastic', 'events')],
    steps: steps(['net-out', 'lock', 'stopwatch']),
    end: [restart],
    facts: facts('export', ['otlp', 'elastic', 'applies']),
    more: false,
  },
};

/** How people sign in today, as `GET /settings/bootstrap` says it. */
export const signIn = (mode: string | undefined): 'local' | 'oidc' | 'none' | 'ldap' => (mode === 'oidc' || mode === 'none' || mode === 'ldap' ? mode : 'local');

export interface BootRow {
  path: string;
  /** A secret: only whether it is set. */
  set?: boolean;
  list?: string[];
  value?: unknown;
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

function flatten(v: unknown, path: string, out: BootRow[]) {
  if (isObject(v) && typeof v.set === 'boolean' && Object.keys(v).length === 1) out.push({ path, set: v.set });
  else if (isObject(v)) for (const [key, x] of Object.entries(v)) flatten(x, path ? `${path}.${key}` : key, out);
  else if (Array.isArray(v)) out.push({ path, list: v.map((x) => (isObject(x) ? JSON.stringify(x) : String(x))) });
  else out.push({ path, value: v });
}

export const BOXES: { id: string; picto: Picto; paths: string[] }[] = [
  { id: 'listens', picto: 'net-in', paths: ['server.listen', 'server.tls.enabled'] },
  { id: 'keeps', picto: 'folder', paths: ['server.data_dir', 'server.secrets_dir'] },
  { id: 'who', picto: 'people', paths: ['auth.mode', 'auth.super_admins', 'auth.allow_unauthenticated_network'] },
  { id: 'long', picto: 'stopwatch', paths: ['auth.session.idle_seconds', 'auth.session.max_seconds', 'auth.bootstrap_password'] },
];

/** The keys the route sends, in the four boxes; whatever a box does not know is kept apart, never dropped. */
export function bootRows(raw: Record<string, unknown>): { boxes: { id: string; picto: Picto; rows: BootRow[] }[]; rest: BootRow[] } {
  const rows: BootRow[] = [];
  for (const [key, v] of Object.entries(raw)) {
    if (key === 'path' || key === 'read_at') continue;
    // The directory is kept in the database: its own section says what it holds.
    if (key === 'auth' && isObject(v)) for (const [a, x] of Object.entries(v)) a !== 'ldap' && flatten(x, `auth.${a}`, rows);
    else flatten(v, key, rows);
  }
  const boxes = BOXES.map((b) => ({ id: b.id, picto: b.picto, rows: b.paths.flatMap((p) => rows.filter((r) => r.path === p)) }));
  const known = new Set(BOXES.flatMap((b) => b.paths));
  return { boxes, rest: rows.filter((r) => !known.has(r.path)) };
}

/** A number of seconds in its largest unit that does not round it: [value, unit]. */
export function span(seconds: number): [number, 'd' | 'h' | 'min' | 's'] {
  if (seconds >= 172800 && seconds % 86400 === 0) return [seconds / 86400, 'd'];
  if (seconds >= 3600 && seconds % 3600 === 0) return [seconds / 3600, 'h'];
  return seconds >= 60 && seconds % 60 === 0 ? [seconds / 60, 'min'] : [seconds, 's'];
}

/** The last two places of a long path; the whole one is said on hover. */
export const tail = (path: string) => (path.length > 26 ? `…/${path.split('/').slice(-2).join('/')}` : path);
