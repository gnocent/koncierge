<script lang="ts">
  // The target of a member of a group of the consumer protocol (Kafka 4.x): its epoch against the group's, what it holds against
  // what the group wants it to hold (a cell per partition: kept, to give back, awaited), and the sentence that says what is left to do.
  // Past 48 cells the row is a bar in three segments. Presentation only: `groupTarget` gives the figures.
  import type { MemberTargetModel } from '../../lib/groupTarget';
  import { middleCut } from '../../lib/actions';
  import { t, tn } from '../../lib/i18n';

  let { m, epoch, nameOf }: {
    m: MemberTargetModel;
    /** The epoch of the group. */
    epoch: number;
    /** The name of another member, by its id. */
    nameOf: (id: string) => string;
  } = $props();

  const parts = (n: number) => tn('unit.partitions', n);
  const pill = $derived(
    m.gone
      ? t('group.target.left')
      : m.epochBehind > 0
      ? tn('group.target.epochLate', m.epochBehind, { epoch: m.epoch ?? 0 })
      : t('group.target.epoch', { epoch: m.epoch ?? epoch }),
  );
  const sentence = $derived.by(() => {
    if (m.gone) return m.gone === 'static' ? t('group.target.leftStatic') : '';
    if (m.giveUnknown) return tn('group.target.giveUnknown', m.epochBehind);
    if (m.giveAll) return tn('group.target.giveAll', m.give);
    if (m.give > 0 && m.await > 0) return t('group.target.holdsGiveAwait', { holds: parts(m.held), give: m.give, await: m.await });
    if (m.give > 0) return t('group.target.holdsGive', { holds: parts(m.held), give: m.give });
    if (m.await > 0) {
      const who = m.waitingOn.map(nameOf).join(', ');
      const wait = who ? tn('group.target.awaitFrom', m.await, { who }) : tn('group.target.await', m.await);
      return m.empty ? wait : `${t('group.target.holds', { holds: parts(m.held) })} ${wait}`;
    }
    return m.empty ? t('group.target.holdsNone') : tn('group.target.holdsOk', m.held);
  });
  const arrived = $derived(m.empty && !m.behind && !m.gone && m.await > 0);
  const bubble = (c: { topic: string; partition: number; kind: string }) => `${c.topic} ${c.partition} · ${t(`group.target.legend.${c.kind}` as 'group.target.legend.kept')}`;
</script>

<div class="target" class:late={m.behind} data-testid="group-member-target" data-member={m.id} data-behind={m.behind ? 'yes' : 'no'}>
  <div class="head">
    <span class="pill" class:late={m.behind} data-testid="group-target-epoch">{pill}</span>
    {#if sentence}<span class="said" class:strong={m.behind} data-testid="group-target-sentence">{sentence}</span>{/if}
  </div>
  {#if m.bar}
    <div class="bar" data-testid="group-target-bar" role="img" aria-label={`${t('group.target.bar.kept', { n: m.kept })} · ${t('group.target.bar.give', { n: m.give })} · ${t('group.target.bar.await', { n: m.await })}`}>
      {#if m.kept}<i class="kept" style:flex-grow={m.kept}></i>{/if}
      {#if m.give}<i class="give" style:flex-grow={m.give}></i>{/if}
      {#if m.await}<i class="await" style:flex-grow={m.await}></i>{/if}
    </div>
    <div class="counts small muted">
      <span><i class="sw kept"></i><b>{m.kept}</b> {t('group.target.bar.kept', { n: '' }).trim()}</span>
      <span><i class="sw give"></i><b>{m.give}</b> {t('group.target.bar.give', { n: '' }).trim()}</span>
      <span><i class="sw await"></i><b>{m.await}</b> {t('group.target.bar.await', { n: '' }).trim()}</span>
    </div>
  {:else if m.cells.length}
    <div class="rows" data-testid="group-target-cells">
      {#each m.byTopic as g (g.topic)}
        <span class="tp"><span class="tn small muted" title={g.topic}>{middleCut(g.topic, 32)}</span>
          {#each g.cells as c (c.partition)}<span class="cell {c.kind}" data-testid="group-target-cell" data-kind={c.kind} data-topic={c.topic} data-partition={c.partition} title={bubble(c)}>{c.partition}</span>{/each}
        </span>
      {/each}
    </div>
  {/if}
  {#if arrived}
    <p class="muted small" data-testid="group-target-arrived">{t('group.target.arrivedNoDate')}</p>
  {/if}
</div>

<style>
  .target {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    min-width: 0;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
  }
  .pill {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--ok);
    color: var(--ok-ink);
    background: linear-gradient(135deg, color-mix(in srgb, var(--ok) 14%, var(--surface)), var(--surface));
  }
  .pill.late {
    border-color: var(--warn);
    color: var(--warn-ink);
    background: linear-gradient(135deg, color-mix(in srgb, var(--warn) 26%, var(--surface)), var(--surface));
  }
  .said {
    font-size: var(--t2);
  }
  .said.strong {
    font-weight: 600;
  }
  .small {
    font-size: var(--t1);
  }
  .muted {
    color: var(--muted);
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .tp {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
  }
  .tn {
    margin-right: var(--s2);
  }
  .cell {
    display: inline-grid;
    place-items: center;
    min-width: 2em;
    height: 1.7em;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    box-sizing: border-box;
  }
  .kept,
  .sw.kept {
    background: linear-gradient(135deg, color-mix(in srgb, var(--ok) 30%, var(--surface)), color-mix(in srgb, var(--ok) 12%, var(--surface)));
    border: 1px solid color-mix(in srgb, var(--ok) 55%, transparent);
  }
  .give,
  .sw.give {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 45%, var(--surface)) 0 3px, color-mix(in srgb, var(--warn) 12%, var(--surface)) 3px 6px);
    border: 1px solid var(--warn);
  }
  .await,
  .sw.await {
    background: radial-gradient(circle, color-mix(in srgb, var(--accent) 35%, transparent) 1px, transparent 1.5px) 0 0 / 5px 5px;
    border: 1px dashed var(--accent);
  }
  .bar {
    display: flex;
    gap: var(--s1);
    height: 14px;
  }
  .bar i {
    flex-basis: 0;
    border-radius: var(--r1);
  }
  .counts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
  }
  .counts span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .sw {
    display: inline-block;
    width: 14px;
    height: 12px;
    border-radius: var(--r1);
    flex: none;
  }
  p {
    margin: 0;
  }
</style>
