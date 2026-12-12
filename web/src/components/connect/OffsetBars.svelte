<script lang="ts">
  // v34 C5.17, CO-8: the positions of a connector, read only. A sink: the position of its group in the log of each partition, as a bar
  // (what is left to read to its right), or as the table. A source: the last position Connect kept, as it read it (a source keeps one, never a
  // series: no curve). Nothing here is asked of Connect at display, and nothing here changes a position.
  import type { Connector } from '../../lib/api';
  import { shapeText } from '../../lib/connect';
  import { dateTime, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { connector, table = false }: { connector: Connector; table?: boolean } = $props();

  const sink = $derived(connector.sink);
  const parts = $derived([...(sink?.partitions ?? [])].sort((a, b) => a.topic.localeCompare(b.topic) || a.partition - b.partition));
  /** The share of the log the group has read: a bar full when it is up to date. */
  const share = (p: { position: number; end: number }) => (p.end > 0 ? Math.max(0, Math.min(100, (p.position / p.end) * 100)) : 100);
  const o = $derived(connector.offsets);
</script>

<div class="pos" data-testid="connector-offsets" data-kind={connector.type}>
  {#if connector.type === 'sink'}
    {#if !sink || !sink.read}
      <p class="muted small" data-testid="connector-offsets-unread">{t('connector.off.unread')}</p>
    {:else if parts.length === 0}
      <p class="muted small" data-testid="connector-offsets-none">{t('connector.off.none')}</p>
    {:else}
      <p class="muted small" data-testid="connector-offsets-at">{t('connector.off.sinkAt', { group: sink.group, date: dateTime(sink.at, true) })}</p>
      {#if table}
        <table class="data dense" data-testid="connector-offsets-table">
          <thead><tr><th>{t('connector.off.col.partition')}</th><th>{t('connector.off.col.position')}</th><th>{t('connector.off.col.end')}</th><th>{t('connector.off.col.lag')}</th></tr></thead>
          <tbody>
            {#each parts as p (`${p.topic}/${p.partition}`)}
              <tr data-testid="connector-offsets-row">
                <td class="mono">{p.topic} · {p.partition}</td>
                <td class="mono">{num(p.position)}</td>
                <td class="mono">{num(p.end)}</td>
                <td class="mono">{num(p.lag)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <div class="bars" data-testid="connector-offsets-bars">
          {#each parts as p (`${p.topic}/${p.partition}`)}
            <span class="mono muted lib" use:tip={p.topic}>p{p.partition}</span>
            <span class="track" role="img" aria-label={t('connector.off.bar', { topic: p.topic, partition: p.partition, position: num(p.position), end: num(p.end), lag: num(p.lag) })} data-testid="connector-offsets-bar" data-lag={p.lag}>
              <i class:late={p.lag > 0} style="width:{share(p)}%"></i>
            </span>
            <b class="mono val" class:late={p.lag > 0}>{p.lag > 0 ? t('connector.off.lag', { n: num(p.lag) }) : t('connector.off.upToDate')}</b>
          {/each}
        </div>
        <p class="muted small leg">{t('connector.off.legend')}</p>
      {/if}
    {/if}
  {:else if o?.unsupported}
    <p class="muted small" data-testid="connector-offsets-unsupported">{t('connector.off.unsupported')}</p>
  {:else if !o || (!o.at && !o.error)}
    <p class="muted small" data-testid="connector-offsets-unread">{t('connector.off.sourceUnread')}</p>
  {:else}
    {#if o.error}
      <p class="banner warn" data-testid="offsets-error" data-error={o.error}>
        {o.at ? t('connect.offsets.errorLast', { at: dateTime(o.at, true), tried: o.error_at ? dateTime(o.error_at, true) : '', why: t(`connect.refused.${o.error}` as Key) }) : t('connect.offsets.errorNever', { why: t(`connect.refused.${o.error}` as Key) })}{#if o.error_status}{t('connect.refused.status', { status: o.error_status })}{/if}
      </p>
    {/if}
    {#if o.at}
      <p class="muted small" data-testid="connector-offsets-at">{t('connector.off.sourceAt', { date: dateTime(o.at, true) })}</p>
    {/if}
    {#if o.items.length === 0}
      <p class="muted small" data-testid="connector-offsets-none">{t('connector.off.sourceNone')}</p>
    {:else}
      <dl class="src" data-testid="connector-offsets-source">
        {#each o.items as it, i (i)}
          <div class="row" data-testid="offsets-row">
          <dt class="mono muted">{t('connector.off.col.partition')}</dt>
          <dd class="mono" data-testid="connector-offsets-source-partition">{shapeText(it.partition)}</dd>
          <dt class="mono muted">{t('connector.off.col.offset')}</dt>
          <dd class="mono" data-testid="connector-offsets-source-offset">{shapeText(it.offset)}</dd>
          </div>
        {/each}
      </dl>
    {/if}
  {/if}
</div>

<style>
  .pos {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .bars {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr) max-content;
    align-items: center;
    gap: var(--s2) var(--s3);
  }
  .lib {
    font-size: var(--t1);
  }
  .track {
    height: var(--s3);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: var(--ok);
  }
  .track i.late {
    background: var(--bad);
  }
  .val {
    font-size: var(--t1);
    font-weight: 400;
    text-align: right;
  }
  .val.late {
    color: var(--bad-ink);
  }
  .leg {
    margin-top: var(--s1);
  }
  .src {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s2) var(--s4);
    margin: 0;
  }
  .row {
    display: contents;
  }
  .src dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
</style>
