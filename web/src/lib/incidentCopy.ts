// « Copier le constat » (figure 8 of the mock-up) on a problem or an alert: the text of photoText.ts, with what stood close in time read from the
// chronicle. The chronicle is read once, on the first gesture on the button (hover, focus), never when the list is drawn; until it has come the
// text waits for it (and says so when it fails); it never says what caused what. The « Où regarder ensuite » lines are the checks of « Que faire »,
// read at the same moment the same way (the catalog alone for a past date, the figures of the last pass otherwise).
import { api, chronicleApi, type ChronicleBefore, type RemedyEntry } from './api';
import { zoneMinutes } from './draft.svelte';
import { dateTime, timeOfDay } from './format';
import { tk } from './i18n';
import { beforeObject } from './justBefore';
import { incidentText, type Clock, type IncidentText } from './photoText';
import { remedyText, remedyVars } from './remedy';

/** The zone said after a date: UTC, UTC+1, UTC+5:30. */
function zone(): string {
  const m = zoneMinutes();
  if (m === 0) return 'UTC';
  const a = Math.abs(m);
  return `UTC${m < 0 ? '-' : '+'}${Math.floor(a / 60)}${a % 60 ? `:${String(a % 60).padStart(2, '0')}` : ''}`;
}

const clock: Clock = { hour: (ms) => timeOfDay(ms), stamp: (ms) => dateTime(ms), zone };

export interface Constat {
  /** Starts the readings (chronicle, checks), once; a failed one is tried again at the next gesture. */
  warm: () => void;
  /** The text once what was asked at the first gesture has come (or failed, and the text says it). */
  copy: () => Promise<string>;
}

/** What names the object of the problem (as `beforeObject` takes it) and the date it began, when it has one. */
export interface ConstatAbout {
  kind: string;
  subject?: string;
  items?: { name: string }[];
  total: number;
  since?: number;
}

/** The problem whose « Que faire » is read: its id, and whether the view is past (the catalog alone, as the box does). */
export interface ConstatRemedy {
  id: () => string;
  past: () => boolean;
}

export function constat(cluster: () => string, about: ConstatAbout, text: () => Omit<IncidentText, 'cluster' | 'before' | 'checks'>, remedy?: ConstatRemedy): Constat {
  let before: ChronicleBefore | null = null;
  let beforeFailed = false;
  let checksFailed = false;
  let checks: string[] = [];
  let pending: Promise<void> | null = null;

  async function readBefore() {
    if (!about.since) return;
    const o = beforeObject(about.kind, about.subject, about.items, about.total);
    try {
      before = (await chronicleApi.chronicle(cluster(), { kind: o.kind, name: o.name, before: about.since, back: '30m', near: 'near' })).before ?? null;
      beforeFailed = false;
    } catch {
      beforeFailed = true;
      throw new Error('chronicle');
    }
  }

  async function readChecks() {
    if (!remedy) return;
    const k = about.kind;
    let r: RemedyEntry[];
    try {
      r = remedy.past() ? await api.remedyCatalog(k).then((c) => c.items.find((i) => i.kind === k)?.entries ?? []) : await api.remedies(cluster(), remedy.id()).then((x) => x.entries);
      checksFailed = false;
    } catch {
      checksFailed = true;
      throw new Error('checks');
    }
    const out: string[] = [];
    for (const e of r.filter((x) => x.layer === 'check')) {
      if (e.gestures?.length) for (const g of e.gestures) out.push(tk(`remedy.${e.code}.do`, remedyVars(g.params, g.item), remedyText(e.code)));
      else out.push(tk(`remedy.${e.code}`, remedyVars(e.params), e.code));
    }
    checks = out;
  }

  function warm(): Promise<void> {
    if (!pending) {
      const p = Promise.allSettled([readBefore(), readChecks()]).then((rs) => {
        // A reading that failed is tried again at the next gesture.
        if (rs.some((x) => x.status === 'rejected') && pending === p) pending = null;
      });
      pending = p;
    }
    return pending;
  }

  return {
    warm() {
      void warm();
    },
    async copy() {
      await warm();
      return incidentText({ ...text(), cluster: cluster(), checks, checksFailed, before, beforeFailed }, clock, (k, v) => tk(k, v ?? {}, k));
    },
  };
}
