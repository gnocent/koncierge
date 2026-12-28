<!-- The place of the curves until their reading comes: on a drawing (`box`), or over an HTML box. It says it is read, or was not. -->
<script lang="ts">
  import { t } from '../../lib/i18n';

  let { failed, onretry, box }: { failed: boolean; onretry?: () => void; box?: { x: number; y: number; w: number; h: number } } = $props();
</script>

{#snippet said()}
  {#if failed}{t('gpending.failed')} {#if onretry}<button type="button" onclick={onretry}>{t('gpending.retry')}</button>{/if}{:else}{t('gpending.reading')}{/if}
{/snippet}

{#if !box}
  <div class="pending over" role="status" data-testid="group-curves-pending">{@render said()}</div>
{:else if box.w > 0 && box.h > 0}
  <foreignObject x={box.x} y={box.y} width={box.w} height={box.h}>
    <div class="pending" role="status" data-testid="group-curves-pending">{@render said()}</div>
  </foreignObject>
{/if}

<style>
  .pending { display: flex; gap: var(--s2); align-items: center; justify-content: center; height: 100%; box-sizing: border-box; overflow: hidden; background: var(--surface); border: 1px dashed var(--border); border-radius: var(--r1); color: var(--muted); font-size: var(--t1); }
  .over { position: absolute; inset: 0; }
</style>
