// The settings of the server, for the super administrators (internal/api/settings*.go, schemas Settings* of openapi.yaml).
// The types mirror the JSON of the routes; a refusal of the server keeps its body (ApiError.body) and `problemOf` reads it.
import { ApiError, get, post, put } from './api';
import { t } from './i18n';

const enc = encodeURIComponent;

/** One section of the settings: in the database, or in the configuration file (the bootstrap, or a secret written inline). */
import type { SectionChange } from '../pages/settings/facts';

export interface SettingsSection {
  key: string;
  where: 'database' | 'file';
  read_only: boolean;
  reason?: 'bootstrap' | 'secret_inline' | 'ldap_needs_test';
  /** The paths of the secrets written inline, never their values. */
  fields?: string[];
  present: boolean;
  /** The clusters, the teams or the masking rules it holds. */
  count?: number;
  /** Alerts: the thresholds the text writes; none means the defaults. */
  thresholds_set?: string[];
  /** How a save of it is put in force: at once (`hot`), at the next start (`restart`), or the thresholds of the alerts at once and the rest at the next start (`partial`). */
  apply: Apply;
  /** Where the saved text stands: in force, waiting for a restart, partly in force (alerts), its application at once failed (the one before stays in force), or the start refused it (see `fallback`: a restart refuses it again). */
  state?: SectionState;
  /** The version whose text of the section is in force; 0 for the file alone. */
  applied_version?: number;
  /** Alerts: the keys that were saved and wait for a restart. */
  waiting?: string[];
  /** `failed`: why. */
  error?: string;
  /** Alerts: the keys that are put in force at once. */
  hot_keys?: string[];
}

export type Apply = 'restart' | 'hot' | 'partial';
export type SectionState = 'applied' | 'pending' | 'partial' | 'failed' | 'refused';

export interface SettingVersion {
  id: number;
  ts: number;
  actor: string;
  source: 'ui' | 'import' | 'rollback' | 'migration';
  parent?: number;
  bytes: number;
  sha: string;
  comment?: string;
  confirmed: boolean;
  sections: string[];
  applied: boolean;
  current: boolean;
  /** What it changed, by names; absent when its text cannot be read by this program. */
  changes?: SectionChange[];
}

/** A version that the start refused: who saved it, when, and what the analysis said (a field and a file, never a secret). */
export interface RefusedVersion {
  version: number;
  actor: string;
  ts: number;
  reason: string;
  /** Where the error is in the text of that version, when the server knows. */
  section?: string;
  line?: number;
}

/** What the start did when the current version did not give a valid configuration. Present until the server restarts. */
export interface SettingsFallback {
  /** Newest first. */
  refused: RefusedVersion[];
  /** The version in force instead; 0 in the repair mode. */
  applied: number;
  /** The repair mode: no version holds, the server runs on the configuration file alone. */
  degraded: boolean;
  /** Repair mode in directory mode with no `auth.ldap` in the file: only the rescue account signs in. */
  rescue_only: boolean;
  /** The current version is one of the refused: nothing newer was saved. */
  current_refused: boolean;
}

export interface SettingsOverview {
  saved: number;
  applied: number;
  started_with?: number;
  /** The last version that was confirmed, the one a start goes back to; 0 or absent: none. */
  confirmed?: number;
  fallback?: SettingsFallback;
  from_yaml: boolean;
  /** The masking rules are not in force (the database owns them and the start did not load them): the messages and the actions answer 503 masking_unavailable. */
  masking_closed?: boolean;
  pending: string[];
  restart_required: boolean;
  version: SettingVersion | null;
  sections: SettingsSection[];
}

export interface SectionDiff {
  section: string;
  status: 'added' | 'removed' | 'changed';
  added: number;
  removed: number;
  apply: Apply;
  hunks: { old_start: number; old_lines: number; new_start: number; new_lines: number; lines: { op: ' ' | '+' | '-'; text: string }[] }[];
}

/** A change that takes a guard away. It names things, never a value. */
export interface Weakening {
  kind: string;
  section: string;
  detail: string;
  /** A secret could be sent somewhere else: the confirmation is not enough, the write carries the current password too. */
  needs_password?: boolean;
  /** Only in the answer 409 `confirm_weaker`: the request did not confirm this entry, the person has not seen it yet. */
  unconfirmed?: boolean;
}

