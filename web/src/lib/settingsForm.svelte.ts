// The base of the forms of the settings. A form edits the value of one section (JSON, as the server reads it from the YAML text) as a draft,
// reads and writes it by path (`a.b[2].c`), says whether it differs, carries the errors of its fields, and leads the step "see the diff,
// then save": a dry run of the write (`PUT … { value, dry_run: true }`) gives the diff of the YAML text of the section and the weakenings
// to confirm, then the real write. The lock of a save (the version it starts from), the refusals and the conflicts are those of the YAML editor.
// The keys of the value that a form does not know are kept as they are in the draft, so a save sends them back; the form counts them.
import { ApiError } from './api';
import { confirmedOf, problemOf, settingsApi, shownWeaker, type LdapProof, type SectionText, type SettingsProblem, type Weakening, type WriteResult } from './settings';

// ---- Paths and values (pure) ----

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

/** `a.b[2].c` as `['a', 'b', 2, 'c']`; `[0].name` as `[0, 'name']`; the empty path is the root. */
export function parsePath(path: string): (string | number)[] {
  const out: (string | number)[] = [];
  for (const m of path.matchAll(/([^.[\]]+)|\[(\d+)\]/g)) out.push(m[2] !== undefined ? Number(m[2]) : m[1]);
  return out;
}

/** The path of an item as its list writes it: `[3]` under the root, `a.b[3]` elsewhere. */
export const itemPath = (list: string, i: number) => `${list}[${i}]`;

/** A path with its indices removed: `teams[2].name` is `teams[].name`, the way the forms name what they know. */
export const generic = (path: string) => path.replace(/\[\d+\]/g, '[]');

/** What the value holds at the path, undefined when the path leads nowhere. */
export function getAt(root: unknown, path: string): unknown {
  let v = root;
  for (const seg of parsePath(path)) {
    if (typeof seg === 'number' ? !Array.isArray(v) : !isObject(v)) return undefined;
    v = (v as Record<string | number, unknown>)[seg];
  }
  return v;
}

/**
 * Puts a value at the path, in place, making the objects and lists on the way; returns the root (a new one when there was none).
 * `undefined` takes the key of an object away, and the objects it leaves empty with it; it never removes an item of a list.
 */
export function setAt(root: unknown, path: string, value: unknown): unknown {
  const segs = parsePath(path);
  if (segs.length === 0) return value;
  const top: unknown = root ?? (typeof segs[0] === 'number' ? [] : {});
  const trail: Record<string | number, unknown>[] = [];
  let node = top as Record<string | number, unknown>;
  for (let i = 0; i < segs.length - 1; i++) {
    trail.push(node);
    const next = node[segs[i]];
    if (next === null || typeof next !== 'object') node[segs[i]] = typeof segs[i + 1] === 'number' ? [] : {};
    node = node[segs[i]] as Record<string | number, unknown>;
  }
  const last = segs[segs.length - 1];
  if (value === undefined && typeof last === 'string') {
    delete node[last];
    // The objects that this leaves empty go too (not the root, not the lists, nor the items of a list: the purge stops under one).
    for (let i = trail.length - 1; i >= 0 && isObject(node) && Object.keys(node).length === 0 && !Array.isArray(trail[i]); i--) {
      delete trail[i][segs[i]];
      node = trail[i];
    }
  } else node[last] = value;
  return top;
}

const canon = (v: unknown): unknown => (Array.isArray(v) ? v.map(canon) : isObject(v) ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, canon(v[k])])) : v);
/** A value as a string that does not depend on the order of its keys: two values are the same when their signatures are. */
export const signature = (v: unknown) => JSON.stringify(canon(v)) ?? '';

/**
 * The keys of a value that a form does not know, by concrete path. `known` names what the form edits, with `[]` for any index of a list
 * (`[].webhook.url`, `rules[].match`); a known key owns all that is under it, and a key that holds known keys is walked into.
 */
