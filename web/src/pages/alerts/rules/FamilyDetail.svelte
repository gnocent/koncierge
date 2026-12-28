<script lang="ts">
  // A family of shipped rules on the right: one line a rule, what goes well when it is calm, its name else.
  import type { Snippet } from 'svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { isShippedThreshold, type ClusterRulesView, type ShippedFamily } from '../../../lib/api';
  import { ratio } from '../../../lib/metrics';
  import { t, tk, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { enc, href } from '../../../lib/router.svelte';
  import Sign from '../../group/settings/Sign.svelte';
  import { families, kindOf, type Square } from './families';
  import type { LaneWords } from './lanes';
  import { goodKey } from './words';

  let {
    cluster,
    view,
    family,
    words,
    onpick,
    end,
  }: {
    cluster: string;
    view: ClusterRulesView;
    family: ShippedFamily;
    words: LaneWords;
    onpick: (kind: string) => void;
    /** What stands at the end of the line of a rule. */
    end?: Snippet<[string]>;
  } = $props();

  const ICON: Record<ShippedFamily, Picto> = { brokers: 'broker', replication: 'copies', disk: 'disk', consumers: 'people', topics: 'messages', operations: 'operations', ecosystem: 'plug', koncierge: 'cible' };
  const rules = $derived([...view.shipped, ...view.thresholds].filter((r) => r.family === family));
  const squares = $derived(families(view, ratio).find((f) => f.id === family)?.squares ?? []);
  const left = $derived(view.shipped.filter((r) => r.family === family && r.excluded).length);

  // « Tout va bien » is said of a calm rule only, with the figure the server gives.
  function said(s: Square): string {
    if (s.tone !== 'calm') return words.name(s.kind);
    const r = rules.find((x) => kindOf(x) === s.kind);
    const limit = r && 'limit' in r ? r.limit : undefined;
    const worst = r?.worst?.value;
    const n = r && isShippedThreshold(r) ? words.value(r.unit, r.value) : limit ? words.value(limit.unit, limit.value) : undefined;
    const known = n !== undefined || worst !== undefined;
    return t(goodKey(s.kind, known) as 'rboard.good.unknown', { n: n ?? '', v: worst === undefined ? '' : ratio(worst), a: worst === undefined ? '' : ratio(Math.floor((1 - worst) * 100) / 100) });
  }
  const state = (s: Square) => (s.tone === 'covered' && s.coveredBy ? t('rboard.sq.covered', { name: words.name(s.coveredBy) }) : t(`rboard.sq.${s.tone === 'bad' || s.tone === 'warn' ? 'ringing' : s.tone === 'covered' ? 'explained' : s.tone}`));
</script>

<div data-testid="rules-family-detail">
  <ObjectDetail icon={ICON[family]} title={tk(`rules.family.${family}`, {}, family)} rows={[]} links={[{ href: href('/settings', { section: 'alerts' }), more: t('xway.ofAlerts') }, { href: href(`/c/${enc(cluster)}/alerts`) }].slice(0, squares.some((s) => s.tone === 'bad' || s.tone === 'warn') ? 2 : 1)}>
    {#snippet children()}
      <ul>
        {#each squares as s (s.kind)}
          <li data-testid="rules-family-rule" data-kind={s.kind} data-tone={s.tone}>
            <button type="button" title="{words.name(s.kind)} : {state(s)}" onclick={() => onpick(s.kind)}>
              {#if s.tone === 'calm'}
                <Sign kind="tick" size={16} />
              {:else if s.tone === 'past'}
                <Sign kind="past" size={16} />
              {:else if s.tone === 'unknown' || s.tone === 'unmeasured' || s.tone === 'covered'}
                <Sign kind="dash" size={16} />
              {:else}
                <i class={s.tone} aria-hidden="true"></i>
              {/if}
              <span class={s.tone}>{said(s)}</span>
            </button>
            {@render end?.(s.kind)}
          </li>
        {/each}
      </ul>
    {/snippet}
    {#snippet below()}
      {#if left}<p>{tn('rboard.d.cutN', left)}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  button {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    padding: var(--s1) 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--text);
    text-align: left;
  }
  i {
    box-sizing: border-box;
    flex: none;
    width: 12px;
    height: 12px;
    margin: 0;
    border: 1.2px solid var(--muted);
    border-radius: var(--r1);
  }
  i.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 40%, var(--surface));
  }
  i.warn,
  i.hot {
    border-color: var(--warn);
  }
  i.warn {
    background: color-mix(in srgb, var(--warn) 40%, var(--surface));
  }
  i.off,
  i.hot {
    background: linear-gradient(135deg, transparent 40%, currentColor 41% 59%, transparent 60%);
  }
  i.hot {
    color: var(--warn);
  }
  span {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  span.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  span.warn,
  span.past,
  span.hot {
    color: var(--warn-ink);
    font-weight: 600;
  }
  span.off,
  span.idle,
  span.covered,
  span.unknown,
  span.unmeasured {
    color: var(--muted);
  }
</style>
