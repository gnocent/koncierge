<script lang="ts">
  // Jump over the blocking message of several partitions of one topic in one gesture: one preview, one line for each partition, one journal
  // entry. Each moves forward by one offset (the count is of offsets, as for a jump of one partition). A partition whose position the retention
  // has passed cannot be jumped (the next message that can be read is the start of the log): the preview names it, and a click takes it out of
  // the gesture, never silently.
  import { untrack } from 'svelte';
  import { totals } from '../lib/actions';
  import { resetFileText } from '../lib/groupGestures';
  import type { ActionBody, ActionPlan, Position } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { clusters } from '../lib/clusters.svelte';
  import ActionPanel from './ActionPanel.svelte';
  import PlanExport from './PlanExport.svelte';
  import StreamsWarning from './StreamsWarning.svelte';

  let {
    cluster,
    group,
    topic,
    partitions,
    positions = [],
    initial,
    onclose,
  }: {
    cluster: string;
    group: string;
    topic: string;
    /** The partitions the gesture starts on: those that stand still. */
    partitions: number[];
    /** The positions of the group on every partition of the topic: what the file of the command of Streams keeps for those the jump does not touch. */
    positions?: Position[];
    /** A plan the assistant prepared: the form starts from it. */
    initial?: ActionBody;
    onclose: () => void;
  } = $props();

  // A plan of the assistant: a count of offsets (shift:+n) on these partitions of the topic.
  const seeded = untrack(() => (initial?.kind === 'offsets.skip' && initial.to?.startsWith('shift:+') ? initial : undefined));
  const seedCount = Number(/^shift:\+(\d+)$/.exec(seeded?.to ?? '')?.[1] ?? 1) || 1;
  let chosen = $state<number[]>(untrack(() => [...(seeded?.parts?.[0]?.partitions ?? partitions)].sort((a, b) => a - b)));
  // How many offsets each partition moves forward: the blocking message alone, or the N that a plan of the assistant asks.
  const count = seedCount;

  let streamsOk = $state(false);
  let streamsInternal = $state.raw<string[] | null>(null);
  let planShown = $state.raw<ActionPlan | null>(null);
  const request = $derived.by((): ActionBody | null =>
    chosen.length ? { kind: 'offsets.skip', group, parts: [{ topic, partitions: chosen }], to: `shift:+${count}`, ...(streamsOk ? { streams: true } : {}) } : null,
  );
  // The partitions the preview refuses because the retention went past their position: `topic/partition position < start`.
  const refused = $derived.by(() => {
    const out: { partition: number; position: number; start: number }[] = [];
    for (const n of planShown?.blockers ?? []) {
      if (n.code !== 'offsets_refused' || n.reason !== 'position_below_start') continue;
      for (const name of n.names ?? []) {
        const m = /^(.+)\/(\d+) (\d+) < (\d+)$/.exec(name);
        if (m && m[1] === topic) out.push({ partition: Number(m[2]), position: Number(m[3]), start: Number(m[4]) });
      }
    }
    return out;
  });
  const take = (p: number) => (chosen = chosen.filter((x) => x !== p));
  let streamsFile = $state<string | null>(null);
  function planArrived(p: ActionPlan | null) {
    planShown = p;
    const said = p ? [...p.blockers, ...p.warnings].find((n) => n.code === 'streams_app') : undefined;
    if (said) streamsInternal = said.names ?? [];
    const whole = !!p && p.kind === 'offsets.skip' && !!p.changes?.length && (p.changes_total ?? p.changes.length) <= p.changes.length && p.blockers.every((b) => b.code === 'streams_app');
    streamsFile = whole && p ? resetFileText([topic], p.changes ?? [], positions) : null;
  }
  const rows = $derived((planShown?.kind === 'offsets.skip' ? (planShown.changes ?? []) : []).slice().sort((a, b) => a.partition - b.partition));
  const skipped = (p: ActionPlan) => totals(p.changes ?? []).skipped;
  const label = (p: ActionPlan) => (p.changes?.length ? tn('action.skipMany.confirm', skipped(p), { k: p.changes_total ?? p.changes.length }) : t('action.skip.confirm.none'));
</script>

<ActionPanel {cluster} title={t('action.skipMany.title', { group, topic, n: chosen.length })} {request} {label} live help={t('action.skipMany.help')} onplan={planArrived} {onclose}>
  <p class="where" data-testid="skipmany-where">{group} · {topic} · {tn('unit.partitions', chosen.length)}&nbsp;: <span class="mono" data-testid="skipmany-partitions">{chosen.join(', ')}</span></p>
  {#if refused.length}
    <div class="banner warn" role="alert" data-testid="skipmany-refused">
      <p>{tn('action.skipMany.refused', refused.length)}</p>
      <ul>
        {#each refused as r (r.partition)}
          <li data-testid="skipmany-refused-row" data-partition={r.partition}>
            {t('action.skipMany.refused.row', { partition: r.partition, position: num(r.position), start: num(r.start) })}
            <button type="button" class="act" onclick={() => take(r.partition)} data-testid="skipmany-take-out" data-partition={r.partition}>{t('action.skipMany.takeOut', { partition: r.partition })}</button>
          </li>
        {/each}
      </ul>
    </div>
  {/if}
  {#if streamsInternal}
    <StreamsWarning application={group} internal={streamsInternal} inputs={[topic]} to="positions" partial file={streamsFile} brokers={`<brokers ${clusters.byId(cluster)?.name ?? cluster}>`} agreed={streamsOk} onagree={(v) => (streamsOk = v)} />
  {/if}
  <p class="note" data-testid="skipmany-offsets-note">{t('action.skip.offsets')}</p>
  {#if rows.length}
    <table class="data dense" data-testid="skipmany-table">
      <thead>
        <tr><th class="num">{t('messages.partition')}</th><th class="num">{t('action.moves.now')}</th><th class="num">{t('action.moves.then')}</th><th>{t('action.moves.ahead')}</th></tr>
      </thead>
      <tbody>
        {#each rows as c (c.partition)}
          <tr data-testid="skipmany-row" data-partition={c.partition} data-old={c.old} data-new={c.new}>
            <td class="num">{c.partition}</td>
            <td class="num mono">{num(c.old)}</td>
            <td class="num mono strong">{num(c.new)}</td>
            <td class="mono">{tn('action.moves.skipped', c.new - c.old)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p class="sum" data-testid="skipmany-sum"><strong>{tn('unit.partitions', rows.length)}</strong> · {tn('action.moves.skipped', totals(rows).skipped)} · <PlanExport {cluster} {group} changes={rows} total={planShown?.changes_total} /></p>
  {/if}
</ActionPanel>

<style>
  .where {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .note {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .banner ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
  }
  .banner p {
    margin: 0;
  }
  table {
    flex: 1 1 100%;
  }
  .sum {
    flex: 1 1 100%;
    margin: 0;
  }
</style>