export function unknownPaths(value: unknown, known: string[]): string[] {
  const out: string[] = [];
  const children = (v: unknown, path: string, norm: string) => {
    if (Array.isArray(v)) v.forEach((x, i) => visit(x, `${path}[${i}]`, `${norm}[]`, true));
    else if (isObject(v)) for (const [k, x] of Object.entries(v)) visit(x, path ? `${path}.${k}` : k, norm ? `${norm}.${k}` : k, false);
  };
  const visit = (v: unknown, path: string, norm: string, item: boolean) => {
    if (known.includes(norm)) return;
    if (item || known.some((k) => k.startsWith(`${norm}.`) || k.startsWith(`${norm}[`))) children(v, path, norm);
    else out.push(path);
  };
  children(value, '', '');
  return out;
}

/** The first path of a message of the server that names a field of the section (`teams[0].topics[1]: …`), relative to the value; null when it names none. */
export function fieldOfMessage(message: string, key: string): { path: string; text: string } | null {
  const head = key.split('.');
  for (const lead of [key, head[head.length - 1]]) {
    const re = new RegExp(`(?:^|[\\s(])${lead.replace(/\./g, '\\.')}((?:\\.[\\w-]+|\\[\\d+\\])+)(?=[:\\s]|$)`);
    const m = re.exec(message);
    if (m) {
      const path = m[1].replace(/^\./, '');
      return { path, text: message.slice(m.index + m[0].length).replace(/^:\s*/, '').trim() || message };
    }
  }
  return null;
}

// ---- The files of the secrets ----

/** The folder of the secrets and the names of the files that it holds. */
export interface SecretFiles {
  dir: string;
  files: string[];
  /** The folder holds more files than the server lists. */
  truncated: boolean;
}

/** `GET /settings/secrets` gives the names of the files; the folder is `server.secrets_dir` of `GET /settings/bootstrap`: a value is the path of a file in it. */
async function readSecrets(): Promise<SecretFiles> {
  const [list, boot] = await Promise.all([settingsApi.secrets(), settingsApi.bootstrap()]);
  const server = isObject(boot.server) ? boot.server : {};
  return { dir: String(server.secrets_dir ?? '').replace(/\/+$/, ''), files: [...list.files].sort(), truncated: !!list.truncated };
}

class SecretStore {
  files = $state.raw<SecretFiles | null>(null);
  failure = $state('');
  private pending: Promise<void> | null = null;

  /** Reads the files once (the next call waits for the first); `fresh` reads them again. */
  load(fresh = false): Promise<void> {
    if (this.files && !fresh) return Promise.resolve();
    this.pending ??= readSecrets()
      .then((f) => {
        this.files = f;
        this.failure = '';
      })
      .catch((e) => {
        this.failure = (e as Error).message;
      })
      .finally(() => {
        this.pending = null;
      });
    return this.pending;
  }
}

/** The files of the secrets that the forms choose among. */
export const secretFiles = new SecretStore();

// ---- The form ----

export interface FormOptions {
  /** What the form edits, by path with `[]` for any index (`[].name`, `rules[].match.topic`): the rest of the value is kept as it is and counted. */
  known: string[];
  /** The value of a section that does not exist yet (an object by default). */
  empty?: () => unknown;
  /** The checks that the form can make alone, on every change: message by path (the path of the field, or of the rule for what concerns it all). The server's word is the last one. */
  validate?: (value: unknown) => Record<string, string>;
}

