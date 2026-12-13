<script lang="ts">
  // The two companions of a cluster, Kafka Connect and the Schema Registry, as the last reading said them (from memory of the server):
  // one pastille each, with its pictogram, in words. A companion that the cluster does not declare says so, in grey.
  import CurveIcon from '../CurveIcon.svelte';
  import type { FleetItem, FleetSummary } from '../../lib/api';
  import { t, tn, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { c, s, compact = false }: { c: FleetItem; s: FleetSummary; compact?: boolean } = $props();

  type Tone = 'ok' | 'warn' | 'bad' | 'none';

  const connect = $derived.by((): { tone: Tone; text: string } => {
    const k = s.connect;
    if (!k) return { tone: 'none', text: t('fleet.connect.none') };
    if (k.unreachable > 0) return { tone: 'bad', text: t('fleet.connect.unreachable') };
    if (k.failed > 0) return { tone: 'warn', text: tn('fleet.connect.failed', k.failed) };
    if (k.unread > 0) return { tone: 'none', text: t('fleet.connect.unread') };
    return { tone: 'ok', text: tn('fleet.connect.ok', k.connectors) };
  });

  const registry = $derived.by((): { tone: Tone; text: string } => {
    const r = s.registry;
    if (!r) return { tone: 'none', text: t('fleet.registry.none') };
    const tone: Tone = r.state === 'ok' ? 'ok' : r.state === 'unusable' ? 'warn' : r.state === 'unread' ? 'none' : 'bad';
    return { tone, text: t(`fleet.registry.${r.state}` as Key) };
  });
</script>

<div class="eco" class:compact data-testid={`fleet-eco-${c.id}`}>
  {#if compact}
    <!-- One short pastille per companion, coloured by its state; the sentence is in the bubble (and read aloud). -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <span class="ep chip" tabindex="0" data-tone={connect.tone} use:tip={`${t('fleet.eco.connect')} ${connect.text}`} aria-label={`${t('fleet.eco.connect')} ${connect.text}`} role="img" data-testid={`fleet-connect-${c.id}`}><CurveIcon name="plug" size={13} testid="fleet-eco-picto" /><b>{t('fleet.eco.connect')}</b><span class="sr">{connect.text}</span></span>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <span class="ep chip" tabindex="0" data-tone={registry.tone} use:tip={`${t('fleet.eco.registry')} ${registry.text}`} aria-label={`${t('fleet.eco.registry')} ${registry.text}`} role="img" data-testid={`fleet-registry-${c.id}`}><CurveIcon name="schema" size={13} testid="fleet-eco-picto" /><b>{t('fleet.eco.registry')}</b><span class="sr">{registry.text}</span></span>
  {:else}
    <span class="ep" data-tone={connect.tone} data-testid={`fleet-connect-${c.id}`}><CurveIcon name="plug" size={15} testid="fleet-eco-picto" /> <b>{t('fleet.eco.connect')}</b> {connect.text}</span>
    <span class="ep" data-tone={registry.tone} data-testid={`fleet-registry-${c.id}`}><CurveIcon name="schema" size={15} testid="fleet-eco-picto" /> <b>{t('fleet.eco.registry')}</b> {registry.text}</span>
  {/if}
</div>

<style>
  .eco {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
  }
  .ep {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .ep[data-tone='none'] {
    color: var(--muted);
  }
  .ep[data-tone='ok'] {
    color: var(--ok-ink);
  }
  .ep[data-tone='warn'] {
    color: var(--warn-ink);
  }
  .ep[data-tone='bad'] {
    color: var(--bad-ink);
  }
  .chip {
    padding: 0 var(--s2) 0 var(--s1);
    border-radius: 999px;
    background: var(--well);
    border: 1px solid currentColor;
    line-height: 1.3;
    white-space: nowrap;
  }
  .compact {
    flex-wrap: nowrap;
    gap: var(--s1);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  b {
    color: var(--text);
    font-weight: 600;
  }
</style>
