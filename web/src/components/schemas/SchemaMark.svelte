<script lang="ts">
  // The sign of a change of a subject: its colour says what it is (a version registered, deleted softly or for good, a level), its
  // shape says how well its date is known — a full dot (exact), a dot between two bars (bounded), a hollow dot (unknown).
  import type { SchemaChangeKind, SchemaPrecision } from '../../lib/api';

  let { kind, precision, size = 16 }: { kind: SchemaChangeKind; precision: SchemaPrecision; size?: number } = $props();
  const colour = $derived(
    kind === 'registered' ? 'var(--ok)' : kind === 'soft_deleted' ? 'var(--warn)' : kind === 'hard_deleted' ? 'var(--bad)' : 'var(--series-2)',
  );
</script>

<svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true" data-testid="schema-mark" data-precision={precision}>
  {#if kind === 'level' || kind === 'mode'}
    <path d="M8 2.5 13.5 8 8 13.5 2.5 8Z" fill={precision === 'unknown' ? 'none' : colour} stroke={colour} stroke-width="1.5" stroke-dasharray={precision === 'unknown' ? '2 2' : undefined} />
  {:else if precision === 'exact'}
    <circle cx="8" cy="8" r="4.6" fill={colour} stroke="var(--pic-line)" stroke-width="1" />
  {:else if precision === 'bounded'}
    <path d="M1.8 4.5v7M14.2 4.5v7M1.8 8h12.4" stroke={colour} stroke-width="1.5" fill="none" stroke-linecap="round" />
    <circle cx="8" cy="8" r="3" fill={colour} stroke="var(--pic-line)" stroke-width="1" />
  {:else}
    <circle cx="8" cy="8" r="4.4" fill="none" stroke={colour} stroke-width="1.6" stroke-dasharray="2.4 2" />
  {/if}
</svg>

<style>
  .mark {
    flex: none;
    display: inline-block;
    vertical-align: middle;
  }
</style>