export class SettingsForm {
  readonly key: string;
  private readonly opts: FormOptions;
  /** The section as the server holds it: its text, its version (the lock of a save), its value. */
  loaded = $state.raw<SectionText | null>(null);
  /** The value being edited: a copy of the value of the section, read and written by path. */
  draft = $state<unknown>(undefined);
  private baseSig = $state('');
  /** The keys of the value that the form does not know, by path. */
  advanced = $state.raw<string[]>([]);
  /** Why it could not be read or written (not a refusal of the server). */
  failure = $state('');
  /** What the server found wrong, by field (see `fieldOfMessage`), until the field changes. */
  serverErrors = $state.raw<Record<string, string>>({});
  problem = $state.raw<SettingsProblem | null>(null);
  checked = $state.raw<WriteResult | null>(null);
  private checkedSig = $state('');
  conflict = $state.raw<{ p: SettingsProblem; theirs: SectionText | null } | null>(null);
  saved = $state.raw<WriteResult | null>(null);
  comment = $state('');
  busy = $state(false);
  /** The entries to confirm are ticked. */
  confirmed = $state(false);
  /** The list of the last refusal that gave one: the box shows it, whole, and the write confirms exactly it. */
  learnt = $state.raw<Weakening[] | null>(null);
  /** The server answered 404 to a super administrator: the page asks the session whether the role is gone. */
  onlost: () => void = () => {};

  constructor(key: string, opts: FormOptions) {
    this.key = key;
    this.opts = opts;
    this.clientErrors = $derived(opts.validate && this.draft !== undefined ? opts.validate(this.draft) : {});
  }

  // What is edited

  /** What the form finds wrong with the draft, by path; recomputed when the draft changes, read by every field. */
  readonly clientErrors!: Record<string, string>;
  readonly dirty = $derived(this.draft !== undefined && signature(this.draft) !== this.baseSig);
  /** The text of the section was refused by the start: an unchanged form is still worth saving, it replaces that version. */
  readonly replaces = $derived(this.loaded?.replaces);
  readonly canCheck = $derived(this.dirty || !!this.replaces);
  readonly errorCount = $derived(Object.keys(this.clientErrors).length + Object.keys(this.serverErrors).length);
  readonly blocked = $derived(this.errorCount > 0);
  /** The dry run is of the draft as it stands: nothing was edited since. */
  readonly verified = $derived(!!this.checked && this.checked.status === 'dry_run' && this.checkedSig === signature(this.draft));
  readonly nothing = $derived(!!this.checked && this.checked.status === 'unchanged' && this.checkedSig === signature(this.draft));
  readonly weaker = $derived(this.verified && this.checked ? shownWeaker(this.checked.weaker, this.learnt) : []);
  readonly next = $derived((this.loaded?.base_version ?? 0) + 1);
  /** Whether the section of the other one (who saved meanwhile) holds what ours holds: they did not touch it. */
  readonly sameAsTheirs = $derived(!!this.conflict?.theirs && !!this.loaded && this.conflict.theirs.text === this.loaded.text);

  get(path: string): unknown {
    return getAt(this.draft, path);
  }

  /** Writes a value; an empty string or undefined takes the key away (a field left empty is a key that is not there), the item of a list stays. */
  set(path: string, value: unknown) {
    const segs = parsePath(path);
    const v = value === '' && typeof segs[segs.length - 1] === 'string' ? undefined : value;
    this.draft = setAt(this.draft, path, v);
    this.edited(path);
  }

  /** Writes a value as it is, an empty string too: for the key whose empty value means something (`schema_registry.history_topic: ""` reads no topic). */
  setKept(path: string, value: string) {
    this.draft = setAt(this.draft, path, value);
    this.edited(path);
  }

  /** The list at the path (an empty one when there is none). */
  list(path: string): unknown[] {
    const v = getAt(this.draft, path);
    return Array.isArray(v) ? v : [];
  }

  /** Adds an item at the end of the list (at `at` when given), the list made when there was none. */
  insert(path: string, item: unknown, at?: number) {
    if (!Array.isArray(getAt(this.draft, path))) this.draft = setAt(this.draft, path, []);
    const l = getAt(this.draft, path) as unknown[];
    l.splice(at ?? l.length, 0, item);
    this.edited();
  }

