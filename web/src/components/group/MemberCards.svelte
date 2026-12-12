<script lang="ts">
  // v34 C3b.8: the members that hold the partitions of a topic, one card each: the client id (cut when long, whole in the bubble), its machine,
  // the partitions it holds. Presentation only: it draws what the crossing already read.
  import type { Crossing } from '../../lib/api';
  import { compactRanges } from '../../lib/actions';
  import { t, tn } from '../../lib/i18n';

  let { holders }: { holders: Crossing['holders'] } = $props();
</script>

{#each holders as m (m.id)}
  <div class="card" data-testid="crossing-holder">
    <b class="id" title={m.client_id}>{m.client_id}</b>
    <span class="small"><span class="muted">{t('crossing.card.machine')}</span> <span class="mono">{m.client_host.replace(/^\//, '')}</span></span>
    <span class="small">{tn('unit.partitions', m.partitions.length)} : {compactRanges(m.partitions)}</span>
  </div>
{:else}
  <p class="muted small none">{t('crossing.noHolder')}</p>
{/each}

<style>
  .card {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .id {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .muted {
    color: var(--muted);
  }
  .mono {
    font-family: var(--mono, monospace);
  }
  .none {
    font-size: var(--t1);
  }
</style>
