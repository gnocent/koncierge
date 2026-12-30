<script lang="ts">
  // The Table of the tab Restarts. Today: what a stop would touch, topic by topic (the answer of the server). At a date: what the absence of
  // the broker did. What is not read is a dash, never 0.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BrokerImpact } from '../../../lib/api/home';
  import type { RestartReady } from '../../../lib/api/operations';
  import { num, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc } from '../../../lib/router.svelte';
  import { lines, toElect, underMinCell } from './table';

  let { cluster, past, ready, impact, failed = false }: { cluster: string; /** A past date is read. */ past: boolean; ready?: RestartReady; impact?: BrokerImpact; failed?: boolean } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const rows = $derived(ready?.topics ? lines(ready.topics) : []);
  const held = $derived(past ? impact : ready?.topics);
  // At a date where the broker was there, the server tells what a stop would have touched: not an absence.
  const would = $derived(past && impact?.mode === 'potential');
  const icon = (name: string) => (name.startsWith('__') ? 'coordinator' : 'messages');
  const none = (n: number) => (n ? num(n) : t('brst.table.none'));
</script>

{#snippet picto(name: 'coordinator' | 'messages' | 'people')}<svg width="16" height="16" aria-hidden="true"><DrawPicto {name} x={0} y={0} size={16} /></svg>{/snippet}

<section class="card" data-testid="broker-restarts-table" aria-label={t('brst.view.table')}>
  {#if !held}
    <p class="muted" class:loading={!failed}>{failed ? t('ready.failed') : t('common.loading')}</p>
  {:else if past && impact}
    <p class="muted">
      {#if would}{t('impact.mode.potential')}, {t('impact.where.potential', { time: timeOfDay(impact.at, true) })}{:else}{impact.before_missing || !impact.before ? t('brst.table.noBefore', { time: timeOfDay(impact.at) }) : t('brst.table.between', { time: timeOfDay(impact.at), before: timeOfDay(impact.before) })}{/if}
    </p>
    <table>
      <thead><tr><th>{t('brst.table.topic')}</th><th class="n">{t('brst.table.here')}</th><th class="n">{t(would ? 'brst.table.elect' : 'brst.table.elected')}</th><th class="n">{t('brst.table.underMin')}</th><th class="n">{t('brst.table.offline')}</th></tr></thead>
      <tbody>
        {#each impact.topics ?? [] as x (x.name)}
          <tr>
            <td class="name">{@render picto(icon(x.name))}<a href={keep(`${base}/t/${enc(x.name)}`, {})}>{x.name}</a></td>
            <td class="n">{num(x.partitions)}</td>
            <td class="n">{none(x.leaders_moved)}</td>
            <td class="n" class:bad={x.under_min_isr > 0}>{underMinCell(x.under_min_isr, impact.min_unknown, t('brst.table.none'), num)}</td>
            <td class="n" class:bad={x.offline > 0}>{none(x.offline)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if impact.min_unknown}<p class="muted">{tn('brst.table.minUnknown', impact.min_unknown, { n: num(impact.min_unknown) })}</p>{/if}
    {#if impact.topics_total > (impact.topics?.length ?? 0)}<p class="muted">{tn('brst.table.more', impact.topics_total - (impact.topics?.length ?? 0), { n: num(impact.topics_total - (impact.topics?.length ?? 0)) })}</p>{/if}
    {#each impact.coordinated ?? [] as g (g.group)}
      <p class="name">{@render picto('people')}<a href={keep(`${base}/g/${enc(g.group)}`, {})}>{g.group}</a> <span class="muted">{would ? t('brst.table.coordinated') : g.now >= 0 ? t('brst.table.coordinatorNow', { b: g.now }) : t('brst.table.coordinatorGone')}</span></p>
    {/each}
  {:else}
    <table>
      <thead>
        <tr>
          <th>{t('brst.table.topic')}</th><th class="n">{t('brst.table.here')}</th><th class="n">{t('brst.table.elect')}</th><th>{t('brst.table.takers')}</th>
          <th class="n">{t('brst.table.underMin')}</th><th>{t('brst.table.group')}</th><th class="n">{t('brst.table.unread')}</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as { topic: x, first, group: g } (`${x.topic}|${g?.id ?? ''}`)}
          <tr>
            {#if first}
              <td class="name">{@render picto(icon(x.topic))}<a href={keep(`${base}/t/${enc(x.topic)}`, {})}>{x.topic}</a></td>
              <td class="n">{num(x.here)}</td>
              <td class="n"><b>{none(toElect(x))}</b></td>
              <td>{[x.takers?.join(', '), x.leaders_stuck ? t('brst.table.noTaker', { n: num(x.leaders_stuck) }) : undefined].filter(Boolean).join(', ') || (x.leaders ? '—' : '')}</td>
              <td class="n" class:bad={x.under_min > 0}>{none(x.under_min)}</td>
            {:else}
              <td colspan="5"></td>
            {/if}
            {#if g}
              <td class="name">{@render picto(g.coordinated ? 'coordinator' : 'people')}<a href={keep(`${base}/g/${enc(g.id)}`, {})}>{g.id}</a>{#if g.coordinated}<span class="muted">{t('brst.table.coordinated')}</span>{/if}</td>
              <td class="n">{g.unread !== undefined ? num(g.unread) : g.coordinated ? '' : '—'}</td>
            {:else}
              <td class="muted">{ready?.groups === undefined ? t('brst.table.groupsUnread') : t('brst.table.nobody')}</td><td></td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
    {#if ready?.topics_more}<p class="muted">{tn('brst.table.more', ready.topics_more, { n: num(ready.topics_more) })}</p>{/if}
  {/if}
</section>

<style>
  .card {
    margin: var(--s2) 0 var(--s3);
    padding: var(--s1) var(--s3);
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    min-width: 0;
    overflow-x: auto;
    font-size: var(--t1);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: var(--s1) var(--s2);
    text-align: left;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  th {
    color: var(--muted);
    font-weight: 400;
  }
  .n {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .name {
    white-space: nowrap;
  }
  .name svg {
    vertical-align: text-bottom;
    margin-right: var(--s1);
  }
  .name a {
    display: inline-block;
    max-width: 22rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
  }
  td.bad {
    color: var(--bad-ink);
  }
</style>