  /** Takes the item away; a list left empty under a key is taken away with it. */
  remove(path: string, i: number) {
    const l = getAt(this.draft, path);
    if (!Array.isArray(l)) return;
    l.splice(i, 1);
    if (l.length === 0 && typeof parsePath(path).at(-1) === 'string') this.draft = setAt(this.draft, path, undefined);
    this.edited();
  }

  /** Moves the item by `by` places (-1 up, 1 down), within the list. */
  move(path: string, i: number, by: number) {
    const l = getAt(this.draft, path);
    if (!Array.isArray(l)) return;
    const j = i + by;
    if (j < 0 || j >= l.length) return;
    const [x] = l.splice(i, 1);
    l.splice(j, 0, x);
    this.edited();
  }

  private edited(path?: string) {
    this.saved = null;
    if (path === undefined) this.serverErrors = {};
    else if (path in this.serverErrors) {
      const { [path]: _, ...rest } = this.serverErrors;
      this.serverErrors = rest;
    }
  }

  /** The message of a field: what the form found, else what the server did. */
  error(path: string): string {
    return this.clientErrors[path] ?? this.serverErrors[path] ?? '';
  }

  /** How many errors the path holds and what is under it (a rule, a list). */
  errorsUnder(path: string): number {
    const inside = (p: string) => p === path || p.startsWith(`${path}.`) || p.startsWith(`${path}[`);
    return [...Object.keys(this.clientErrors), ...Object.keys(this.serverErrors)].filter(inside).length;
  }

  // Reading

  private adopt(s: SectionText, keepDraft: boolean) {
    this.loaded = s;
    if (s.value === undefined && s.section.present) {
      this.failure = 'novalue';
      return;
    }
    this.failure = '';
    const base = s.value ?? this.opts.empty?.() ?? {};
    this.baseSig = signature(base);
    this.advanced = unknownPaths(base, this.opts.known);
    if (!keepDraft) this.draft = structuredClone(base);
  }

  /**
   * Reads the section: the draft is the value, unless it holds changes and `keepDraft` says to keep them. A draft stays attached to the version
   * it was started from (`loaded`, the lock of its save): when the version read is another one, nothing is adopted, the diff that was
   * shown is dropped, and the conflict is shown, as for a refused save (take the draft up on the new version, or start over from it).
   */
  async load(keepDraft = false) {
    try {
      const s = await settingsApi.section(this.key);
      if (this.loaded && s.base_version !== this.loaded.base_version) {
        this.back();
        if (keepDraft && this.dirty) {
          await this.staleDraft(s);
          return;
        }
      }
      this.adopt(s, keepDraft && this.dirty);
    } catch (e) {
      this.fail(e);
    }
  }

  /** The conflict of a draft that was started from a version that is no longer the current one: who saved it, and when, if the history says. */
  private async staleDraft(theirs: SectionText) {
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
    this.conflict = { p, theirs };
  }

  /** Puts the draft away: back to what is saved, nothing checked. */
  discard() {
    if (!this.loaded) return;
    this.adopt(this.loaded, false);
    this.clear();
  }

  private clear() {
    this.checked = this.problem = this.conflict = this.saved = this.learnt = null;
    this.failure = '';
    this.serverErrors = {};
    this.confirmed = false;
  }

  /** The value as the server takes it: the draft as it stands, the keys that the form does not know with it. */
  private payload(): unknown {
    return $state.snapshot(this.draft);
  }

  // Writing

  /** The server's check of the draft: valid and what it changes (the diff of the text of the section), or the first error. `proof` is what a change of the directory carries. */
  async check(proof?: LdapProof) {
    if (!this.loaded || this.busy || this.blocked || !this.canCheck) return;
    this.busy = true;
    this.clear();
    try {
      this.checked = await settingsApi.save(this.key, { base_version: this.loaded.base_version, value: this.payload(), dry_run: true, ...proof });
      this.checkedSig = signature(this.draft);
    } catch (e) {
      await this.refused(e);
    } finally {
      this.busy = false;
    }
  }

