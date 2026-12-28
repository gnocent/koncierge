<script lang="ts">
  // Thirteen weeks, day by day: a column by week, a line by day of the week, the sentence at the right. A day of failures opens its journal.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import Card from '../../components/frame/Card.svelte';
  import { date } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Habit, HabitDay } from './habit';

  let { h, onday }: { h: Habit; onday: (day: HabitDay) => void } = $props();

  const said = (d: HabitDay) => (d.state === 'unseen' ? t('csheet.habit.cellUnseen', { date: date(d.at / 1000) }) : tn('csheet.habit.cell', d.n, { date: date(d.at / 1000) }));
  const days = [1, 2, 3, 4, 5, 6, 7];
</script>

{#snippet failed()}<Sign paint="url(#gd-late)" />{/snippet}
{#snippet clear()}<Sign paint="url(#gd-ok)" />{/snippet}
{#snippet unseen()}<Sign kind="missing" />{/snippet}

<Card testid="connector-habit" plein legende={[{ signe: failed, texte: t('csheet.habit.failed') }, { signe: clear, texte: t('csheet.habit.clear') }, { signe: unseen, texte: t('csheet.habit.unseen') }]}>
  <DrawDefs />
  <DrawBox label={t('csheet.habit.head')} minH={360}>
    {#snippet children(w, height)}
      {@const top = 58}
      {@const side = w < 1000 ? 280 : 340}
      {@const a = 108}
      {@const cw = (w - side - a) / 13}
      {@const rh = Math.min(48, (height - top - 8) / 7)}
      {@const mid = top + 3.5 * rh}
      <text class="m" x={a} y="24">{t('csheet.habit.head')}</text>
      {#each days as d (d)}<text class="m" x={a - 12} y={top + (d - 0.5) * rh + 4.5} text-anchor="end">{tk(`connect.rec.day.${d}`)}</text>{/each}
      {#each h.weeks as week, i (week.head)}
        <text class="m" x={a + (i + 0.5) * cw} y={top - 12} font-size="12" text-anchor="middle">{week.head}</text>
        {#each week.days as d, j (j)}
          {#if d}
            {#snippet cell()}
              <g use:tip={said(d)}>
                <rect class={d.state} x={a + i * cw + 2} y={top + j * rh + 2} width={cw - 4} height={rh - 4} rx="6" fill="url(#gd-{d.state === 'fail' ? 'late' : d.state === 'none' ? 'ok' : 'missing'})" />
                {#if d.n}<text class="b" x={a + (i + 0.5) * cw} y={top + (j + 0.5) * rh + 5} font-size="15" text-anchor="middle">{d.n}</text>{/if}
              </g>
            {/snippet}
            {#if d.state === 'fail'}
              <DrawPick label={said(d)} pressed={false} onpick={() => onday(d)} data-testid="connector-habit-day" data-day={d.key}>{@render cell()}</DrawPick>
            {:else}
              <g data-testid="connector-habit-day" data-day={d.key} data-state={d.state}>{@render cell()}</g>
            {/if}
          {/if}
        {/each}
      {/each}
      {#each h.words as line, i (i)}
        <text class={i ? 'm' : 'b'} x={w - side + 24} y={mid + (i ? -12 + i * 20 : -34)} font-size={i ? 13 : 18} data-testid="connector-habit-words">{line}</text>
      {/each}
    {/snippet}
  </DrawBox>
</Card>

<style>
  .none {
    stroke: color-mix(in srgb, var(--ok) 25%, var(--surface));
  }
  .unseen {
    opacity: 0.5;
  }
</style>
