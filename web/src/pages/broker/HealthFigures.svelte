<script lang="ts">
  // The figures of the process of a broker, at the head of its Santé pane: the CPU and the memory of the broker (not of its machine), the rate
  // of purge, and the lag of the partitions it leads. They were the tail of the Résumé; the sense and the bubbles are the same.
  import type { BrokerDetail } from '../../lib/api';
  import { LOAD_THRESHOLDS, type Health } from '../../lib/brokerHealth.svelte';
  import { dateTime, num, pct, rate, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { level } from '../../lib/limits';
  import { tip } from '../../lib/tip';
  import Indicators from '../../components/frame/Indicators.svelte';

  let {
    broker,
    id,
    at,
    health = null,
    stale = false,
    hrefOf,
  }: {
    broker: BrokerDetail;
    id: number;
    at: number | undefined;
    /** The figures of the brokers of the cluster, read by the page (live only). */
    health?: Health | null;
    /** The source of the broker is silent: its values are the last heard. */
    stale?: boolean;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
  } = $props();

  const f = $derived(health?.figures.get(id));
  const when = $derived(t('broker.tip.at', { date: at === undefined ? t('common.now') : dateTime(at) }));
  const said = (lines: (string | undefined)[]) => lines.filter(Boolean).join('\n');
  const meanOf = (pick: (x: NonNullable<typeof f>) => number | null) => {
    const v = [...(health?.figures.values() ?? [])].filter((x) => x.online).map(pick).filter((n): n is number => n !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
  };
  const share = (v: number | null) => (v === null ? '—' : pct(v * 100));
  const proc = $derived.by(() => {
    if (!f || !health) return null;
    return {
      cpu: {
        text: share(f.cpu),
        level: f.cpu === null ? '' : level(f.cpu, LOAD_THRESHOLDS),
        tip: said([t('broker.tip.cpu', { id }), f.cpu === null ? t(f.source === 'agent_down' ? 'tile.tip.cpuMute' : 'tile.tip.cpuNone', { id }) : t('broker.tip.exact'), t('broker.tip.mean', { v: share(meanOf((x) => x.cpu)) }), when]),
      },
      ram: {
        text: share(f.ram),
        level: f.ram === null ? '' : level(f.ram, LOAD_THRESHOLDS),
        tip: said([t('broker.tip.ram', { host: f.host }), f.ram === null ? t('tile.tip.ramNone', { host: f.host }) : t('broker.tip.exact'), t('broker.tip.mean', { v: share(meanOf((x) => x.ram)) }), when]),
      },
    };
  });
  const lag = $derived(
    broker.led_lag === undefined
      ? undefined
      : {
          id: 'led-lag',
          valeur: num(broker.led_lag),
          libelle: t('broker.ledLag'),
          detail: t('phys.broker.sum.lagDetail', { leaders: num(broker.leaders) }),
          picto: 'hourglass' as const,
          bulle: said([t('broker.tip.ledLag', { n: num(broker.leaders), time: timeOfDay(broker.at, true) }), t('broker.tip.estimateless')]),
          niveau: stale ? ('mute' as const) : undefined,
          href: hrefOf('replicas'),
          testid: 'broker-led-lag',
        },
  );
</script>

{#if lag}<div class="extra"><Indicators items={[lag]} testid="broker-led-lag-figure" bare /></div>{/if}
{#if (proc && health?.agents) || broker.deleted_rate !== undefined}
  <div class="extra">
    {#if proc && health?.agents}
      <div class="figure" class:warn={proc.cpu.level === 'warn' || proc.cpu.level === 'bad'} use:tip={proc.cpu.tip} data-testid="broker-cpu"><b>{proc.cpu.text}</b><span>{t('tile.g.cpu')}</span></div>
      <div class="figure" class:warn={proc.ram.level === 'warn' || proc.ram.level === 'bad'} use:tip={proc.ram.tip} data-testid="broker-ram"><b>{proc.ram.text}</b><span>{t('tile.g.ram')}</span></div>
    {/if}
    {#if broker.deleted_rate !== undefined}
      <div class="figure rate" use:tip={said([t('broker.tip.deleted'), when])} data-testid="broker-deleted"><b>{t('inside.perSecond', { n: rate(broker.deleted_rate) })}</b><span>{t('broker.deleted')}</span></div>
    {/if}
  </div>
{/if}

<style>
  .extra {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s5);
    margin-bottom: var(--s3);
    padding: 0 var(--s3);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
</style>
