// The mail in progress, shared by the screens: the button « Photo » of an issue or of an alert, the header and the page « Courriers » all
// read this one. The drafts are the server's (private to their author); the browser only remembers which one is the current one.
import { ApiError, composeApi, type MessageDraft, type MessageDraftBody, type MessagePhoto, type MessagePhotoBody, type MessagePreview } from './api';
import { timeOfDay } from './format';
import { t } from './i18n';
import { zoneName } from './localDate';
import { prefs } from './prefs.svelte';

const KEY = 'koncierge.draft';
/** The classes of reason the relay's failure can carry (the words are those of the alerts). */
const POLL_MS = 5_000;
const REASONS = ['timeout', 'refused', 'dns', 'tls', 'smtp', 'config'];

/** The offset of the screen from UTC in minutes (UTC+1 is 60): the zone the screen writes its hours in, so that the sheet writes them the same. */
export const zoneMinutes = (): number => (prefs.zone === 'utc' ? 0 : -new Date().getTimezoneOffset());

function remembered(): number {
  try {
    return Number(localStorage.getItem(KEY)) || 0;
  } catch {
    return 0; // storage unavailable: the most recent draft is the current one
  }
}

function remember(id: number) {
  try {
    if (id) localStorage.setItem(KEY, String(id));
    else localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}

/** What adding a photo came to: the photo, or the server's refusal as it is (its status and code tell the cause). */
export type AddResult = { ok: true; photo: MessagePhoto } | { ok: false; status: number; code: string; msg: string };

/** What the last send of a draft came to, kept by draft and outside the send panel: a panel that closes or a draft that is left does not lose it. */
export interface SendNote {
  kind: 'sent' | 'unknown' | 'failed' | 'again' | 'sending';
  /** The words are made when they are shown: a change of language changes them. */
  title?: () => string;
  text: () => string;
  gap?: boolean;
  /** The answer was not understood, or the server itself says « perhaps sent »: no second mail may come from a new token. */
  final?: boolean;
}

class Compose {
  /** The last send of each draft. */
  results = $state<Record<number, SendNote>>({});
  /** The draft whose send panel is open: its photos and fields are frozen. */
  reviewing = $state(0);
  /** The drafts of the person, most recently changed first; null before the first reading. */
  drafts = $state<MessageDraft[] | null>(null);
  /** Why the drafts could not be read (empty when they could): the page says it, and nothing is started on a list that is not known. */
  failed = $state('');
  currentId = $state(remembered());
  /** The mail in progress: a draft that was sent is no longer it (the next photos start another). */
  current = $derived(this.pickCurrent(this.drafts ?? []));

  /** The mail in progress among drafts: the one remembered when it was not sent, else the first that was not. The header and the reading whole follow this one rule. */
  private pickCurrent(items: MessageDraft[]): MessageDraft | null {
    return items.find((d) => d.id === this.currentId && !this.wasSent(d)) ?? items.find((d) => !this.wasSent(d)) ?? null;
  }
  /** The photos of the current draft: the number the header shows. */
  count = $derived(this.current?.pieces?.length ?? this.current?.n_pieces ?? 0);

  /** A draft that went, or may have gone (the server says it with `sent_ms`, which outlives a reload; the answer of a send just made counts at once). */
  wasSent(d: MessageDraft): boolean {
    const k = this.results[d.id]?.kind;
    return (d.sent_ms ?? 0) > 0 || k === 'sent' || (k === 'unknown' && this.results[d.id]?.final === true);
  }

  async refresh(): Promise<void> {
    const gen = this.gen;
    try {
      const items = (await composeApi.messageDrafts()).items;
      // The list holds no photos: the current draft is read whole, for its photos (the number of the header, the photos already taken).
      const cur = this.pickCurrent(items) ?? items.find((d) => d.id === this.currentId) ?? items[0];
      if (cur) {
        const whole = await composeApi.messageDraft(cur.id);
        items.splice(items.indexOf(cur), 1, whole);
      }
      if (gen !== this.gen) return; // the account left meanwhile
      this.drafts = items;
      this.failed = '';
      for (const d of items) if (d.sent_state === 'sending') void this.settle(d.id); // a send in hand is followed, whatever opened the page
    } catch (e) {
      this.failed = e instanceof Error ? e.message : String(e); // the header keeps its camera; the page says what it could not read
    }
  }

  /** Forgets everything of the person who leaves (sign-out, session ended): the next account sees nothing of this one. */
  clear() {
    this.drafts = null;
    this.failed = '';
    this.currentId = 0;
    remember(0);
    this.results = {};
    this.reviewing = 0;
    this.base.clear();
    this.lines.clear();
    this.refused.clear();
    this.gen++;
    for (const p of this.polls.values()) clearTimeout(p);
    this.polls.clear();
  }

  /** A draft that was erased: gone from the list and from every memory of it. */
  forget(id: number) {
    this.drafts = (this.drafts ?? []).filter((d) => d.id !== id);
    this.clearNote(id);
    this.base.delete(id);
    this.lines.delete(id);
    this.refused.delete(id);
    clearTimeout(this.polls.get(id));
    this.polls.delete(id);
    if (this.currentId === id) {
      this.currentId = 0;
      remember(0);
    }
  }

  open(id: number) {
    this.currentId = id;
    remember(id);
  }

  /** What was typed and refused for a draft (another tab wrote it): kept until the sheet of that draft opens again. */
  private refused = new Map<number, { subject: string; body: string; channels: string[] }>();
  keepTyped(id: number, typed: { subject: string; body: string; channels: string[] }) {
    this.refused.set(id, typed);
  }
  takeTyped(id: number) {
    const k = this.refused.get(id);
    this.refused.delete(id);
    return k;
  }
  /** Each leaving of an account makes a new generation: what a reading in flight brings back for the previous one is dropped. */
  private gen = 0;

  /** What is being written for a draft is waited for, then the draft is read whole: a sheet opened on it starts from what the server holds. */
  async whole(id: number): Promise<void> {
    await (this.lines.get(id) ?? Promise.resolve());
    await this.reread(id);
  }

  /** Makes a draft the current one and reads it whole (its photos). */
  async show(id: number): Promise<void> {
    this.open(id);
    await this.refresh();
  }

  /** The fields as the screen shows them, and the revision they were read on: not the draft's revision of the moment, which a gesture on a photo raises. */
  private base = new Map<number, { rev: number; subject: string; body: string; channels: string[] }>();
  /** One line of writes per draft (fields and photos): they go one after the other, never across each other. */
  private lines = new Map<number, Promise<unknown>>();

  private line<T>(id: number, f: () => Promise<T>): Promise<T> {
    const run = (this.lines.get(id) ?? Promise.resolve()).then(f, f);
    this.lines.set(id, run.catch(() => {}));
    return run;
  }

  /** The draft as the screen shows it now (a sheet opens on it, or the person took the other version). */
  adopt(d: MessageDraft) {
    this.base.set(d.id, { rev: d.rev, subject: d.subject, body: d.body, channels: [...d.channels] });
  }

  /** Reads the draft whole again. When its fields are still those the screen shows, the revision it moved to is the screen's; when they are not (another tab wrote), the screen keeps its old one, so that its next save is refused. */
  private async reread(id: number) {
    const gen = this.gen;
    const w = await composeApi.messageDraft(id);
    if (gen !== this.gen) return;
    const b = this.base.get(id);
    if (b && b.subject === w.subject && b.body === w.body && JSON.stringify(b.channels) === JSON.stringify(w.channels)) b.rev = w.rev;
    this.drafts = (this.drafts ?? []).map((x) => (x.id === id ? w : x));
  }

  /** Changes the fields of a draft, on the revision of the fields shown; the screen's zone goes with it. A 409 `stale` is the caller's to take. */
  save(id: number, body: Omit<MessageDraftBody, 'rev' | 'tz'>): Promise<MessageDraft> {
    return this.line(id, async () => {
      const rev = this.base.get(id)?.rev ?? this.drafts?.find((x) => x.id === id)?.rev ?? 0;
      const n = await composeApi.changeMessageDraft(id, { ...body, rev, tz: zoneMinutes(), zone: zoneName() });
      this.adopt(n);
      this.drafts = (this.drafts ?? []).map((x) => (x.id === id ? { ...n, pieces: n.pieces ?? x.pieces } : x));
      return n;
    });
  }

  /** A gesture on a photo (tick, note, order, remove), on the line of the draft, then the draft read again. */
  gesture(id: number, f: () => Promise<unknown>): Promise<void> {
    return this.line(id, async () => {
      try {
        await f();
      } catch (e) {
        if (e instanceof ApiError && e.code === 'already_sent') void this.settle(id); // another tab sent it
        throw e;
      }
      await this.reread(id);
    });
  }

  private setNote(id: number, n: SendNote | null) {
    const r = { ...this.results };
    if (n) r[id] = n;
    else delete r[id];
    this.results = r;
  }

  clearNote(id: number) {
    this.setNote(id, null);
  }

  private polls = new Map<number, ReturnType<typeof setTimeout>>();

  /** What the server says became of the last send of a draft (`sent_state`: sending, sent, unknown, or empty while none is on record), read now and kept as the draft's result. */
  async settle(id: number): Promise<string> {
    try {
      await this.reread(id);
    } catch {
      // A reading that fails while a send is followed must not end the following: the next one is made at the same cadence.
      if (this.results[id]?.kind === 'sending' || this.drafts?.find((x) => x.id === id)?.sent_state === 'sending') this.follow(id);
      return '';
    }
    const d = this.drafts?.find((x) => x.id === id);
    const s = d?.sent_state ?? '';
    const k = this.results[id];
    if (s === 'sent' && k?.kind !== 'sent') {
      const time = timeOfDay(d?.sent_ms ?? Date.now());
      this.setNote(id, { kind: 'sent', title: () => t('compose.result.sent', { time }), text: () => t('compose.result.sent.settled') });
    } else if (s === 'unknown' && !(k?.kind === 'unknown' && k.final)) {
      this.setNote(id, { kind: 'unknown', title: () => t('compose.result.unknown.title'), text: () => t('compose.result.unknown'), final: true });
    } else if (s === 'sending' && k?.kind !== 'sending') {
      this.setNote(id, { kind: 'sending', text: () => t('compose.send.sending') });
    } else if (s === '' && k?.kind === 'sending') {
      // The send that was in hand ended without the mail going: it is said, not just forgotten.
      this.setNote(id, { kind: 'failed', text: () => t('compose.result.failed.title') });
    }
    // While the server says « sending » it is asked again (the same cadence as the reading of a group).
    if (s === 'sending') this.follow(id);
    else this.unfollow(id);
    return s;
  }

  private unfollow(id: number) {
    clearTimeout(this.polls.get(id));
    this.polls.delete(id);
  }

  private follow(id: number) {
    this.unfollow(id);
    this.polls.set(id, setTimeout(() => void this.settle(id), POLL_MS));
  }

  /** Posts the token of a reading and keeps the result by draft. `done`: the panel closes; `open`: it stays (the result is not final or a post may be repeated); `stale`: a new reading is needed. */
  async send(id: number, p: MessagePreview): Promise<'done' | 'open' | 'stale'> {
    const names = () => p.channels.map((c) => (c === 'mail' ? t('compose.to.alerts') : t('compose.to.team', { team: c.split(':')[1] ?? c }))).join(', ');
    const unknown = async (final: boolean): Promise<'open' | 'done'> => {
      this.setNote(id, { kind: 'unknown', title: () => t('compose.result.unknown.title'), text: () => t('compose.result.unknown'), final });
      // The state is read at once: a send whose answer was lost may well have gone (the draft is then marked), and the screen says it.
      const s = await this.settle(id);
      return !final && s === 'sent' ? 'done' : 'open';
    };
    try {
      const a = await composeApi.sendMessage(id, p.token);
      if (a.state !== 'sent') return unknown(true);
      const time = timeOfDay(Date.now());
      this.setNote(id, { kind: 'sent', title: () => t('compose.result.sent', { time }), text: () => t('compose.result.sent.line', { n: a.recipients, to: names() }), gap: a.log_incomplete });
      await this.reread(id).catch(() => {}); // the server marked the draft (sent_ms): what survives a reload is read now
      return 'done';
    } catch (e) {
      const code = e instanceof ApiError ? e.code : '';
      const text = e instanceof Error ? e.message : String(e);
      // After any end the state is read: a refusal shown next to a send the server holds would say two things at once.
      const again = async (msg: () => string): Promise<'stale' | 'done'> => {
        this.setNote(id, { kind: 'again', text: msg });
        return (await this.settle(id)) ? 'done' : 'stale';
      };
      const failed = async (msg: () => string): Promise<'done'> => {
        this.setNote(id, { kind: 'failed', text: msg });
        await this.settle(id);
        return 'done';
      };
      if (code === 'execution_token_expired') return again(() => t('compose.send.old'));
      if (code === 'preview_stale' || code === 'changed' || code === 'execution_token_invalid' || code === 'no_recipient' || code === 'unknown_channel') return again(() => t('compose.send.again'));
      if (code === 'message_sending') {
        this.setNote(id, { kind: 'sending', text: () => t('compose.send.sending') });
        void this.settle(id);
        return 'open';
      }
      if (code === 'message_result_unknown') return unknown(true);
      if (code === 'send_failed') {
        // The server says the recipient the relay refused (`refused.address`) and, in its own words, the class of the reason; the screen says them in its own.
        const refused = (e instanceof ApiError ? (e.body?.refused as { address?: string } | undefined)?.address : undefined) || undefined;
        const reason = /\(([a-z]+)\)/.exec(text)?.[1] ?? '';
        if (reason === 'changed') return failed(() => t('compose.result.changed'));
        if (refused) return failed(() => `${t('compose.result.failed.title')} ${t('compose.result.refused', { address: refused })}`);
        return failed(() => t('compose.result.failed', { reason: t(`al.reason.${REASONS.includes(reason) ? reason : 'other'}` as 'al.reason.other') }));
      }
      if (code === 'forbidden') {
        const missing = (e instanceof ApiError ? (e.body?.missing as string[] | undefined) : undefined) ?? [];
        return failed(() => (missing.length ? t('compose.send.reader', { clusters: missing.join(', ') }) : t('compose.send.readerNoName')));
      }
      if (code === 'no_relay') return failed(() => t('compose.send.noRelay'));
      // Another tab sent this draft: its state is read, the screen says what became of it.
      if (code === 'already_sent') return (await this.settle(id)) ? 'done' : failed(() => t('compose.draft.sentRefused'));
      // The server answered with a refusal (a coded one, or a 4xx): nothing went. Only no answer, or a 5xx without a code (the client gives `http` to an answer that carries none), may be a send that went.
      if (e instanceof ApiError && e.status > 0 && (e.status < 500 || (code !== '' && code !== 'http'))) return failed(() => `${t('compose.result.failed.title')} ${text}`);
      // Anything else (the line cut, a 504 of a proxy, a code that is not known): the server may have gone on and sent. Only its state is asked, never a new post.
      return unknown(false);
    }
  }

  /** Starts a draft in the language of the screen and makes it the current one. */
  async start(template = '', more: Pick<MessageDraftBody, 'channels' | 'about'> = {}): Promise<MessageDraft> {
    // A list that was not read may hold a draft that this one would double: it is read first.
    if (this.drafts === null) await this.refresh();
    if (this.drafts === null) throw new Error(this.failed);
    const gen = this.gen;
    const d = await composeApi.addMessageDraft({ lang: prefs.lang, template, tz: zoneMinutes(), zone: zoneName(), ...more });
    if (gen !== this.gen) return d; // the account left meanwhile: its draft is not put in the list of the next one
    this.drafts = [d, ...(this.drafts ?? [])];
    this.open(d.id);
    return d;
  }

  /** The number of photos that the same object already has in the current draft (« a déjà 2 photos »). */
  taken(title: string): number {
    return (this.current?.pieces ?? []).filter((p) => p.title === title).length;
  }

  /** Adds a photo to the current draft, started if there is none. */
  async add(body: MessagePhotoBody): Promise<AddResult> {
    let id = 0;
    try {
      if (this.drafts === null) await this.refresh();
      const d = this.current ?? (await this.start());
      id = d.id;
      const photo = await this.line(d.id, async () => {
        const p = await composeApi.addMessagePhoto(d.id, body);
        await this.reread(d.id);
        return p;
      });
      return { ok: true, photo };
    } catch (e) {
      if (e instanceof ApiError && e.code === 'already_sent' && id) void this.settle(id);
      if (e instanceof ApiError) return { ok: false, status: e.status, code: e.code, msg: e.message };
      return { ok: false, status: 0, code: '', msg: e instanceof Error ? e.message : String(e) };
    }
  }
}

export const draft = new Compose();
