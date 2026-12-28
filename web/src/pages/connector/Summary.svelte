<script lang="ts">
  // The Summary of one connector, from left to right: what it reads, its tasks, where it writes. A failed task says what its trace says and
  // carries its gestures; a dashed line says where nothing gets through.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawObject from '../../components/group/draw/DrawObject.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import Card from '../../components/frame/Card.svelte';
  import type { Connector } from '../../lib/api/ecosystem';
  import { fitMiddle } from '../../lib/fitText';
  import { num, quoted } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { summary, type TaskCard } from './summary';

  let {
    connector,
    now,
    onrestart,
    restarting,
    onsetting,
  }: {
    connector: Connector;
    /** Seconds, the date of the view. */
    now: number;
    /** Absent when gestures are closed. */
    onrestart?: (task: number) => void;
    /** The task whose restart is being asked. */
    restarting?: number;
    onsetting: (key: string) => void;
  } = $props();

  const sink = $derived(connector.type === 'sink');
  // The lines the drawing can hold, by its height.
  let rows = $state(12);
  const s = $derived(summary({ connector, now, rows, words: { t, tn } }));
  const failed = $derived(s.tasks.some((x) => x.tone === 'bad'));
  const blocked = $derived(s.emptyGroup);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const cut = (text: string, room: number, size = 13, weight = 400) => fitMiddle(text, room, `${weight} ${size}px ${family}`);
  const fits = (height: number) => Math.max(3, Math.floor((height - 130) / 24));
  function measure(_: SVGGElement, height: number) {
    rows = fits(height);
    return { update: (h: number) => void (rows = fits(h)) };
  }
  /** At most two lines, cut at a space. */
  function two(text: string, room: number): string[] {
    const per = Math.max(10, Math.floor(room / 7.2));
    if (text.length <= per) return [text];
    const at = text.lastIndexOf(' ', per);
    const end = at > 0 ? at : per;
    return [text.slice(0, end), cut(text.slice(end).trim(), room)];
  }
  /** As many lines as it takes: a note is never cut. */
  function wrap(text: string, room: number): string[] {
    const per = Math.max(10, Math.floor(room / 7.2));
    const lines: string[] = [];
    let rest = text;
    while (rest.length > per) {
      const at = rest.lastIndexOf(' ', per);
      const end = at > 0 ? at : per;
      lines.push(`${rest.slice(0, end)} `);
      rest = rest.slice(end).trim();
    }
    return [...lines, rest];
  }
</script>