  /** Back from the diff to the form: the draft is kept, what was checked is dropped. */
  back() {
    this.checked = this.learnt = null;
    this.confirmed = false;
  }

  /** Leaves the report of a save and goes back to the form. */
  done() {
    this.saved = null;
  }

  /** The write, of the draft that was checked: with the entries confirmed and the current password when the box asked for it (or `proof`, for the directory). Resolves true when the version is saved. */
  async save(currentPassword?: string, proof?: LdapProof): Promise<boolean> {
    if (!this.loaded || this.busy || !this.verified || (this.weaker.length > 0 && !this.confirmed)) return false;
    const confirm = this.confirmed ? confirmedOf(this.weaker) : undefined;
    this.busy = true;
    // What was checked stays while the save is refused (the confirmation, the password to retype): it goes when the save goes through.
    this.problem = this.conflict = this.saved = null;
    this.failure = '';
    try {
      const r = await settingsApi.save(this.key, {
        base_version: this.loaded.base_version,
        value: this.payload(),
        comment: this.comment.trim() || undefined,
        ...(confirm ? { confirm_weaker: true, confirmed: confirm } : {}),
        ...(currentPassword ? { current_password: currentPassword } : {}),
        ...proof,
      });
      this.checked = this.learnt = null;
      this.confirmed = false;
      this.comment = '';
      await this.load();
      this.saved = r;
      return true;
    } catch (e) {
      await this.refused(e);
      return false;
    } finally {
      this.busy = false;
    }
  }

  /** A refusal: the conflict reads the section again, to say whether the other one touched it too. */
  private async refused(e: unknown) {
    const p = problemOf(e);
    if (p?.code === 'version_conflict') {
      this.checked = null;
      this.confirmed = false;
      let theirs: SectionText | null = null;
      try {
        theirs = await settingsApi.section(this.key);
      } catch {
        /* said without it */
      }
      this.conflict = { p, theirs };
      return;
    }
    this.fail(e);
  }

  private fail(e: unknown) {
    if (e instanceof ApiError && e.status === 404) {
      this.onlost();
      return;
    }
    const p = problemOf(e);
    if (!p) {
      this.failure = (e as Error).message;
      return;
    }
    this.problem = p;
    // The server found more than what was shown, or the same again: its list is the one to show, and confirm again.
    if (p.weaker?.length) this.learnt = p.weaker;
    if (p.code === 'confirm_weaker') this.confirmed = false;
    if (p.code === 'invalid_settings') {
      const f = fieldOfMessage(p.error, this.key);
      if (f) this.serverErrors = { [f.path]: f.text };
    }
  }

  /** Takes one's own draft up on the version of the other: it is checked again before it is written. */
  takeUp() {
    const theirs = this.conflict?.theirs;
    if (!theirs) return;
    this.adopt(theirs, true);
    this.clear();
  }

  /** Starts again from the version of the other: the draft is lost. */
  startOver() {
    const theirs = this.conflict?.theirs;
    if (!theirs) return;
    this.adopt(theirs, false);
    this.clear();
  }
}

// The forms of the page, one per section, so that a draft stays when another section is opened. They are dropped with the page.
const forms = new Map<string, SettingsForm>();

/** The form of a section, made on the first call (the options of the first call are the ones that count). */
export function formOf(key: string, opts: FormOptions): SettingsForm {
  let f = forms.get(key);
  if (!f) forms.set(key, (f = new SettingsForm(key, opts)));
  return f;
}

/** The form of a section if it was opened, to tell whether it holds changes. */
export const peekForm = (key: string) => forms.get(key);

/** Drops every draft, and the files of the secrets read: the page of the settings is left. */
export function dropForms() {
  forms.clear();
  secretFiles.files = null;
}
