<script lang="ts">
  // The zone « Règles livrées » of the view Rules: the problems that Koncierge recognises, by family, as cards. The ones that say
  // something (ringing, cut here, left out, opened in the last 15 days) are shown; the others are folded under « les N autres ».
  import ShippedCard from './ShippedCard.svelte';
  import ShippedPanel from './ShippedPanel.svelte';
  import Info from '../Info.svelte';
  import { SHIPPED_FAMILIES, type ClusterRulesView, type ShippedFamily, isShippedThreshold, type ShippedRule, type ShippedThreshold } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';

  let { view, onsaved }: { view: ClusterRulesView; /** A write changed the settings: the view is read again. */ onsaved: () => void } = $props();

  let all = $state(false);
  // The problem whose settings are open.
  let picked = $state('');
  // The problems and the shipped thresholds make one list: a threshold is a card of its family, with a threshold to set.
  type Card = ShippedRule | ShippedThreshold;
  const keyOf = (r: Card) => (isShippedThreshold(r) ? r.name : r.kind);
  const cards = $derived<Card[]>([...view.shipped, ...(view.thresholds ?? [])]);
  const pickedRule = $derived(cards.find((r) => keyOf(r) === picked));
  const here = $derived(view.environment || 'undeclared');
  // The environments the cards draw: every one that a problem can be cut in, from the most to the least important.
  const environments = ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development', 'undeclared'];
  const says = (r: Card) =>
    isShippedThreshold(r) ? r.state === 'crossed' || !r.active || r.measured < r.brokers : r.state === 'crossed' || !r.active || r.excluded || r.days.some((n) => n > 0);
  const familyName = (f: ShippedFamily) => t(`rules.family.${f}` as Key);
  const byFamily = $derived(SHIPPED_FAMILIES.map((f) => ({ family: f, items: cards.filter((r) => r.family === f) })).filter((g) => g.items.length));
  const hidden = $derived(cards.filter((r) => !says(r)));
  const hiddenFamilies = $derived(byFamily.filter((g) => g.items.some((r) => !says(r))).map((g) => familyName(g.family).toLowerCase()));
</script>

<section class="panel zone" aria-label={t('rules.shipped.title')} data-testid="shipped-section">
  <header>
    <h2>{t('rules.shipped.title')}</h2>
    <Info text={t('rules.shipped.info')} />
    <span class="muted small">{t('rules.shipped.hint')}</span>
  </header>
  {#if pickedRule}
    <ShippedPanel rule={pickedRule} {environments} canWrite={view.can_write} onclose={() => (picked = '')} {onsaved} />
  {/if}
  {#each byFamily as g (g.family)}
    {@const shown = all ? g.items : g.items.filter(says)}
    {#if shown.length}
      <div class="fam" data-testid="shipped-family" data-family={g.family}>{familyName(g.family)}</div>
      <div class="cards">
        {#each shown as r (keyOf(r))}
          <ShippedCard rule={r} {environments} {here} onopen={(k) => (picked = k)} />
        {/each}
      </div>
    {/if}
  {/each}
  {#if hidden.length}
    <button type="button" class="more" aria-expanded={all} onclick={() => (all = !all)} data-testid="shipped-more">
      {all ? t('rules.shipped.less') : t('rules.shipped.more', { n: hidden.length, families: hiddenFamilies.join(', ') })}
    </button>
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
  }
  header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .fam {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr));
    gap: var(--s3);
  }
  .more {
    margin-top: var(--s2);
    padding: 0 var(--s2);
    font-size: var(--t1);
    border-color: transparent;
    background: none;
    color: var(--muted);
    box-shadow: none;
  }
  .more:hover {
    color: var(--accent);
  }
</style>