/** Whether a version asks for the current password of whoever saves it (an entry says so). */
export const passwordAsked = (weaker: Weakening[] | undefined) => !!weaker?.some((w) => w.needs_password);

/** The refusals of a write that the screen answers where it stands (the box of the confirmation stays open): a confirmation or a password to give again. */
export const RETRYABLE = ['confirm_weaker', 'current_password_required', 'current_password_invalid', 'throttled', 'directory_unavailable', 'ldap_test_failed'];

/** What a box of confirmation shows: the list of the last refusal when there was one (the server's word at the write: complete, as it stands, the entries that were not confirmed marked), else what the check found. */
export const shownWeaker = (checked: Weakening[] | undefined, learnt: Weakening[] | null): Weakening[] => learnt ?? checked ?? [];

/** What a write confirms: exactly what the box shows, as the server named it (kind, section, detail), without the marks of an answer. */
export const confirmedOf = (shown: Weakening[]): Weakening[] => shown.map(({ kind, section, detail }) => ({ kind, section, detail }));

export interface WriteResult {
  status: 'saved' | 'unchanged' | 'dry_run';
  message: string;
  version?: SettingVersion;
  valid?: boolean;
  changed: string[];
  /** How what it changes is put in force: `failed` is a save that went through and whose application at once did not (the one before stays in force). */
  applies: 'restart' | 'hot' | 'none' | 'failed';
  restart_required: boolean;
  /** The version is wholly in force after a save that put something in force. */
  confirmed?: boolean;
  /** An import in the repair mode: nothing was put in force, the version is applied at the next normal start. */
  repair_mode?: boolean;
  /** The version that the start refused and that this write replaces: the new version descends from the one in force. */
  replaces?: number;
  /** Saved only: where each section that the version changes stands. */
  sections_state?: SettingsSection[];
  /** A dry run: how each section that it changes would be put in force. */
  would_apply?: { key: string; apply: Apply }[];
  /** A check only: what each section changes by name. */
  changes?: { section: string; reordered?: { count: number; names: string[] } }[] | null;
  /** `failed`: why. */
  apply_error?: string;
  /** In the words of the server: when the exemption of a group of the masking stops. */
  notice?: string;
  diff: SectionDiff[];
  weaker: Weakening[];
  /** A save of the directory only: what the test of the new directory saw. */
  ldap_test?: DirectoryTest;
}

/** What the test of a directory saw. Never a password. */
export interface DirectoryTest {
  ok: boolean;
  /** Where the test stopped, when it did not succeed. */
  stage?: 'not_configured' | 'connect' | 'service_bind' | 'user_not_found' | 'user_password' | 'directory' | 'no_role';
  /** Why the directory did not answer, in a word that tells nothing of its text: `timeout`, `refused`, `dns`, `tls`, `ldap_<code>` or `other`. */
  error_class?: string;
  found: boolean;
  bound: boolean;
  /** The account as the directory names it (the typed name when it was not found). */
  account?: string;
  groups: number;
  role: 'none' | 'reader' | 'operator';
  would_login: boolean;
  super_admin: boolean;
}

/** What a change of the directory carries: the current password of whoever saves, and a real account tried against the new directory. */
export interface LdapProof {
  current_password: string;
  ldap_test: { name: string; password: string };
}

/** A refusal that spends the proof of the directory (the password, the account or the brake): what is typed is of no use again and is emptied. */
export const spendsProof = (p: SettingsProblem | null | undefined) =>
  !!p && ['current_password_invalid', 'current_password_required', 'ldap_test_failed', 'throttled'].includes(p.code);

/** A section of an import that cannot be taken, and why (never a value of a secret: its paths). */
export interface ImportRefusal {
  section: string;
  code: 'secret_inline' | 'kept_in_file' | 'ldap_needs_test';
  reason: string;
  fields?: string[];
}

