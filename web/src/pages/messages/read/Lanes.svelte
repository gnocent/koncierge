<script lang="ts">
  // What a reading under way can draw: the server says by partition how far it is, not the messages. One column each, hatched until it
  // is read, then as many strokes as it kept against the one that kept most.
  import type { ReadProgress } from '../../../lib/api/messages';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';

  let { partitions }: { partitions: ReadProgress['partitions'] } = $props();

  const STROKES = 24;
  const most = $derived(Math.max(1, ...partitions.map((p) => p.kept)));
</script>

<figure data-testid="messages-lanes">
  <div class="lanes">
    {#each partitions as p (p.partition)}
      <span class="lane" class:wait={!p.done} title={p.done || p.kept ? t('mread.run.lane', { p: p.partition, s: num(p.scanned), n: num(p.kept) }) : t('mread.run.laneWait', { p: p.partition })}>
        {#each { length: Math.ceil((STROKES * p.kept) / most) } as _, i (i)}<i></i>{/each}
      </span>
    {/each}
  </div>
  <figcaption class="muted">{t('mread.run.lanes')}</figcaption>
</figure>

<style>
  figure {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-height: 240px;
    margin: 0;
    padding: var(--s3);
    font-size: var(--t1);
  }
  .lanes {
    flex: 1;
    display: flex;
    min-height: 0;
    overflow: hidden;
  }
  .lane {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s1) 0;
    border-left: 1px solid var(--surface);
    background: var(--layer);
  }
  .wait {
    background: repeating-linear-gradient(135deg, var(--layer) 0 4px, var(--border-strong) 4px 6px);
  }
  i {
    height: 3px;
    border-radius: var(--r1);
    background: linear-gradient(90deg, var(--accent-soft), var(--accent));
  }
</style>