{#snippet gesture(x: number, y: number, w: number, text: string, strong: boolean)}
  <rect class="button" class:strong {x} {y} width={w} height="30" rx="9" />
  <text class="act" class:strong x={x + w / 2} y={y + 20} text-anchor="middle">{text}</text>
{/snippet}

{#snippet card(k: TaskCard, x: number, y: number, w: number, h: number)}
  {@const bad = k.tone === 'bad'}
  <g data-testid="connector-task" data-task={k.id} data-state={k.state}>
    <rect class="task" class:bad {x} {y} width={w} height={h} rx="11" />
    <DrawPicto name="queue" x={x + 14} y={y + 12} size={24} />
    <text class="b" x={x + 48} y={y + 24} font-size="15">{t('csheet.sum.task', { id: k.id })}</text>
    <text class={bad ? 'bad' : k.tone === 'ok' ? 'ok' : 'm'} x={x + 48} y={y + 42}>{cut(k.head, w - 60)}</text>
    {#if k.worker}<text class="m" x={x + w - 14} y={y + 24} text-anchor="end">{cut(k.worker, w - 150)}</text>{/if}
    {#if bad}
      {@const lines = k.quote ? two(quoted(k.quote), w - 32) : []}
      {@const after = 70 + lines.length * 19}
      {#if h >= 100}
        <g use:tip={k.quote ?? ''}>
          {#each lines as line, i (i)}<text class="b" x={x + 16} y={y + 68 + i * 19} font-size="13">{line}</text>{/each}
        </g>
      {/if}
      {#if k.text && h >= after + 62}
        {#each h >= after + 81 ? two(k.text, w - 32) : [cut(k.text, w - 32)] as line, i (i)}<text class="m" x={x + 16} y={y + after + 4 + i * 17}>{line}</text>{/each}
      {/if}
    {:else if k.text && h >= 90}
      {#each two(k.text, w - 32) as line, i (i)}<text x={x + 16} y={y + 68 + i * 19}>{line}</text>{/each}
    {/if}
    {#if h >= 130}
      {@const gy = y + h - 42}
      {#if onrestart && (bad || (k.tone === 'ok' && s.emptyGroup))}
        <DrawPick label={`${t('csheet.sum.restart')} · ${t('csheet.sum.task', { id: k.id })}`} pressed={restarting === k.id} onpick={() => onrestart(k.id)} data-testid="connector-task-restart">
          {@render gesture(x + 16, gy, 104, t('csheet.sum.restart'), bad)}
        </DrawPick>
      {/if}
      {#if k.setting}
        <DrawPick label={t('csheet.sum.setting')} pressed={false} onpick={() => onsetting(k.setting!)} data-testid="connector-task-setting">
          <rect class="hit" x={x + 132} y={gy} width="150" height="30" />
          <text class="act" x={x + 136} y={gy + 20}>{t('csheet.sum.setting')}</text>
        </DrawPick>
      {/if}
    {/if}
  </g>
{/snippet}

{#snippet far(x: number, cy: number, w: number)}
  <g data-testid="connector-outside">
    <rect class="box" {x} y={cy - 70} width={w} height="140" rx="11" />
    <DrawPicto name="disk" x={x + w / 2 - 18} y={cy - 56} size={36} />
    <text class="b" x={x + w / 2} y={cy + 6} font-size="15" text-anchor="middle">{s.outside.name}</text>
    {#if s.outside.place}<g use:tip={s.outside.place}><text class="m" x={x + w / 2} y={cy + 28} text-anchor="middle">{cut(s.outside.place, w - 20)}</text></g>{/if}
    {#if s.outside.extra}<text class="m" x={x + w / 2} y={cy + 50} text-anchor="middle">{cut(s.outside.extra, w - 20)}</text>{/if}
  </g>
{/snippet}

{#snippet topics(x: number, y: number, w: number)}
  <DrawObject {x} {y} {w} h={50} icon="messages" title={s.topics.title} sub={s.topics.sub} size={13} />
{/snippet}

{#snippet nothing()}<svg width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><path class="cut-sign" d="M0 6h26" /></svg>{/snippet}
{#snippet unread()}<Sign paint="url(#gd-late)" />{/snippet}

<Card testid="connector-summary" plein legende={[...(failed || blocked ? [{ signe: nothing, texte: t('csheet.sum.blocked') }] : []), ...(s.partitions.some((p) => p.late) ? [{ signe: unread, texte: t('csheet.sum.backlog') }] : [])]}>
  <DrawDefs />
  <DrawBox label={t('csheet.sum.headTasks')} minH={380}>
    {#snippet children(w, h)}
      {@const top = 40}
      {@const foot = h - 10}
      {@const side = Math.round(Math.min(300, w * 0.26))}
      {@const t1 = 14 + side}
      {@const z0 = w - 14 - Math.round(Math.min(260, w * 0.22))}
      {@const gap = Math.round(Math.max(24, w * 0.07))}
      {@const a0 = t1 + gap}
      {@const a1 = z0 - gap}
      {@const n = Math.max(1, s.tasks.length)}
      {@const th = (foot - top - (s.moreTasks ? 22 : 0) - (n - 1) * 12) / n}
      {@const mid = (top + foot) / 2}
      {@const lines = sink ? s.partitions.length : s.positions.length}
      {@const most = sink ? s.more : s.morePositions}
      {@const rh = Math.min(sink ? 36 : 44, (foot - top - 62 - 20) / Math.max(1, lines))}
      <g use:measure={h}></g>
      <text class="m" x="14" y="24">{t('csheet.sum.headReads')}</text>
      <text class="m" x={a0} y="24">{t('csheet.sum.headTasks')}</text>
      <text class="m" x={z0} y="24">{t('csheet.sum.headWrites')}</text>

      {#each s.tasks as k, i (k.id)}
        {@const cy = top + i * (th + 12) + th / 2}
        {@const bad = k.tone === 'bad'}
        <path class="link" class:cut={bad || (sink && s.emptyGroup)} d="M{t1 + 6} {mid}C{(t1 + a0) / 2} {mid} {(t1 + a0) / 2} {cy} {a0} {cy}" />
        <path class="link" class:dry={bad || s.emptyGroup} d="M{a1} {cy}C{(a1 + z0) / 2} {cy} {(a1 + z0) / 2} {mid} {z0} {mid}" />
        {@render card(k, a0, top + i * (th + 12), a1 - a0, th)}
      {/each}
      {#if !s.tasks.length}<text class="m" x={a0} y={mid}>{t('csheet.sum.noTask')}</text>{/if}
      {#if s.moreTasks}<text class="m" x={a0} y={foot - 4}>{tn('csheet.sum.moreTasks', s.moreTasks)}</text>{/if}

      {#if sink}
        {@render topics(14, top, side)}
        {@render far(z0, mid, w - 14 - z0)}
        {#each s.partitions as p, i (p.key)}
          {@const c = top + 62 + (i + 0.5) * rh}
          {@const at = connector.sink!.partitions.find((x) => x.topic === p.topic && x.partition === p.partition)!}
          {@const full = t('connector.off.bar', { partition: p.partition, topic: p.topic, position: num(at.position), end: num(at.end), lag: num(p.lag) })}
          <g use:tip={full} role="img" aria-label={full} data-testid="connector-offsets-bar" data-lag={p.lag}>
            <text class="b" x="20" y={c + 4.5}>{p.name}</text>
            <rect x="54" y={c - 5} width={Math.max(0, side - 160) * p.share} height="10" rx="3" fill="url(#gd-late)" />
            <text class={p.late ? 'bad' : 'ok'} x={t1 - 2} y={c + 4.5} text-anchor="end">{p.say}</text>
          </g>
        {/each}
      {:else}
        {@render far(14, top + 70, side)}
        {@render topics(z0, mid - 25, w - 14 - z0)}
      {/if}
      {@const from = sink ? top + 62 : top + 150}
      {@const notes = s.notes.map((note) => ({ ...note, lines: wrap(note.text, a0 - 30) }))}
      {@const under = notes.map((_, i) => notes.slice(i + 1).reduce((n, x) => n + 17 * x.lines.length + 3, 0))}
      {@const tall = notes.reduce((n, x) => n + 17 * x.lines.length + 3, 0)}
      {#each s.positions as p, i (i)}
        {@const y = from + i * 44}
        {#if y + 40 < foot - tall}
          <g use:tip={`${p.partition}\n${p.offset}`} data-testid="connector-offsets-source">
            <text class="m" x="20" y={y + 14} data-testid="connector-offsets-source-partition">{cut(p.partition, side - 12)}</text>
            <text class="b" x="20" y={y + 32} data-testid="connector-offsets-source-offset">{cut(p.offset, side - 12, 13, 600)}</text>
          </g>
        {/if}
      {/each}
      {#if most}<text class="m" x="20" y={foot - 4 - tall}>{tn(sink ? 'csheet.sum.more' : 'csheet.sum.morePositions', most)}</text>{/if}
      {#each notes as note, i (note.testid)}
        <g use:tip={note.text} data-testid={note.testid}>
          {#each note.lines as line, j (j)}<text class="m" x="20" y={foot - 4 - under[i] - 17 * (note.lines.length - 1 - j)}>{line}</text>{/each}
        </g>
      {/each}
    {/snippet}
  </DrawBox>
</Card>

<style>
  .link {
    fill: none;
    stroke: color-mix(in srgb, var(--muted) 50%, var(--surface));
    stroke-width: 2;
  }
  .link.cut {
    stroke: var(--bad);
    stroke-dasharray: 5 5;
  }
  .link.dry {
    stroke-dasharray: 5 5;
  }
  .cut-sign {
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 5 4;
  }
  .task,
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .task.bad {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .button {
    fill: var(--surface);
    stroke: var(--accent);
  }
  .button.strong {
    fill: var(--accent);
  }
  .hit {
    fill: transparent;
  }
  :global(.draw) text.act {
    fill: var(--accent);
    font-weight: 600;
  }
  :global(.draw) text.act.strong {
    fill: var(--surface);
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
