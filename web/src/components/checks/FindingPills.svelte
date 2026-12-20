<script lang="ts">
  // The finding of a check with no drawing of its own (unclean election, auto-creation): the objects concerned as pills (topics or
  // brokers, cut in the middle, whole in the title), the value found and the value expected. What the list does not name is counted.
  import { midCut } from '../../lib/checks';
  import type { CheckFinding } from '../../lib/api';
  import { t } from '../../lib/i18n';

  let { findings }: { findings: CheckFinding[] } = $props();
  const NAME_MAX = 28;
</script>

<div class="pills" data-testid="checks-pills">
  {#each findings as f, i (i)}
    <section class="grp {f.severity}" data-testid="checks-pills-group" data-severity={f.severity}>
      <div class="at small">
        <span>{t('checks.list.found')}</span><b class="mono">{f.found}</b>
        <span>{t('checks.list.expected')}</span><span class="mono">{f.expected}</span>
      </div>
      <div class="row">
        {#each f.objects as o (o)}<span class="pill mono" data-testid="checks-pill" title={o}>{midCut(o, NAME_MAX)}</span>{/each}
        {#if f.total > f.objects.length}<span class="pill more small" data-testid="checks-pill-more">+ {t('checks.list.objects', { n: f.total - f.objects.length })}</span>{/if}
      </div>
    </section>
  {/each}
</div>

<style>
  .pills {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s2);
    min-width: 0;
  }
  .grp {
    --c: var(--mute);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    border-radius: var(--r2);
    background: linear-gradient(90deg, color-mix(in srgb, var(--c) 13%, var(--panel)), var(--panel) 70%);
  }
  .grp.warn {
    --c: var(--warn);
  }
  .grp.severe {
    --c: var(--bad);
  }
  .at {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .mono {
    font-family: var(--mono);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .pill {
    padding: 0 var(--s1);
    border: 1px solid var(--c);
    border-radius: 999px;
    background: linear-gradient(180deg, color-mix(in srgb, var(--c) 22%, transparent), color-mix(in srgb, var(--c) 6%, transparent));
  }
  .pill.more {
    border-style: dashed;
    background: var(--mute-hatch);
  }
</style>
