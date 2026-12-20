<script lang="ts">
  // The drawing of « Une seule copie exigée »: one block per topic, as wide as it has partitions, with the triad of its copies (the one
  // copy required to confirm is filled, the two others are hollow), drawn large with the name and the requirement beside it. The name is cut in the middle (whole in the title); the topics
  // beyond the cap of the list are counted. Gradients and dashes, never a flat fill.
  import { midCut, triadGroups } from '../../lib/checks';
  import type { CheckFinding } from '../../lib/api';
  import { t, tn } from '../../lib/i18n';

  let { findings }: { findings: CheckFinding[] } = $props();

  const groups = $derived(triadGroups(findings));
  const NAME_MAX = 26;
</script>

<div class="triads" data-testid="checks-triads">
  {#each groups as g, gi (gi)}
    <section data-testid="checks-triad-group" data-total={g.total}>
      {#if groups.length > 1}<p class="small muted">{g.found}</p>{/if}
      <div class="blocks">
        {#each g.blocks as b (b.name)}
          <div class="block" style="flex-basis: calc({b.width}% - var(--s2))" data-testid="checks-triad" data-topic={b.name} data-partitions={b.partitions}>
            <span class="triad" aria-hidden="true">
              <i class="req"><svg viewBox="0 0 16 16" width="16" height="16"><path d="M3.5 8.5 L6.8 11.7 L12.5 4.8" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg></i><i></i><i></i>
            </span>
            <span class="txt">
              <b class="mono nm" title={b.name}>{midCut(b.name, NAME_MAX)}</b>
              <span class="small muted">{b.partitions > 0 ? tn('checks.triad.partitions', b.partitions) : t('checks.list.noPartitions')}</span>
              <span class="small muted">{t('checks.triad.required')}</span>
            </span>
          </div>
        {/each}
        {#if g.hidden > 0}
          <div class="block more" data-testid="checks-triad-more" data-hidden={g.hidden}>{tn('checks.triad.hidden', g.hidden)}</div>
        {/if}
      </div>
      <p class="small muted" data-testid="checks-triad-total">{t('checks.triad.total', { topics: tn('checks.sub.topics', g.total), partitions: tn('checks.sub.partitions', g.partitions) })}</p>
    </section>
  {/each}
</div>

<style>
  .triads {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s2);
    min-width: 0;
  }
  .blocks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .block {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
    flex-grow: 1;
    min-width: 0;
    padding: var(--s3) var(--s3) var(--s2);
    border: 1px solid var(--border);
    border-top: 3px solid var(--warn);
    border-radius: var(--r2);
    background: linear-gradient(135deg, color-mix(in srgb, var(--warn) 16%, var(--panel)), var(--panel) 75%);
  }
  .txt {
    display: flex;
    flex-direction: column;
    flex: 1 1 120px;
    min-width: 0;
  }
  .block.more {
    justify-content: center;
    flex-basis: 160px;
    border-style: dashed;
    border-color: var(--warn);
    background: var(--mute-hatch);
    color: var(--warn-ink);
  }
  .nm {
    overflow-wrap: break-word;
  }
  .mono {
    font-family: var(--mono);
  }
  /* The three copies, drawn large: the one required to confirm is full (gradient, tick), the two others hollow and hatched. */
  .triad {
    display: inline-flex;
    flex: none;
    gap: var(--s2);
  }
  .triad i {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    border: 1.4px dashed var(--mute);
    border-radius: 50%;
    background: var(--mute-hatch);
  }
  .triad i.req {
    border: 1.8px solid var(--warn);
    color: var(--warn-ink);
    background: radial-gradient(circle at 35% 30%, color-mix(in srgb, var(--warn) 95%, white), color-mix(in srgb, var(--warn) 45%, transparent));
  }
</style>
