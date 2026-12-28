<script lang="ts">
  // One task in a drawing: its number, and its worker when there is room. Green when it runs, hatched red when it failed, grey when it is
  // paused or stopped, amber while it restarts, amber hatched and dashed without a worker (grey would read as not measured). `named` false: a thin line, no word. `cause`: said in
  // the bubble of a failed task. `DrawDefs` is in the same card.
  import { taskWord } from '../../../lib/connectSay';
  import { fitMiddle } from '../../../lib/fitText';
  import { tint } from '../../../lib/groupDraw';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';

  let { task, x, y, w, h, named = true, cause }: { task: { id: number; state: string; worker?: string }; x: number; y: number; w: number; h: number; named?: boolean; cause?: string } = $props();

  const LOOKS: Record<string, string> = { RUNNING: 'ok', FAILED: 'bad', RESTARTING: 'warn', UNASSIGNED: 'lost' };
  const look = $derived(LOOKS[task.state] ?? 'off');
  const fill = $derived(look === 'ok' || look === 'warn' ? tint(look, 'chip') : look === 'bad' ? 'url(#gd-stuck)' : look === 'lost' ? 'url(#gd-stripe-warn)' : 'url(#gd-off)');
  const worker = $derived(task.worker?.replace(/:8083$/, ''));
  const say = $derived(w > 74 ? t('csay.task.name', { id: task.id }) : String(task.id));
  const bubble = $derived.by(() => {
    const vars = { id: task.id, worker: task.worker ?? '', state: taskWord(task.state, { t }) };
    const about = t(task.worker ? 'csay.task.about' : 'csay.task.aboutAlone', vars);
    return cause ? `${about}\n${cause}` : about;
  });
  const middle = $derived(y + h / 2 + 4.5);
  const family = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
</script>

<g use:tip={bubble}>
  <rect class="paper" {x} {y} width={w} height={h} rx={Math.min(6, h / 3)} />
  <rect class="face {look}" {x} {y} width={w} height={h} rx={Math.min(6, h / 3)} {fill} />
  {#if named && w > 26}
    <!-- Words over hatching get a plate of their own. -->
    {#if look === 'bad' || look === 'lost'}<rect class="paper" x={x + 6} y={y + h / 2 - 10} width={say.length * 7.2 + 8} height="20" rx="5" />{/if}
    <text class="b" class:bad={look === 'bad'} x={x + 10} y={middle} font-size="13">{say}</text>
    {#if w > 170 && worker}
      <text class="m" class:halo={look === 'bad' || look === 'lost'} x={x + w - 9} y={middle} font-size="12" text-anchor="end">{fitMiddle(worker, w - 90, `12px ${family()}`)}</text>
    {/if}
  {/if}
</g>

<style>
  .paper {
    fill: var(--surface);
  }
  .face {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
    stroke-width: 1;
  }
  .face.ok {
    stroke: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
  .face.warn {
    stroke: var(--warn);
  }
  .face.bad {
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .face.lost {
    stroke: var(--warn);
    stroke-dasharray: 3 2.5;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4px;
  }
</style>
