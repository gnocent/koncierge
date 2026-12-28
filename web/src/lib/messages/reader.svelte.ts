// The reading of messages: one place that asks the server, keeps what it answered and drops what a newer reading made
// useless. What decides to read (the address, a click) is the screen's; what a reading is, is here.
import { api, ApiError, type KeyFormat, type MessagePage, type ReadProgress, type ValueFormat } from '../api';

/** A reading that lasts this long (ms) shows how far it is: a quick one never does. */
const SLOW_MS = 600;
/** How often the progress is asked while a reading goes on. */
const PROGRESS_MS = 500;

/** What names a reading, for its progress and its stop: the server takes letters, digits, `-` and `_`. */
const newId = () => `r${Math.random().toString(36).slice(2, 12)}${Date.now().toString(36)}`;

/** What a reading asks, as the address says it. Undefined members are left out of the request. */
export interface ReadRequest {
  /** Also asks where the consumer groups stand, once the messages are read. */
  readers?: 1;
  cluster: string;
  name: string;
  /** A partition, or `all` for every partition. */
  partition: number | 'all';
  /** With `all`: the subset of the partitions to read, `5,8-15`. */
  parts?: string;
  offset?: number;
  from?: number;
  until?: number;
  /** The duration (`-PT24H`) that `from` was counted from when « Lire » was clicked: the date is what is asked, the span is what a saved reading keeps. */
  span?: string;
  untilOffset?: number;
  around?: number;
  before?: number;
  after?: number;
  cursor?: string;
  key: string;
  value: string;
  header: string;
  field: string;
  decoded: string;
  /** The JSON of the blocks of `where`, or nothing. */
  where?: string;
  limit: number;
  /** The last N messages of the topic (or of the partition): the reading has no other place. */
  last?: number;
  /** The format that the keys are read in (`auto` is none): not a filter, but another reading. */
  keyAs?: KeyFormat | '';
  /** The decoding forced on the values (`value_as`), for a registry that does not answer: not a filter, another reading. */
  valueAs?: ValueFormat | '';
  /** The context of the registry whose identifiers the reading follows (`schema_context`), none for the default one: another reading, not a filter. */
  schemaContext?: string;
}

export class Reader {
  page = $state.raw<MessagePage | null>(null);
  loading = $state(false);
  /** What the page that is shown answers, and when it came back (ms): the line that says what was read. */
  done = $state.raw<{ request: ReadRequest; at: number; /** How long it took; absent for a reading brought back. */ ms?: number } | null>(null);
  failure = $state('');
  /** The code of the refusal that the server gave (`value_as_masked`...), for the screen to say it in its words; empty for any other failure. */
  failureCode = $state('');
  /** The reading goes on past SLOW_MS: its progress is asked and shown. */
  slow = $state(false);
  progress = $state.raw<ReadProgress | null>(null);
  /** « Arrêter et garder » was clicked: the reading hands back what it found. */
  stopping = $state(false);
  /** The most messages the reading in progress keeps. */
  limit = $state(0);
  private ctrl: AbortController | undefined;
  private id = '';
  private asked: ReadRequest | undefined;
  private later: ReturnType<typeof setTimeout> | undefined;
  private every: ReturnType<typeof setInterval> | undefined;
  /** The request of the reading that was made last, to leave alone an address that says what was just read. */
  private last = '';

  /** The address moved (a link, the Back button, a move of the screen): it is read, unless it says what was just read. */
  readAddress(r: ReadRequest) {
    if (JSON.stringify({ ...r, span: undefined }) !== this.last) this.read(r);
  }

  /** Reads: a reading in progress is given up for this one. */
  read(r: ReadRequest) {
    this.last = JSON.stringify({ ...r, span: undefined });
    this.ctrl?.abort();
    const ctrl = (this.ctrl = new AbortController());
    this.loading = true;
    this.failure = this.failureCode = '';
    const id = (this.id = newId());
    this.asked = r;
    this.limit = r.last ?? r.limit;
    this.watch(id, ctrl);
    // Around an offset the window is the reading's own: an offset, a date or an end with it would be refused.
    // Every partition has dates only: an offset means nothing without a partition, and the server refuses it.
    const place =
      r.last !== undefined
        ? { last: r.last }
        : r.partition === 'all'
          ? { from: r.from, until: r.until, cursor: r.cursor }
          : r.around === undefined
            ? { offset: r.offset, from: r.from, until: r.until, until_offset: r.untilOffset }
            : { around: r.around, before: r.before, after: r.after };
    const started = Date.now();
    api
      .messages(r.cluster, r.name, { partition: r.partition === 'all' ? r.parts : r.partition, ...place, key: r.key, value: r.value, header: r.header || undefined, field: r.field || undefined, decoded: r.decoded || undefined, where: r.where || undefined, key_as: r.keyAs || undefined, value_as: r.valueAs || undefined, schema_context: r.schemaContext || undefined, limit: r.last ?? r.limit, readers: r.readers, id }, ctrl.signal)
      .then((p) => {
        if (ctrl.signal.aborted) return;
        this.end();
        this.page = p;
        this.done = { request: r, at: Date.now(), ms: Date.now() - started };
        this.loading = false;
      })
      .catch((e) => {
        if (ctrl.signal.aborted) return;
        this.end();
        this.page = null;
        this.done = null;
        this.loading = false;
        this.failure = (e as Error).message;
        this.failureCode = e instanceof ApiError ? e.code : '';
      });
  }

  /** Brings back a reading that was kept: what it answered is shown again, and nothing is read from the cluster. */
  restore(r: ReadRequest, page: MessagePage, at: number) {
    this.ctrl?.abort();
    this.end();
    this.last = JSON.stringify({ ...r, span: undefined });
    this.page = page;
    this.done = { request: r, at };
    this.loading = false;
    this.failure = this.failureCode = '';
  }

  /** Past SLOW_MS the progress is asked, by partition, until the reading is over. */
  private watch(id: string, ctrl: AbortController) {
    this.end();
    this.later = setTimeout(() => {
      const ask = () =>
        this.asked &&
        api
          .messagesProgress(this.asked.cluster, this.asked.name, id, ctrl.signal)
          .then((p) => {
            if (!ctrl.signal.aborted && this.id === id) this.progress = p;
          })
          .catch(() => undefined);
      this.slow = true;
      void ask();
      this.every = setInterval(ask, PROGRESS_MS);
    }, SLOW_MS);
  }

  /** The reading is over, or given up: no more progress to ask. */
  private end() {
    clearTimeout(this.later);
    clearInterval(this.every);
    this.slow = this.stopping = false;
    this.progress = null;
  }

  /** « Arrêter et garder »: the reading in progress hands back what it found, and the request that runs it brings the page. */
  stopKeep() {
    if (!this.asked || this.stopping) return;
    this.stopping = true;
    api.messagesStop(this.asked.cluster, this.asked.name, this.id).catch(() => (this.stopping = false));
  }

  /** Gives up the reading in progress, and keeps what is shown. */
  stop() {
    this.ctrl?.abort();
    this.end();
  }

  /** Nothing is read: nothing is shown. */
  clear() {
    this.last = '';
    this.stop();
    this.page = null;
    this.done = null;
    this.loading = false;
    this.failure = this.failureCode = '';
  }
}
