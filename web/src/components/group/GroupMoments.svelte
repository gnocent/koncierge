<script lang="ts">
  // The positions erased in the period (v32, lot B3b, figure 8b): the bands on the curves mark them, this lists them under the curves, with the
  // sentence of the journal (the cause, who did it), the most recent first. At most MAX lines of each type; the journal holds the others.
  import type { StoredEvent } from '../../lib/api';
  import { eventSentence, type Sentence } from '../../lib/events';
  import { dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { clientsMoment } from '../../lib/rebalances';

  const MAX = 10;
  let { events, journal, operates }: { events: StoredEvent[]; journal: (entry: number) => string; operates: boolean } = $props();

  // Ten lines of each kind: the erased positions do not push the clients out of the list, nor the other way round.
  const shown = $derived.by(() => {
    const seen = new Map<string, number>();
    return events.filter((e) => {
      const k = seen.get(e.type) ?? 0;
      seen.set(e.type, k + 1);
      return k < MAX;
    });
  });
</script>

{#snippet pieces(s: Sentence)}
  {#each s.segs as seg, i (i)}{#if typeof seg === 'string'}{seg}{:else if 'topic' in seg}<span class="mono">{seg.topic}</span>{:else if !operates}<span>{seg.label}</span>{:else}<a href={journal(seg.audit)} data-testid="group-moment-audit">{seg.label}</a>{/if}{/each}
{/snippet}

{#if shown.length}
  <section class="panel zone" aria-label={t('group.moments')} data-testid="group-moments">
    <header><h2>{t('group.moments')}</h2><span class="muted small">{t('group.momentsHelp')}</span></header>
    {#each shown as e (`${e.ts_hi}:${e.id}`)}
      {@const said = eventSentence(e)}
      <p class="change" data-testid="group-moment" data-cause={e.details.cause}>
        <span class="muted when">{dateTime(e.ts_hi, true)}</span>
        {#if e.type === 'group_clients_changed'}<span data-testid="group-moment-clients">{clientsMoment(e)}</span>
        {:else if said}<span class:flag={said.flag} data-testid="group-moment-sentence">{@render pieces(said)}</span>{/if}
      </p>
    {/each}
    {#if events.length > shown.length}<p class="muted small">{t('group.momentsMore', { n: num(events.length - shown.length) })}</p>{/if}
  </section>
{/if}

<style>
  .change {
    margin: var(--s1) 0;
  }
  .flag {
    color: var(--warn, inherit);
  }
</style>
