// The answer, the figures, the pill of the title and « Que faire ? » of In progress: the first case that applies. Pure: the words are
// given, no Svelte, no DOM, no clock. No threshold here: `late`, `stale`, `beyond`, `seen_open` and the advice are read as served.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { LiveWork, OperationsLive, UnitDef } from '../../../lib/api/operations';
import { count, hour, span, when } from '../../../lib/groupSay.ts';
import { adviceLevel } from '../../../lib/operations.ts';
import type { t, tn } from '../../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export type TodoLink = 'checks' | 'copies' | 'health' | 'moves';
export interface Todo { text: string; link?: TodoLink; /** The objects the sentence names, to be set off. */ strong?: string[] }
export interface Pill { words: string; level: 'ok' | 'warn' | 'bad' | 'mute' }
export interface LiveTop { pill: Pill; verdict: Verdict; items: TopItem[]; todo: Todo }

const at = (ms: number) => hour(ms / 1000);
const lasted = (ms: number) => span(ms / 1000);

/** A unit under the name it is called: the broker, the machine or the rack. */
export function unitName(def: UnitDef | undefined, id: string, words: Words): string {
  if (!def) return id;
  if (def.kind === 'broker') return words.t('opb.broker', { id: def.brokers[0] });
  return (def.kind === 'machine' ? def.machine : def.rack) || id;
}

/** The alert of the late unit as the server says it: sent, else no longer held back, else still to go out. */
export function lossAlert(live: OperationsLive): { unit: string; at: number; state: 'sent' | 'released' | 'due' } | undefined {
  const late = live.forecast?.late;
  if (!late || live.stale) return undefined;
  const { unit, notified_at, released_at, alert_at } = late;
  if (notified_at) return { unit, at: notified_at, state: 'sent' };
  if (released_at) return { unit, at: released_at, state: 'released' };
  return alert_at ? { unit, at: alert_at, state: 'due' } : undefined;
}

/** In progress with no reading of the direct: nothing is judged, neither while it comes nor when it failed. */
export function unjudged(live: OperationsLive | null | undefined, failed: boolean, words: Words): 'reading' | { niveau: 'mute'; texte: string } | undefined {
  if (live) return undefined;
  return failed ? { niveau: 'mute', texte: words.t('opb.follow.unread') } : 'reading';
}

/** The brokers away that nobody declared: those stopped first, then those catching up. */
export function awaySeen(live: OperationsLive) {
  const all = (live.seen_open ?? []).flatMap((g) => g.restarts.map((r) => ({ ...r, usual_ms: g.usual_ms })));
  return [...all.filter((r) => r.state === 'down'), ...all.filter((r) => r.state === 'catching_up')];
}

/** Whose alerts have left, or are no longer held back: a sending is said only when one is known. */
export function alertsGone(live: OperationsLive): { broker: number } | { unit: string; sent: boolean } | undefined {
  const out = awaySeen(live)[0];
  if (out && (live.seen_open ?? []).some((g) => g.alerts.sent > 0)) return { broker: out.broker };
  const loss = lossAlert(live);
  return loss && loss.state !== 'due' ? { unit: loss.unit, sent: loss.state === 'sent' } : undefined;
}

/** Back with a whole ISR, the check not concluded yet (a group is judged together): nothing is left to catch up. */
export const judging = (u: { state?: string; synced?: number }, left?: number): boolean => u.state === 'catching_up' && !!u.synced && !left;

/** After a load that did not answer, the reading held is a frozen one: nothing is forecast from it. */
export const asRead = (live: OperationsLive, failed: boolean): OperationsLive => (failed ? { ...live, stale: true } : live);

/** Something runs: the screen follows it closely. */
export const busy = (live: OperationsLive): boolean => live.operation?.state === 'active' || !!live.seen_open?.length || !!live.work?.length;