/** What an import does, or would do (`dry_run`): a write result with the sections of the document, what is ignored and what is refused. */
export interface ImportResult {
  status: 'saved' | 'unchanged' | 'dry_run';
  message?: string;
  version?: SettingVersion;
  base_version?: number;
  can_apply?: boolean;
  changed?: string[];
  applies?: 'restart' | 'hot' | 'none' | 'failed';
  restart_required?: boolean;
  confirmed?: boolean;
  repair_mode?: boolean;
  replaces?: number;
  /** What the test of the new directory saw, when the import changes it. */
  ldap_test?: DirectoryTest;
  sections_state?: SettingsSection[];
  apply_error?: string;
  diff?: SectionDiff[];
  weaker?: Weakening[];
  sections: { key: string; status: 'added' | 'changed' | 'unchanged'; added: number; removed: number; apply: Apply }[];
  ignored: string[];
  notice?: string;
  refused?: ImportRefusal[];
  error?: SettingsProblem;
}

/** What a refusal of the settings adds to its message and code. */
export interface SettingsProblem {
  error: string;
  code: string;
  section?: string;
  line?: number;
  from_file?: boolean;
  current?: number;
  by?: string;
  ts?: number;
  weaker?: Weakening[];
  fields?: string[];
  /** `invalid_settings` for a rule of the alerts: the key of the rule at fault, and the stable code of the refusal. */
  field?: string;
  field_code?: string;
  /** `ldap_test_failed`: what the test saw. */
  test?: DirectoryTest;
}

/** The refusal behind an error of a call, or null when the error is something else (the network, a 404). */
export function problemOf(e: unknown): SettingsProblem | null {
  if (!(e instanceof ApiError) || !e.body || typeof e.body.code !== 'string') return null;
  return e.body as unknown as SettingsProblem;
}

export interface SectionText {
  section: SettingsSection;
  text: string;
  /** The current version: the lock of a save. */
  base_version: number;
  /** The version the text comes from (the version in force after a fall back; the current one otherwise). */
  text_version?: number;
  /** The current version was refused by the start and does not read: a save replaces it. */
  replaces?: number;
  /** The content of the key of the section, as JSON, for the forms (a list for the clusters and the teams, an object for the others; null when the section is absent). */
  value?: unknown;
}

/** A version with its text, and what it changes from the one it is compared with (`against`, 0 for none). */
export interface VersionDetail {
  version: SettingVersion;
  yaml: string;
  against: number;
  diff: SectionDiff[];
}

export interface WriteBody extends Partial<LdapProof> {
  base_version: number;
  comment?: string;
  confirm_weaker?: boolean;
  /** With `confirm_weaker`: the entries that were shown and are confirmed. The boolean alone confirms nothing. */
  confirmed?: Weakening[];
  dry_run?: boolean;
}

/** The address of an export (a file): the sections of the database, or the whole document that a start can read; of the current version, or of one. */
export const exportUrl = (scope: 'settings' | 'full', version?: number) => `/api/v1/settings/export?scope=${scope}${version ? `&version=${version}` : ''}`;

export const settingsApi = {
  overview: () => get<SettingsOverview>('/settings'),
  section: (key: string) => get<SectionText>(`/settings/sections/${enc(key)}`),
  /** A save carries the YAML text of the section, or its value as JSON (a form): the server puts the value in the text in force and goes the same way. */
  save: (key: string, body: WriteBody & ({ text: string } | { value: unknown })) => put<WriteResult>(`/settings/sections/${enc(key)}`, body),
  /** What the configuration file holds, in force: its own values, the secrets as `{ set: boolean }`. */
  bootstrap: () => get<Record<string, unknown>>('/settings/bootstrap'),
  /** The files of the folder of the secrets (`server.secrets_dir`): the forms choose among them, never a free path. */
  secrets: () => get<{ files: string[]; truncated?: boolean }>('/settings/secrets'),
  versions: (limit: number, before?: number) => get<{ versions: SettingVersion[]; next?: number }>('/settings/versions', { limit, before }),
  version: (id: number, against?: number) => get<VersionDetail>(`/settings/versions/${id}`, { against }),
  rollback: (id: number, body: WriteBody) => post<WriteResult>(`/settings/versions/${id}/rollback`, body),
  import: (body: WriteBody & { text: string }) => post<ImportResult>('/settings/import', body),
  /** Tries a directory without saving it: the section as it would be saved (its text, or its value as JSON for a form), and the proof. */
  ldapTest: (body: ({ text: string } | { value: unknown }) & LdapProof) => post<DirectoryTest>('/settings/ldap/test', body),
};

