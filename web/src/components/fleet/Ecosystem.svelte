<script lang="ts">
  // The two companions of a cluster, Kafka Connect and the Schema Registry, as the last reading said them (from memory of the server):
  // one pastille each, with its pictogram, in words. A companion that the cluster does not declare says so, in grey.
  import CurveIcon from '../CurveIcon.svelte';
  import type { FleetItem, FleetSummary } from '../../lib/api';
  import { t, tn, type Key } from '../../lib/i18n';

  let { c, s }: { c: FleetItem; s: FleetSummary } = $props();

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

<div class="eco" data-testid={`fleet-eco-${c.id}`}>
  <span class="ep" data-tone={connect.tone} data-testid={`fleet-connect-${c.id}`}><CurveIcon name="plug" size={15} testid="fleet-eco-picto" /> <b>{t('fleet.eco.connect')}</b> {connect.text}</span>
  <span class="ep" data-tone={registry.tone} data-testid={`fleet-registry-${c.id}`}><CurveIcon name="schema" size={15} testid="fleet-eco-picto" /> <b>{t('fleet.eco.registry')}</b> {registry.text}</span>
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
  b {
    color: var(--text);
    font-weight: 600;
  }
</style>
