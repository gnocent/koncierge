<script lang="ts">
  // A new group, empty and already positioned, beside the one of production, which is not touched: to replay or to test without stopping anything.
  // The form works out the positions and shows them before the preview: from where the group stands now, from the start or the end of the log (the
  // extent that the last reading gives, dated), from a date (a first preview resolves it, never run), or from a plan imported from a file. The
  // request that is run always carries these positions, never a bound: what is written is what the preview showed.
  import { untrack } from 'svelte';
  import { api, type ActionBody, type ActionPlan } from '../lib/api';
  import { dateTime, num } from '../lib/format';
  import { localMoment } from '../lib/localDate';
  import { t, tn } from '../lib/i18n';
  import { PLAN_ROWS } from '../lib/groupGestures';
  import { noteText } from '../lib/actions';
  import type { PlanLine } from '../lib/planCsv';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';
  import PlanImport from './PlanImport.svelte';

  type Start = 'like' | 'start' | 'end' | 'date' | 'import';
  type Pos = { topic: string; partition: number; offset: number };

  let {
    cluster,
    group,
    topics,
    initial,
    onclose,
  }: {
    cluster: string;
    /** The group the positions are taken from (its own, from the start or the end of the log, a date or a file). */
    group: string;
    /** Its topics. */
    topics: string[];
    /** A plan the assistant prepared: the form starts from it. */
    initial?: ActionBody;
    onclose: () => void;
  } = $props();

  const seed = untrack(() => (initial?.kind === 'offsets.reset' && initial.fresh ? initial : undefined));
  let name = $state(untrack(() => seed?.group ?? ''));
  let start = $state<Start>(untrack(() => (seed?.to === 'positions' ? 'import' : seed?.to?.startsWith('date:') ? 'date' : 'like')));
  let picked = $state<string[]>(untrack(() => (seed?.topics?.length ? seed.topics.filter((x) => topics.includes(x)) : [...topics])));
  let date = $state('');
  let resolved = $state.raw<{ positions: Pos[]; at: number | null } | null>(
    untrack(() => (seed?.positions?.length ? { positions: seed.positions, at: null } : null)),
  );
  let failed = $state('');
  let working = $state(false);
  let importing = $state(false);

  const when = $derived(localMoment(date));
  const starts = $derived<Choice<Start>[]>([
    { value: 'like', text: t('action.fresh.start.like', { group }) },
    { value: 'start', text: t('action.fresh.start.start') },
    { value: 'end', text: t('action.fresh.start.end') },
    { value: 'date', text: t('action.fresh.start.date') },
    { value: 'import', text: t('action.fresh.start.import') },
  ]);

  // The positions of the three starts that read the cluster as it is: re-worked when the start or the topics change.
  $effect(() => {
    const mode = start;
    const names = [...picked];
    if (mode === 'date' || mode === 'import') return;
    const ctrl = new AbortController();
    untrack(() => {
      resolved = null;
      failed = '';
      working = true;
    });
    (async () => {
      try {
        if (mode === 'like') {
          const d = await api.group(cluster, group, undefined, ctrl.signal);
          const all = d.positions ?? [];
          if (all.length < d.positions_total) throw new Error(t('action.fresh.like.cut', { n: num(d.positions_total) }));
          resolved = { positions: all.filter((p) => p.commit !== undefined && names.includes(p.topic)).map((p) => ({ topic: p.topic, partition: p.partition, offset: p.commit as number })), at: d.at };
        } else {
          const logs = await Promise.all(names.map((n) => api.topicLog(cluster, n, undefined, ctrl.signal)));
          const out: Pos[] = [];
          logs.forEach((l, i) => {
            for (const p of l.partitions) {
              const offset = mode === 'start' ? p.start : p.end;
              if (offset === undefined) throw new Error(t('action.fresh.log.unread', { topic: names[i], partition: p.partition }));
              out.push({ topic: names[i], partition: p.partition, offset });
            }
          });
          resolved = { positions: out, at: logs.reduce((m, l) => Math.min(m, l.at), Infinity) };
        }
      } catch (e) {
        if (!ctrl.signal.aborted) failed = (e as Error).message;
      } finally {
        if (!ctrl.signal.aborted) working = false;
      }
    })();
    return () => ctrl.abort();
  });

  // A date: a first preview, with the date as target, gives the position of each partition at that instant; it is never run. It must
  // give one for every partition of the topics chosen: a partition without an answer, or a preview cut, is said and blocks, never left out.
  let seq = 0;
  let debounce: ReturnType<typeof setTimeout> | undefined;
  async function resolveDate() {
    clearTimeout(debounce); // a click does not leave the pending timer to ask again, and to blank the positions just shown
    if (!Number.isFinite(when.ms) || !picked.length) return;
    const mine = ++seq;
    working = true;
    failed = '';
    resolved = null;
    try {
      const p: ActionPlan = await api.actionPlan(cluster, { kind: 'offsets.reset', group: name.trim() || group, fresh: true, topics: picked, to: `date:${when.ms}` });
      if (mine !== seq) return;
      if ((p.changes_total ?? 0) > (p.changes?.length ?? 0)) throw new Error(t('action.fresh.date.cut', { max: num(PLAN_ROWS), n: num(p.changes_total ?? 0) }));
      // What only the date asks is not a refusal (it is never run, and the name is judged by the preview that follows): the rest is.
      const refusals = (p.blockers ?? []).filter((n) => n.code !== 'fresh_positions_only' && n.code !== 'group_exists');
      if (refusals.length) throw new Error(refusals.map((n) => noteText('blocker', n)).join(' '));
      const lines = p.changes ?? [];
      if (!lines.length || lines.some((c) => c.new < 0)) throw new Error(t('action.blocker.fresh_date_unresolved', { detail: '' }));
      resolved = { positions: lines.map((c) => ({ topic: c.topic, partition: c.partition, offset: c.new })), at: when.ms };
    } catch (e) {
      if (mine === seq) failed = (e as Error).message;
    } finally {
      if (mine === seq) working = false;
    }
  }
  $effect(() => {
    // The date, the topics or the name changed: the positions shown are no more those of the form, they are worked out again.
    if (start !== 'date') {
      untrack(() => seq++); // an answer of the date still on its way is not for this start
      return;
    }
    const ready = Number.isFinite(when.ms) && picked.length > 0;
    void name;
    untrack(() => {
      seq++;
      resolved = null;
      failed = '';
      working = false;
    });
    if (!ready) return;
    debounce = setTimeout(() => untrack(resolveDate), 400);
    return () => clearTimeout(debounce);
  });

  function fromFile(lines: PlanLine[]) {
    importing = false;
    resolved = { positions: lines.map((l) => ({ topic: l.topic, partition: l.partition, offset: l.offset })), at: null };
  }

  const positions = $derived(resolved?.positions ?? []);
  const byTopic = $derived.by(() => {
    const m = new Map<string, number>();
    for (const p of positions) m.set(p.topic, (m.get(p.topic) ?? 0) + 1);
    return [...m];
  });
  const request = $derived.by((): ActionBody | null => {
    if (!name.trim() || !positions.length) return null;
    return {
      kind: 'offsets.reset',
      group: name.trim(),
      fresh: true,
      topics: byTopic.map(([x]) => x),
      to: 'positions',
      positions,
      ...(start === 'like' ? { source: group } : {}),
    };
  });
  const label = (p: ActionPlan) => (p.changes?.length ? tn('action.fresh.confirm', p.changes_total ?? p.changes.length, { name: name.trim() }) : t('action.fresh.confirm.none'));