/** How a section stands, for its block: hot (in force at once), cold (asks for a restart), pend (saved, not in force), bad (its application failed). */
export type Tone = 'hot' | 'cold' | 'pend' | 'bad';

export function standing(s: SettingsSection): { tone: Tone; tag: string } {
  if (s.read_only) return { tone: 'cold', tag: t('settings.tag.readOnly') };
  if (s.state === 'failed') return { tone: 'bad', tag: t('settings.tag.failed') };
  if (s.state === 'refused') return { tone: 'bad', tag: t('settings.tag.refused') };
  if (s.state === 'pending') return { tone: 'pend', tag: t('settings.tag.pend') };
  if (s.state === 'partial') return { tone: 'pend', tag: t('settings.tag.partial') };
  if (s.apply === 'hot') return { tone: 'hot', tag: t('settings.tag.hot') };
  if (s.apply === 'partial') return { tone: 'hot', tag: t('settings.tag.partialMode') };
  return { tone: 'cold', tag: t('settings.tag.cold') };
}

/** What the server did with the saved text of a section, in a sentence; empty for a section that the file keeps. */
export function stateLine(s: SettingsSection): { tone: Tone; text: string } | null {
  if (s.read_only) return null;
  const n = s.applied_version ?? 0;
  const keys = (s.waiting ?? []).join(', ');
  switch (s.state) {
    case 'failed':
      return { tone: 'bad', text: t('settings.state.line.failed', { n, error: s.error ?? '' }) };
    case 'refused':
      return { tone: 'bad', text: n ? t('settings.state.line.refused', { n }) : t('settings.state.line.refusedNone') };
    case 'pending':
      return { tone: 'pend', text: (n ? t('settings.state.line.pending', { n }) : t('settings.state.line.pendingFile')) + (keys ? ` ${t('settings.state.line.keys', { keys })}` : '') };
    case 'partial':
      return { tone: 'pend', text: t('settings.state.line.partial', { n, keys }) };
    default:
      return s.apply === 'restart' ? { tone: 'cold', text: t('settings.state.line.inForce', { n }) } : { tone: 'hot', text: t('settings.state.line.hot', { n }) };
  }
}

/** The sections that wait for a restart: the ones whose saved text is not in force and whose application did not fail. */
export const waitingOf = (o: Pick<SettingsOverview, 'pending' | 'sections'>) => o.pending.filter((k) => o.sections.find((s) => s.key === k)?.state !== 'failed');

/** The server runs without the sections of the database: no version holds (the repair mode), or it reads the file alone (-settings-from-yaml). */
export const inRepair = (o: Pick<SettingsOverview, 'from_yaml' | 'fallback'>) => o.from_yaml || !!o.fallback?.degraded;

/** The sections whose application at once failed: the section in force is the one before. */
export const failedOf = (o: Pick<SettingsOverview, 'sections'>) => o.sections.filter((s) => s.state === 'failed');

/** A change of the masking that is put in force at once cuts the live tails and the open exports. */
export const maskingHot = (diff: SectionDiff[] | undefined) => !!diff?.some((d) => d.section === 'masking' && d.apply === 'hot');

/** The lines of the masking that change speak of its groups (the exemptions of a group take effect when the directory is next asked). */
export const groupsTouched = (diff: SectionDiff[] | undefined) =>
  !!diff?.some((d) => d.section === 'masking' && d.hunks.some((h) => h.lines.some((l) => l.op !== ' ' && /\bgroups\b/.test(l.text))));

/** The conflict of a draft that was started from a version that is no longer the current one: who saved it, and when, if the history says. */
export async function staleConflict(theirs: SectionText): Promise<SettingsProblem> {
  const p: SettingsProblem = { code: 'version_conflict', error: '', current: theirs.base_version };
  try {
    const v = (await settingsApi.versions(1)).versions[0];
    if (v && v.id === theirs.base_version) {
      p.by = v.actor;
      p.ts = v.ts;
    }
  } catch {
    /* said without it */
  }
  return p;
}