/** `failed`: the last load did not answer, what is given is the reading of `now`. */
export function topline(live: OperationsLive, now: number, words: Words, failed = false): LiveTop {
  const { t, tn } = words;
  const op = live.operation;
  const active = op?.state === 'active' ? op : undefined;
  const defs = new Map((op?.defs ?? []).map((d) => [d.id, d]));
  const name = (id: string) => unitName(defs.get(id), id, words);
  const names = (ids: string[] | undefined) => (ids ?? []).map(name).join(', ');
  const units = op?.units ?? [];
  const running = active ? [...units.filter((u) => u.state === 'down'), ...units.filter((u) => u.state === 'catching_up')] : [];
  const cur = running[0];
  const late = live.forecast?.late;
  const loss = lossAlert(live);
  const seen = awaySeen(live);
  const out = seen[0];
  const outName = out ? t('opb.broker', { id: out.broker }) : '';
  const work = live.work ?? [];
  const blocked: LiveWork[] = work.filter((w) => w.blocked);
  const over = active && active.beyond?.length ? running.length : 0;
  const finished = !!active && units.length > 0 && units.every((u) => u.state === 'checked' || u.state === 'worse' || u.state === 'marked');
  const planned = !active && !out && op?.state === 'programmed' ? op : undefined;
  const end = live.stale || failed ? undefined : live.forecast?.end_ms;
  const marked = units.filter((u) => u.state === 'marked').length;
  const review = active ? units.filter((u) => u.state === 'worse').length : 0;
  const byHand = marked ? tn(`opb.fig.marked.${active?.operation.unit ?? 'broker'}`, marked) : '';
  const read = failed ? t('opb.read', { time: at(now) }) : '';

  // With nothing going on, what the cluster still misses: neither green nor « nothing » over it, nor over what was not measured.
  const short = live.now ? Math.max(live.now.under_replicated, live.now.under_min_isr, live.now.offline) : undefined;
  const harm = !!live.now && !!(live.now.offline || live.now.under_min_isr);
  // A programmed operation or a work hides nothing of it: only an operation or a restart under way judges it its own way.
  const rest = !active && !out && short !== 0 ? (short === undefined ? 'mute' as const : harm ? 'bad' as const : 'warn' as const) : undefined;
  // Between two units, the operation explains nothing of a partition offline or under its minimum.
  const hurt = !!active && !cur && !out && harm;
  // The advice in doubt: a unit that can go with a reserve, or no unit that could be judged.
  const advice = active?.advice;
  const amber = !!advice && adviceLevel(advice) === 'warn';
  const doubt = amber && advice.kind === 'go' ? 'reserve' as const : amber && advice.kind === 'blocked' ? 'unjudged' as const : undefined;

  const pill = ((): Pill => {
    if (failed) return { words: read, level: 'mute' };
    const stuck = blocked.length + (late ? 1 : 0);
    // A unit left to review is red below: the pill is not green over it.
    const bad = !!(stuck || over || out || live.stale || hurt || review);
    const running_ = (active ? 1 : 0) + work.length;
    const text = out && !active ? tn('opb.pill.seen', seen.length)
      : running_ ? [t('opb.pill.running', { n: running_ }), stuck ? tn('opb.pill.blocked', stuck) : '', review ? t('opb.pill.review', { n: review }) : '', doubt ? t(`opb.pill.${doubt}`) : ''].filter(Boolean).join(', ')
      : t('opb.pill.none');
    return { words: text, level: bad ? 'bad' : rest ?? (doubt ? 'warn' : finished && short === undefined ? 'mute' : 'ok') };
  })();

  const verdict = ((): Verdict => {
    const say = (niveau: Verdict['niveau'], nom: string, texte = ''): Verdict => ({ niveau, nom: nom.charAt(0).toUpperCase() + nom.slice(1), texte });
    const note = active?.operation.note ?? '';
    if (failed) return say('mute', t('opb.verdict.unread'), read);
    if (live.stale) return say('bad', t('opb.verdict.stale'), live.at ? t('opb.verdict.stale.why', { time: at(live.at) }) : t('opb.verdict.stale.never'));
    if (active && out) return say('bad', t(out.state === 'down' ? 'opb.verdict.outside' : judging(out) ? 'opb.verdict.outside.judging' : 'opb.verdict.outside.back', { name: outName }), note);
    if (over) return say('bad', tn(`opb.verdict.over.${active!.operation.unit}`, over, { parallel: active!.operation.parallel }), note);
    if (late) return say('bad', t('opb.verdict.late', { name: name(late.unit) }), note);
    if (out) {
      const since = out.usual_ms ? t('opb.verdict.sinceUsual', { time: at(out.down), usual: lasted(out.usual_ms) }) : t('opb.verdict.since', { time: at(out.down) });
      return say('bad', t(out.state === 'down' ? 'opb.verdict.seen' : judging(out) ? 'opb.verdict.seen.judging' : 'opb.verdict.seen.back', { name: outName }), since);
    }
    if (blocked.length) {
      const since = blocked[0].blocked!.since;
      return say('bad', t('opb.verdict.blocked'), since ? t('opb.verdict.blocked.since', { time: when(since / 1000, now / 1000) }) : '');
    }
    if (cur) return say(doubt ? 'warn' : 'note', t(cur.state === 'down' ? 'opb.verdict.down' : judging(cur, live.impact?.[cur.unit]?.missing.left) ? 'opb.verdict.judging' : 'opb.verdict.catching', { name: name(cur.unit) }), [doubt && t(`opb.pill.${doubt}`), note].filter(Boolean).join(', '));
    // One judgement: a unit left to review is not « all done ».
    if (finished && review) return say('bad', tn('opb.verdict.review', review), [byHand, note].filter(Boolean).join(', '));
    if (hurt) {
      const n = live.now!;
      const worst = n.offline || n.under_min_isr;
      return say('bad', `${tn('opb.fig.partitions', worst, { n: count(worst) })} ${t(n.offline ? 'opb.fig.offline' : 'opb.fig.refuse')}`, note);
    }
    // Marked by hand: nothing was checked, so it is not green.
    if (finished && byHand) return say('note', t('opb.verdict.done'), [byHand, note].filter(Boolean).join(', '));
    // Its copies are not measured: done, and not green.
    if (finished) return say(short === undefined ? 'note' : 'ok', t('opb.verdict.done'), note);
    if (doubt) return say('warn', t(`opb.verdict.${doubt}`), note);
    if (active) return say('note', t(advice?.kind === 'go' ? 'opb.verdict.go' : 'opb.verdict.running'), note);
    if (work.length) return say(rest ?? 'note', tn('opb.verdict.work', work.length));
    const next = planned?.operation.start;
    return say(rest ?? 'note', t('opb.verdict.idle'), next ? t('opb.verdict.next', { time: when(next / 1000, now / 1000) }) : '');
  })();

  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `operations-live-${id}`, valeur, libelle, ...more });
  // The partitions that the worst measured fact counts; nothing when nothing is measured.
  const partitions = (): TopItem[] => {
    const n = live.now;
    if (!n) return [];
    const part = (v: number, label: string, more: Partial<TopItem> = {}) => [tile('partitions', tn('opb.fig.partitions', v, { n: count(v) }), label, more)];
    if (n.offline) return part(n.offline, t('opb.fig.offline'), { niveau: 'bad' });
    if (n.under_min_isr) return part(n.under_min_isr, t('opb.fig.refuse'), { niveau: 'bad' });
    const c = n.under_replicated ? n.copies : undefined;
    const label = c ? tn('opb.fig.copies', c.left, { left: c.left, of: c.of }) : t('opb.fig.short');
    return part(n.under_replicated, label);
  };
  const ringing = (live.seen_open ?? []).reduce((n, g) => n + g.alerts.open, 0);
  const stuckTile = (): TopItem | undefined => {
    if (!blocked.length) return undefined;
    const since = blocked[0].blocked!.since;
    return tile('blocked', tn('opb.fig.blocked', blocked.length), since ? t('opb.verdict.blocked.since', { time: at(since) }) : t('opb.verdict.blocked'), { niveau: 'bad' });
  };

  const items = ((): TopItem[] => {
    if (planned) {
      const o = planned.operation;
      const total = planned.defs?.length ?? 0;
      const every = o.parallel === 2 ? t('opb.fig.every2') : t(`opb.fig.every.${o.unit}`);
      const most = Math.max(0, ...Object.values(live.impact ?? {}).map((i) => i.missing.of));
      const l = [tile('units', tn(`opb.unit.${o.unit}`, total), every)];
      l.push(end
        ? tile('end', lasted(end - o.start), t('opb.fig.planned.duration', { time: at(end) }))
        : tile('end', lasted(o.end - o.start), t('opb.fig.planned.window', { time: at(o.end) })));
      // A partition offline or under its minimum now takes the place of what the operation would touch.
      if (harm) l.push(...partitions());
      else if (most) l.push(tile('partitions', tn('opb.fig.partitions', most, { n: count(most) }), t('opb.fig.planned.partitions')));
      return l;
    }
    if (active) {
      const o = active.operation;
      const done = units.filter((u) => u.state === 'checked').length;
      const l = [tile('done', t('opb.fig.of', { done, of: units.length }), [review ? tn('opb.fig.toReview', review) : t(`opb.fig.done.${o.unit}`), byHand].filter(Boolean).join(', '), review ? { niveau: 'bad' } : {})];
      if (failed || (live.stale && live.at)) l.push(tile('end', t('opb.fig.frozen', { time: at(failed ? now : live.at!) }), t('opb.fig.frozen.label'), { niveau: 'bad' }));
      else if (end) {
        const left = o.end - end;
        l.push(tile('end', t(live.forecast?.earliest ? 'opb.fig.endEarliest' : 'opb.fig.end', { time: at(end) }), t(left < 0 ? 'opb.fig.after' : 'opb.fig.before', { span: lasted(Math.abs(left)) }), left < 0 ? { niveau: 'bad' } : {}));
      } else if (!finished) l.push(tile('end', t('opb.fig.unknownEnd'), t('opb.fig.deadline', { time: at(o.end) }), late ? { niveau: 'bad' } : {}));
      l.push(...partitions());
      // Absent is not a count of zero.
      const gone = alertsGone(live);
      const held = live.held
        ? tile('held', tn('opb.fig.held', live.held.length), !gone ? t('opb.fig.held.label') : 'broker' in gone ? t('opb.fig.held.outside', { name: outName }) : t(gone.sent ? 'opb.fig.held.outside' : 'opb.fig.held.released', { name: name(gone.unit) }))
        : tile('held', t('opb.fig.held.unknown'), t('opb.fig.held.none'));
      l.push(stuckTile() ?? held);
      return l;
    }
    if (out) return [...partitions(), tile('alerts', tn('opb.fig.ringing', ringing), tn('opb.fig.ringing.label', ringing), ringing ? { niveau: 'bad' } : {})];
    const moving = work.find((w) => w.of);
    if (!moving) return short ? partitions() : [];
    const l = [tile('work', t('opb.fig.work.done', { done: count(moving.done ?? 0), of: count(moving.of!) }), t('opb.fig.work.label'))];
    if (moving.end_ms) l.push(tile('end', t('opb.fig.end', { time: when(moving.end_ms / 1000, now / 1000) }), ''));
    const stuck = stuckTile();
    if (stuck) l.push(stuck);
    return [...l, ...partitions()];
  })();

  const todo = ((): Todo => {
    const join = (...l: (string | false | undefined)[]) => l.filter(Boolean).join(' ');
    if (failed) return { text: t('opb.todo.unread', { time: at(now) }) };
    if (live.stale && (active || out)) return { text: live.at ? t('opb.todo.stale', { time: at(live.at) }) : t('opb.todo.stale.never'), link: 'health' };
    if (!active && out) return { text: t('opb.todo.seen', { name: outName }) };
    if (!active) {
      if (blocked.length) return { text: t('opb.todo.work'), link: 'moves' };
      if (short) return { text: tn('opb.todo.short', short, { n: count(short) }), link: 'copies' };
      if (planned) return { text: t('opb.todo.planned'), link: 'checks' };
      if (work.length) return { text: t('opb.todo.running') };
      return { text: t(short === undefined ? 'opb.todo.unmeasured' : 'opb.todo.nothing') };
    }
    // The next unit to stop, as forecast.
    const next = [...(live.forecast?.units ?? [])].filter((u) => u.down).sort((a, b) => a.down! - b.down!)[0];
    const then = next && t('opb.todo.next', { name: name(next.unit), time: at(next.down!) });
    const tail = [blocked.length > 0 && t('opb.todo.work'), end !== undefined && end > active.operation.end && t('opb.todo.deadline')];
    const link: TodoLink | undefined = blocked.length ? 'moves' : undefined;
    const answer = (...l: (string | false | undefined)[]): Todo => ({ text: join(...l, ...tail), ...(link ? { link } : {}) });
    if (out) return answer(t('opb.todo.outside', { name: outName }));
    if (late) {
      const down = units.find((u) => u.unit === late.unit)?.down ?? late.since;
      return answer(t('opb.todo.late', { name: name(late.unit), span: lasted(now - down), usual: lasted(late.usual_ms) }), loss && t(loss.state === 'sent' ? 'opb.todo.alertGone' : loss.state === 'released' ? 'opb.todo.alertReleased' : 'opb.todo.alertDue', { time: at(loss.at) }), next && t('opb.todo.untouched', { name: name(next.unit) }));
    }
    if (hurt) return { text: join(tn('opb.todo.short', short!, { n: count(short!) }), ...tail), link: 'copies' };
    switch (advice?.kind) {
      case 'over':
        return answer(t('opb.todo.over', { units: names(advice.beyond) }));
      case 'wait_isr':
      case 'wait_leaders': {
        if (cur?.state === 'down') return answer(t('opb.todo.restarting', { units: name(cur.unit) }), then);
        const who = names(advice.touch) || (cur ? name(cur.unit) : '');
        return answer(t(advice.kind === 'wait_isr' ? 'opb.todo.waitIsr' : 'opb.todo.waitLeaders', { units: who }), then);
      }
      case 'go':
        return answer(t('opb.todo.go', { units: names(advice.go) }), doubt && t('operation.advice.reserve'));
      case 'blocked':
        return answer(t(doubt ? 'operation.advice.unjudged' : 'opb.todo.blocked'));
      case 'done':
        return answer(t('opb.todo.done'));
      default:
        return cur ? answer(t('opb.todo.restarting', { units: name(cur.unit) }), then) : answer(t('opb.todo.running'));
    }
  })();

  const strong = [...new Set([outName, ...(op?.defs ?? []).map((d) => name(d.id))])].filter((n) => n && todo.text.includes(n));

  return { pill, verdict, items, todo: strong.length ? { ...todo, strong } : todo };
}
