<script lang="ts">
  // The four checks of « why it can stop », one card each, and under them what no card says.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { t } from '../../../lib/i18n';
  import type { Checks } from './checks';

  let { checks, racks }: { checks: Checks; racks: string[] } = $props();
  const colour = (rack: string | undefined) => {
    const i = rack === undefined ? -1 : racks.indexOf(rack);
    return i >= 0 && i < 3 ? `var(--rack-${i + 1})` : 'var(--rack-n)';
  };
  const MARK = { ok: '✓', warn: '!', bad: '✗', mute: '?' };
</script>

<ul class="checks" data-testid="restart-ready-facts">
  {#each checks.cards as c (c.id)}
    <li class="card {c.level}" data-check={c.id}>
      <span class="mark" aria-hidden="true">{MARK[c.level]}</span>
      <span class="words">
        <b>{c.title}</b>
        <span class="said">{c.text}</span>
        {#each c.facts as f (f.code)}<span class="said" data-fact={f.code}>{f.text}</span>{/each}
      </span>
      <span class="draw">
        {#each c.copies ?? [] as copy, k (k)}<i class="sq {copy}" title={t(`brst.check.copy.${copy}`)}></i>{/each}
        {#each c.voters ?? [] as v (v.id)}
          <i class="voter {v.state}" style:--c={colour(v.rack)} title={t('brst.check.voter', { id: v.id })}>{v.id}</i>
        {/each}
        {#if c.others}
          <span class="grid">{#each c.others as b (b.id)}<i class="dot {b.off ? 'gone' : 'ok'}" title={t('brst.scope.broker', { id: b.id })}></i>{/each}</span>
        {/if}
        {#if c.id === 'controller'}<svg width="24" height="24" aria-hidden="true"><DrawPicto name="controller" x={0} y={0} size={24} /></svg>{/if}
      </span>
    </li>
  {/each}
  {#each checks.notes as n (n.id)}
    <li class="note" data-fact={n.fact} data-check={n.fact ? undefined : n.id}>{n.text}</li>
  {/each}
</ul>

<style>
  .checks {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    height: 100%;
    overflow: auto;
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  .card {
    flex: 1 0 auto;
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .card.warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 7%, var(--surface));
  }
  .card.bad {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .mark {
    flex: none;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    border: 1.5px solid var(--border-strong);
    text-align: center;
    line-height: 18px;
    font-weight: 700;
    color: var(--muted);
  }
  .ok .mark {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .warn .mark {
    border-color: var(--warn);
    color: var(--warn-ink, var(--warn));
  }
  .bad .mark {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .words {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }
  .said {
    color: var(--muted);
  }
  .bad .said {
    color: var(--bad-ink);
  }
  .draw {
    display: flex;
    flex: none;
    gap: var(--s1);
    align-items: center;
  }
  i {
    display: inline-block;
    font-style: normal;
    border: 1px solid var(--ok);
  }
  .sq {
    width: 16px;
    height: 16px;
    border-radius: var(--r1);
  }
  .ok:is(i) {
    background: color-mix(in srgb, var(--ok) 30%, var(--surface));
  }
  .late {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .gone,
  .voter.off {
    border-color: var(--bad);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--bad) 45%, var(--surface)) 0 2px, var(--surface) 2px 5px);
  }
  .voter {
    min-width: 24px;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border-color: var(--c);
    text-align: center;
    font-weight: 600;
  }
  .voter.kept {
    background: color-mix(in srgb, var(--c) 20%, var(--surface));
  }
  .voter.unknown {
    border-style: dashed;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(6, 9px);
    gap: var(--s1);
  }
  .dot {
    width: 9px;
    height: 9px;
    border-radius: var(--r1);
  }
  .note {
    padding: 0 var(--s2);
    color: var(--muted);
  }
</style>