</script>

<ActionPanel {cluster} title={t('action.fresh.title', { group })} {request} {label} help={t('action.fresh.help', { group })} previewFirst={!!seed && !!request} {onclose}>
  <label class="grow">{t('action.fresh.name')}<input type="text" autocomplete="off" spellcheck="false" bind:value={name} placeholder={t('action.fresh.name.free')} data-testid="fresh-name" /></label>
  <Blocks label={t('action.fresh.start')} choices={starts} value={start} onchange={(v: Start) => (start = v)} name="fresh-start" />
  {#if start === 'start' || start === 'end'}
    <p class="note" data-testid="fresh-bound-say">{t(start === 'start' ? 'action.fresh.start.start.say' : 'action.fresh.start.end.say')}</p>
  {/if}
  {#if start !== 'import' && topics.length > 1}
    <NamePicker title={t('action.offsets.topics')} names={topics} {picked} onchange={(v) => (picked = v)} name="fresh-topics" />
  {/if}
  {#if start === 'date'}
    <label>{t('action.reset.date')}<input type="datetime-local" step="1" bind:value={date} data-testid="fresh-date" /></label>
    <p class="note" data-testid="fresh-date-limit">{t('action.fresh.date.limit', { max: num(PLAN_ROWS) })}</p>
    <div class="acts"><button type="button" class="act" disabled={!Number.isFinite(when.ms) || !picked.length || working} onclick={resolveDate} data-testid="fresh-date-resolve">{t('action.fresh.date.resolve')}</button></div>
  {/if}
  {#if start === 'import'}
    <p class="note"><button type="button" class="link" onclick={() => (importing = !importing)} data-testid="fresh-import-open">{t('action.import.open')}</button></p>
    {#if importing}<PlanImport {cluster} {topics} onfill={fromFile} onclose={() => (importing = false)} />{/if}
  {/if}
  {#if working}<p class="muted loading">{t('common.loading')}</p>{/if}
  {#if failed}<p class="banner warn small" role="alert" data-testid="fresh-error">{t('common.error', { msg: failed })}</p>{/if}
  {#if positions.length}
    <p class="sum" data-testid="fresh-positions" data-count={positions.length}>
      <strong>{tn('action.fresh.written', positions.length)}</strong>
      {#each byTopic as [topic, n] (topic)}<span data-testid="fresh-topic" data-topic={topic}>· {topic}&nbsp;: {tn('unit.partitions', n)}</span>{/each}
      <span>· {t('action.fresh.untouched', { group })}</span>
      {#if resolved?.at}<span class="muted" data-testid="fresh-read-at">· {t('action.fresh.read', { at: dateTime(resolved.at, true) })}</span>{/if}
    </p>
    {#if start === 'end'}<p class="note" data-testid="fresh-end-say">{t('action.fresh.end.read')}</p>{/if}
  {/if}
</ActionPanel>

<style>
  .grow {
    flex: 1 1 18rem;
  }
  .sum {
    flex: 1 1 100%;
    margin: 0;
    font-variant-numeric: tabular-nums;
  }
  .sum span {
    margin-left: var(--s1);
  }
  .note {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .acts {
    flex: 1 1 100%;
    display: flex;
    gap: var(--s2);
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    text-decoration: underline;
  }
</style>
