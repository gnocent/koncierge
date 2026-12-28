// Seeing an alert and taking it: one alert, a cause with what follows it, or those of a type. Only those that nobody has
// taken are sent, since the server replaces who had taken one; "take over" is for the one alert already taken.
import { api, ApiError, type FollowedAlert } from '../../lib/api';
import { alertError, untakenLinked, writeRefused } from '../../lib/alerts';
import { t, tn } from '../../lib/i18n';

/** What the page lends: its reader, the one request at a time, the mark of a full disk, and the reading made again. */
export interface TakePage {
  readonly cluster: string;
  readonly me: string;
  busy: boolean;
  writeBlocked: boolean;
  reload(): void;
}

/** What the button of a root takes: the root only when nobody has it, and the linked alerts nobody has taken. */
const toTake = (a: FollowedAlert) => [...(a.episode && !a.episode.taken ? [a.episode.id] : []), ...untakenLinked(a.linked)];

export class Take {
  /** The episode, or the type, whose word is being typed. */
  claiming = $state<number | null>(null);
  claimingKind = $state<string | null>(null);
  word = $state('');
  failure = $state('');
  /** Said under the card of a root that was taken alone, because an alert linked to it had closed. */
  note = $state<{ ep: number; text: string } | null>(null);
  #page: TakePage;

  constructor(page: TakePage) {
    this.#page = page;
  }

  open(episode: number) {
    this.claiming = episode;
    this.word = this.failure = '';
  }

  openGroup(kind: string) {
    this.claimingKind = kind;
    this.word = this.failure = '';
  }

  label(a: FollowedAlert) {
    const n = untakenLinked(a.linked).length;
    if (!n) return a.episode?.taken ? t('al.take.again') : t('al.take');
    return a.episode?.taken ? tn('al.take.linked', n, { n }) : tn('al.take.root', n, { n });
  }

  /** Notes that the person saw an episode; false when it could not be: a refusal for want of room is said. */
  async seen(episode: number) {
    try {
      await api.alertSeen(episode);
      return true;
    } catch (e) {
      if (writeRefused(e)) this.#page.writeBlocked = true;
      return false;
    }
  }

  /** Opening the detail of an alert notes that the person saw it, the first time only. */
  async markSeen(a: FollowedAlert) {
    const ep = a.episode;
    if (!ep || ep.seen.some((v) => v.user === this.#page.me)) return;
    if (await this.seen(ep.id)) this.#page.reload();
  }

  async one(a: FollowedAlert) {
    const ep = a.episode;
    if (!ep || this.#page.busy) return;
    await this.#send(async (note) => {
      const cluster = this.#page.cluster;
      // A root taken with the alerts linked to it that nobody has taken; a root already taken is not taken again here.
      const ids = toTake(a);
      try {
        await api.alertTake({ cluster, ids: ids.length ? ids : [ep.id], note });
        this.note = null;
      } catch (e) {
        // Everything or nothing is taken: a linked alert closed since the list was read refuses all, and the root alone is taken.
        if (!(e instanceof ApiError && e.status === 409 && ids.length > 1 && ids[0] === ep.id)) throw e;
        await api.alertTake({ cluster, ids: [ep.id], note });
        this.note = { ep: ep.id, text: t('al.take.fallback') };
      }
      this.claiming = null;
    });
  }

  /** Takes the alerts of a type that nobody has taken, with one word. */
  async group(ids: number[]) {
    if (this.#page.busy) return;
    await this.#send(async (note) => {
      await api.alertTake({ cluster: this.#page.cluster, ids, note });
      this.claimingKind = null;
    });
  }

  async #send(run: (note: string) => Promise<void>) {
    const note = this.word.trim();
    if (!note || [...note].length > 200) {
      this.failure = t('al.take.required');
      return;
    }
    this.#page.busy = true;
    this.failure = '';
    try {
      await run(note);
      this.#page.reload();
    } catch (e) {
      if (writeRefused(e)) this.#page.writeBlocked = true;
      this.failure = writeRefused(e) ? t('al.write.off') : alertError(e);
      // An alert that is no longer going on: nothing was taken, and the list is read again.
      if (e instanceof ApiError && e.status === 409) {
        this.failure = t('al.err.take.conflict');
        this.#page.reload();
      }
    } finally {
      this.#page.busy = false;
    }
  }
}
