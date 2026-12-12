<script lang="ts">
  // The checks of an application, each drawn: a single copy (a barrel and the empty places of the missing copies), a topic never compacted
  // (a growing wedge), a repartition that nothing purges (a pipe whose start stays still). Nothing is shown when all goes well.
  import type { StreamApp } from '../lib/api';
  import { bytes } from '../lib/format';
  import { t } from '../lib/i18n';
  import { cut } from '../lib/streams';
  import { api, type Remedies } from '../lib/api';
  import { gestureHref } from '../lib/remedy';
  import CurveIcon from './CurveIcon.svelte';

  let { app, cluster, base, keep }: { app: StreamApp; cluster: string; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  // The gesture "3 copies" is the remedy already delivered (streams_single_copy.replication): its preview, its right and its approval are
  // those of the problem; this page only links to it. Unknown to the server (or not asked yet), no button is drawn.
  const REPLICATION = 'streams_single_copy.replication';
  let remedies = $state<Remedies | null>(null);
  // The effect follows a boolean and the cluster, not the application polled again: one read per cluster, none per poll.
  const oneCopy = $derived(!!app.checks?.some((c) => c.check === 'one_copy'));
  $effect(() => {
    const c = cluster;
    remedies = null;
    if (!oneCopy) return;
    const ctl = new AbortController();
    api.remedies(c, 'streams_single_copy', ctl.signal).then(
      (r) => (remedies = r),
      () => (remedies = null),
    );
    return () => ctl.abort();
  });
  const prepared = (topic: string) => remedies?.entries.find((e) => e.code === REPLICATION)?.gestures?.find((g) => g.item === topic && !g.reason && g.body);

  const checks = $derived(app.checks ?? []);
  const enc = encodeURIComponent;
  const name = (c: string) => t(`streams.checks.${c}` as never);
</script>

{#if checks.length}
  <section class="panel checks" data-slot="checks" data-app={app.name} data-testid="stream-checks">
    <h3>{t('streams.checks.title')}</h3>
    <div class="grid">
      {#each checks as c (c.check + c.topic)}
        <div class="card" data-testid="stream-check" data-check={c.check} data-topic={c.topic}>
          <b>{name(c.check)}</b>
          <span class="mono small" title={c.topic}>{cut(c.topic, 44, true)}</span>
          {#if c.check === 'one_copy'}
            <svg viewBox="0 0 300 120" aria-hidden="true">
              <path d="M30,39.6V90.4A30,9.6 0 0 0 90,90.4V39.6" class="barrel" /><ellipse cx="60" cy="39.6" rx="30" ry="9.6" class="top" />
              <rect x="120" y="36" width="60" height="60" rx="10" class="empty" /><rect x="206" y="36" width="60" height="60" rx="10" class="empty" />
              <text x="30" y="116" class="tx">{c.brokers?.length === 1 ? t('streams.checks.one_copy.broker', { id: c.brokers[0] }) : c.brokers && c.brokers.length > 1 ? t('streams.checks.one_copy.brokers', { n: c.brokers.length }) : t('streams.checks.one_copy.one')}</text><text x="120" y="116" class="bad">{t('streams.checks.one_copy.none')}</text>
            </svg>
          {:else if c.check === 'not_compacted'}
            <svg viewBox="0 0 300 120" aria-hidden="true">
              <path d="M10,100 L290,20 L290,100Z" class="wedge" />
            </svg>
          {:else}
            <svg viewBox="0 0 300 120" aria-hidden="true">
              <rect x="10" y="44" width="280" height="34" rx="17" class="pipe" /><rect x="10" y="44" width="220" height="34" rx="17" class="fillp" /><path d="M10,34V88" class="stuck" />
              <text x="14" y="28" class="bad">{c.since ? t('streams.checks.repart_stuck.start') : ''}</text>
              <text x="172" y="104" class="tx">{c.value ? t('streams.checks.repart_stuck.end', { n: bytes(c.value) }) : ''}</text>
            </svg>
          {/if}
          <span>{c.check === 'one_copy' && c.brokers?.length === 1 ? t('streams.checks.one_copy.say.broker', { id: c.brokers[0] }) : c.check === 'one_copy' && c.brokers && c.brokers.length > 1 ? t('streams.checks.one_copy.say.brokers', { n: c.brokers.length }) : t(`streams.checks.${c.check}.say` as never)}</span>
          <span class="acts">
            {#if c.check === 'one_copy'}
              {@const g = prepared(c.topic)}
              {#if g && remedies?.can_act}
                <a class="go" href={gestureHref(cluster, 'streams_single_copy', REPLICATION, g)} data-testid="stream-check-prepare"><CurveIcon name="copies" size={14} /> {c.copies ? t('streams.checks.copies', { n: c.copies }) : t('streams.checks.copiesBare')}</a>
              {/if}
            {/if}
            <a class="go" href={keep(`${base}/t/${enc(c.topic)}`)} data-testid="stream-check-topic"><CurveIcon name="cylinder" size={14} /> {t(c.check === 'not_compacted' ? 'streams.checks.config' : 'streams.checks.topic')}</a>
            {#if c.check === 'repart_stuck'}
              <a class="go" href={keep(`${base}/g/${enc(app.name)}`)}><CurveIcon name="people" size={14} /> {t('streams.group')}</a>
              <a class="go" href={keep(`${base}/security`)}><CurveIcon name="shield" size={14} /> {t('streams.checks.rights')}</a>
            {/if}
          </span>
        </div>
      {/each}
    </div>
  </section>
{:else}
  <span hidden data-slot="checks" data-app={app.name}></span>
{/if}

<style>
  .checks {
    display: grid;
    gap: var(--s2);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(18rem, 1fr));
    gap: var(--s4);
  }
  .card {
    display: grid;
    gap: var(--s1);
    align-content: start;
  }
  svg {
    width: 100%;
    max-width: 22rem;
    height: auto;
  }
  .barrel,
  .top {
    fill: var(--accent);
    fill-opacity: 0.55;
    stroke: var(--accent);
  }
  .empty,
  .stuck {
    fill: none;
    stroke: var(--bad);
    stroke-width: 2;
  }
  .empty {
    stroke-dasharray: 6 4;
  }
  .wedge {
    fill: color-mix(in srgb, var(--warn) 30%, transparent);
    stroke: var(--warn);
    stroke-width: 2;
  }
  .pipe {
    fill: var(--layer);
    stroke: var(--border-strong);
  }
  .fillp {
    fill: color-mix(in srgb, var(--warn) 55%, transparent);
  }
  .stuck {
    stroke-width: 3;
  }
  text {
    font-size: var(--t1);
  }
  .tx {
    fill: var(--text);
  }
  .bad {
    fill: var(--bad-ink, var(--bad));
  }
  .acts {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
  }
</style>
