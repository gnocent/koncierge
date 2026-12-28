<script lang="ts">
  // The shipped rules, held by family: the sentence of the family, and one square for each of its rules.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { ShippedFamily } from '../../../lib/api/alerts';
  import { t, tk, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import Sign from '../../group/settings/Sign.svelte';
  import type { Family, Square } from './families';
  import Mark from './Mark.svelte';
  import type { FamilyPart } from './words';

  let { families, chosen, name, onpick }: { families: Family[]; chosen: ShippedFamily | null; name: (kind: string) => string; onpick: (id: ShippedFamily) => void } = $props();

  const ICON: Record<ShippedFamily, Picto> = { brokers: 'broker', replication: 'copies', disk: 'disk', consumers: 'people', topics: 'messages', operations: 'operations', ecosystem: 'plug', koncierge: 'cible' };
  const total = $derived(families.reduce((n, f) => n + f.squares.length, 0));
  // « 14 règles », its word apart.
  const count = (n: number) => {
    const [figure, ...unit] = tn('rboard.fam.count', n).split(' ');
    return [figure, unit.join(' ')];
  };
  const said = (parts: FamilyPart[]) => parts.map((p) => ('key' in p ? t(p.key as 'rboard.family.idle', p.vars) : tn(p.stem as 'rboard.family.calm', p.n))).join(', ');

  const WORD = { bad: 'ringing', warn: 'ringing', past: 'past', calm: 'calm', covered: 'explained', unmeasured: 'unmeasured', unknown: 'unknown', idle: 'idle', hot: 'hot', off: 'off' } as const;
  function tip(s: Square): string {
    const state = s.tone === 'covered' && s.coveredBy ? t('rboard.sq.covered', { name: name(s.coveredBy) }) : t(`rboard.sq.${WORD[s.tone]}`);
    return `${name(s.kind)} : ${state}`;
  }
</script>

<div class="families" data-testid="rules-families">
  <h3>{tn('rboard.fam.title', total)}</h3>
  <div class="grid">
    {#each families as f (f.id)}
      <button type="button" class="family" aria-pressed={chosen === f.id} title={tk(`rules.family.${f.id}`, {}, f.id)} data-testid="rules-family" data-id={f.id} data-head={f.head} onclick={() => onpick(f.id)}>
        <span class="head">
          {#if f.head === 'tick' || f.head === 'dash' || f.head === 'hush'}
            <Sign kind={f.head} size={18} />
          {:else}
            <svg width="18" height="18" aria-hidden="true">
              {#if f.head === 'idle'}<rect class="empty" x="3" y="3" width="12" height="12" rx="3" />{:else}<DrawPicto name={ICON[f.id]} x={0} y={0} size={18} />{/if}
            </svg>
          {/if}
          <b class={f.head}>{said(f.says)}</b>
          <span class="count">{count(f.squares.length)[0]}<span class="unit">{' '}{count(f.squares.length)[1]}</span></span>
        </span>
        <span class="squares">
          {#each f.squares as s (s.kind)}<Mark tone={s.tone} title={tip(s)} kind={s.kind} />{/each}
        </span>
      </button>
    {/each}
  </div>
</div>

<style>
  .families {
    container-type: inline-size;
    padding: var(--s2) var(--s3) var(--s3);
  }
  h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s2);
  }
  @container (max-width: 880px) {
    .grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container (max-width: 480px) {
    .grid {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .family {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    min-width: 0;
    text-align: left;
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    color: var(--text);
  }
  .family:hover,
  .family[aria-pressed='true'] {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .head b {
    flex: 1;
    min-width: 0;
    font-size: var(--t2);
  }
  b.bad {
    color: var(--bad-ink);
  }
  b.warn {
    color: var(--warn-ink);
  }
  b.dash,
  b.idle,
  b.hush,
  .count {
    color: var(--muted);
  }
  .count {
    font-size: var(--t1);
    white-space: nowrap;
  }
  .empty {
    fill: var(--surface);
    stroke: var(--muted);
  }
  .squares {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  /* Four cards on a narrower drawing: the number alone, so that the sentence holds on one line. */
  @container (min-width: 881px) and (max-width: 1040px) {
    .unit {
      display: none;
    }
    /* The fourteen squares of the brokers on one line. */
    .squares {
      gap: var(--s1);
    }
  }
</style>
