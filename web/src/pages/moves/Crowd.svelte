<script lang="ts">
  // Too many brokers to draw one by one: a line per giving machine, the receivers by broker or folded by machine, each partition a square.
  // The ribbons go by rack through the job. A figure that is not read is a dash. Presentation only: the model and the crowd are given.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { jobTitle } from '../../lib/actions';
  import type { MoveItemState, MoveJob, MoveProgress } from '../../lib/api/actions';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS, type Tint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { busyOf, plannedOf, takerEnd, SQUARE_STATES, squarePer, squareRuns, type Crowd, type GiverMachine, type Model, type Part } from './model';
  import { copiedOf, giverLeft } from './partial';
  import type { Lu } from './address';
  import type { Next } from '../../lib/again.svelte';
  import Search from './Search.svelte';

  let {
    job,
    model,
    crowd,
    progress,
    silent,
    picked,
    pickedHost,
    state: shown,
    onpick,
    onhost,
    onstate,
    onfind,
    nextOf,
    nextHost,
  }: {
    job: MoveJob;
    model: Model;
    crowd: Crowd;
    progress?: MoveProgress;
    silent?: number;
    picked: number | null;
    pickedHost: string | null;
    /** The state the screen is kept to: the other squares pale. */
    state?: MoveItemState;
    onpick: (broker: number) => void;
    onhost: (host: string) => void;
    onstate: (state: MoveItemState | null) => void;
    onfind: (lu: Lu) => void;
    /** What a second click on this broker does: a receiving one is shown alone, else its page opens. */
    nextOf: (broker: number, name: string) => Next | undefined;
    /** The same for a machine: its page. */
    nextHost: (host: string) => Next | undefined;
  } = $props();

  const TOP = 34;
  const HEAD = 28;
  const BETWEEN = 10;
  const STEP = [14, 34] as const;
  const NAME = 100;
  const CELL = 4;
  const ROWS = 3;

  const over = $derived(job.state === 'done' || job.state === 'cancelled');
  const stopped = $derived(job.state === 'paused' || job.state === 'cancelling' || silent !== undefined);
  const known = $derived(model.total !== null);
  const slow = $derived(!over && !stopped ? progress?.slow_host : undefined);

  interface Line { key: string; label: string; rack: string; host: string; broker: number | null; parts: Part[]; endMs: number | null; lost: boolean; end: ReturnType<typeof takerEnd>; failed: number; size: number | null; blind: boolean }
  /** A box of receivers: one machine with its brokers, or one rack with its machines. */
  interface Box { key: string; title: string; icon: 'machine' | 'rack'; rack: string; right?: string; lines: Line[] }

  const partsOf = (r: Model['receivers'][number]) => SQUARE_STATES.flatMap((s) => r.queue[s]);
  const giverLines = $derived(model.racks.map((rack) => ({ rack, lines: crowd.givers.filter((g) => g.rack === rack) })));
  const leftOf = (g: GiverMachine) => (known ? giverLeft(g, over, model.drawn < model.partitions) : null);
  const at = (host: string) => model.receivers.filter((r) => r.host === host);
  const endedAt = (list: Model['receivers']) => ({ end: takerEnd(job, list), failed: list.reduce((n, r) => n + r.failed, 0) });
  const some = (n: number) => `${model.drawn < model.partitions ? '≥ ' : ''}${num(n)}`;
  const boxes = $derived.by<Box[]>(() => {
    if (crowd.takers) {
      return model.racks.map((rack) => ({
        key: rack,
        title: rack,
        icon: 'rack' as const,
        rack,
        lines: crowd.takers!.filter((m) => m.rack === rack).map((m) => ({ key: m.host, label: m.host, rack, host: m.host, broker: null, parts: m.parts, endMs: m.end.ms, lost: m.lost, ...endedAt(at(m.host)), size: known ? copiedOf(at(m.host)) : null, blind: at(m.host).some((r) => r.blind) })),
      }));
    }
    const hosts = [...new Set(model.receivers.map((r) => r.host))];
    return hosts.map((host) => {
      const mine = model.receivers.filter((r) => r.host === host);
      return {
        key: host,
        title: host,
        icon: 'machine' as const,
        rack: mine[0].rack,
        right: mine.every((r) => r.fresh) ? t('movesp.crowd.newRack', { rack: mine[0].rack }) : mine[0].rack,
        lines: mine.map((r) => ({ key: `b${r.broker}`, label: t('movesp.draw.broker', { id: r.broker }), rack: r.rack, host, broker: r.broker, parts: partsOf(r), endMs: r.end_ms ?? null, lost: r.lost, ...endedAt([r]), size: known ? copiedOf([r]) : null, blind: r.blind })),
      };
    });
  });

  const high = (w: number) => {
    const left = giverLines.reduce((n, z) => n + z.lines.length, 0);
    const right = boxes.reduce((n, z) => n + z.lines.length, 0);
    return TOP + 18 + Math.max(giverLines.length * (HEAD + BETWEEN) + left * w, boxes.length * (HEAD + BETWEEN) + right * w);
  };
  const least = $derived(Math.max(360, high(STEP[0])));

  function layout(h: number) {
    const fit = (lines: number, groups: number) => Math.max(STEP[0], Math.min(STEP[1], Math.floor((h - TOP - 18 - groups * (HEAD + BETWEEN)) / Math.max(1, lines))));
    const stack = <T extends { lines: unknown[] }>(list: T[]) => {
      const step = fit(list.reduce((n, z) => n + z.lines.length, 0), list.length);
      let y = TOP;
      return list.map((z) => {
        const at = { ...z, y, h: HEAD + z.lines.length * step + 4, step };
        y += at.h + BETWEEN - 4;
        return at;
      });
    };
    return { give: stack(giverLines), take: stack(boxes) };
  }

  function columns(w: number) {
    const b = Math.round(Math.max(270, w * 0.33));
    const l = b + 40;
    const r = l + Math.round(Math.min(220, Math.max(180, w * 0.2)));
    return { a: 2, b, l, r, c: r + 40, d: w - 2 };
  }

  /** How far the squares go on each side, and what one stands for. */
  function scale(x: ReturnType<typeof columns>) {
    const give = x.b - x.a - NAME - 82;
    const take = x.d - x.c - NAME - 108;
    const cells = (w: number) => Math.max(1, Math.floor(w / CELL)) * ROWS;
    return squarePer(
      [...crowd.givers.map((g) => g.parts), ...boxes.flatMap((b) => b.lines.map((l) => l.parts))],
      cells(Math.min(give, take)),
    );
  }

  function squares(parts: Part[], per: number, x: number, y: number) {
    return squareRuns(parts, per).map((run) => {
      let d = '';
      for (let i = run.from; i < run.from + run.n; i++) d += `M${x + Math.floor(i / ROWS) * CELL} ${y + (i % ROWS) * CELL}h3v3h-3z`;
      return { state: run.state, d };
    });
  }
  const fill = (state: (typeof SQUARE_STATES)[number], tint: Tint) =>
    state === 'failed' ? TINTS.bad : state === 'moving' ? TINTS[tint] : `color-mix(in srgb, ${TINTS[tint]} ${state === 'done' ? 62 : 20}%, var(--surface))`;

  const shareOf = (copied: number | null, total: number) => (known && total && copied !== null ? copied / total : null);
  /** By rack: what its takers get, the share of it copied, and the slow machine when it is one of them. */
  const racks = $derived(
    model.racks.map((rack) => {
      const mine = model.receivers.filter((r) => r.rack === rack);
      const total = mine.reduce((n, r) => n + r.total_bytes, 0);
      const part = shareOf(copiedOf(mine), total);
      const late = slow && mine.some((r) => r.host === slow.host) ? slow : undefined;
      return { rack, part, late };
    }),
  );

  function ribbons(x: ReturnType<typeof columns>, h: number, at: ReturnType<typeof layout>) {
    const size = (parts: Part[]) => (known ? parts.filter((p) => p.state !== 'failed').reduce((n, p) => n + p.bytes, 0) : parts.length);
    const copied = (parts: Part[]) => (known ? parts.reduce((n, p) => n + (p.copied ?? 0), 0) : parts.filter((p) => p.state === 'done').length);
    const [y0, y1] = [TOP + 140, h - 60];
    const band = (y1 - y0) / Math.max(1, model.racks.length);
    const give: { key: string; tint: Tint; pts: { x: number; y: number; w: number }[] }[] = [];
    const take: { key: string; tint: Tint; part: number; late: boolean; pts: { x: number; y: number; w: number }[]; done: { x: number; y: number; w: number }[] }[] = [];
    const bars: { rack: string; tint: Tint; y: number; h: number; top: number }[] = [];
    model.racks.forEach((rack, i) => {
      const tint = rackTint(rack, model.racks);
      const from = at.give.filter((z) => z.rack === rack).flatMap((z) => z.lines.map((g, n) => ({ key: g.host, v: size(g.parts), y: z.y + HEAD + n * z.step + z.step / 2 })));
      const to = at.take.filter((z) => z.rack === rack).flatMap((z) => z.lines.map((l, n) => ({ l, v: size(l.parts), y: z.y + HEAD + n * z.step + z.step / 2 })));
      const most = Math.max(from.reduce((n, f) => n + f.v, 0), to.reduce((n, f) => n + f.v, 0));
      const room = band - 34;
      const thick = most ? (room * 0.55) / most : 0;
      const top = y0 + i * band + 24;
      const mid = top + room / 2;
      bars.push({ rack, tint, y: top, h: room, top: y0 + i * band + 12 });
      let a = mid - (from.reduce((n, f) => n + f.v, 0) * thick) / 2;
      for (const f of from) {
        const w = Math.max(1, f.v * thick);
        give.push({ key: f.key, tint, pts: [{ x: x.b - 6, y: f.y, w: Math.min(w * 2, 12) }, { x: x.l + 4, y: a + w / 2, w }] });
        a += f.v * thick;
      }
      const gap = to.length > 1 ? (room * 0.4) / (to.length - 1) : 0;
      let b = mid - (to.reduce((n, f) => n + f.v, 0) * thick + gap * (to.length - 1)) / 2;
      for (const f of to) {
        const w = Math.max(1, f.v * thick);
        const c = b + w / 2;
        b += w + gap;
        const part = f.v && !f.l.blind ? Math.min(1, copied(f.l.parts) / f.v) : 0;
        const thread = (off: number, width: number) => [
          { x: x.l + 4, y: c + off, w: width },
          { x: x.r, y: c + off, w: width },
          { x: x.c + 8, y: f.y + off * 0.5, w: width },
        ];
        take.push({ key: f.l.key, tint, part, late: slow?.host === f.l.host, pts: thread((w * part) / 2, w * (1 - part)), done: thread(-(w * (1 - part)) / 2, w * part) });
      }
    });
    return { give, take, bars };
  }

  const box = $derived.by<{ title: string; sub: string; level?: 'warn' | 'bad'; icon: 'gauge' | 'hourglass' | 'caution' }>(() => {
    if (silent !== undefined) return { icon: 'hourglass', level: 'warn', title: t('movesp.pill.silent'), sub: t('movesp.draw.since', { time: timeOfDay(silent) }) };
    if (job.state === 'paused') return { icon: 'caution', level: 'bad', title: t('movesp.draw.paused'), sub: '' };
    if (job.state === 'cancelling') return { icon: 'hourglass', title: t('movesp.pill.cancelling'), sub: '' };
    const capped = !over && model.busy.some((r) => r.pace === 'capped');
    return { icon: 'gauge', level: capped ? 'warn' : undefined, title: job.rate ? `${bytes(job.rate)}/s` : t('movesp.draw.noThrottle'), sub: t(capped ? 'movesp.draw.capped' : 'movesp.draw.throttle') };
  });
  const title = $derived(jobTitle(job.kind, job.target, job.request));
  const planned = $derived(plannedOf(model, job));
  const share = $derived(planned && model.copied !== null ? `${Math.round(100 * (model.copied / planned))} %` : '—');
  const words = $derived(!known ? t(progress || over ? 'movesp.why.sizes' : 'movesp.why.noProgress') : model.copied === null ? t('movesp.draw.noCopy') : t('movesp.draw.copiedOf', { copied: bytes(model.copied), total: bytes(planned!) }));
  const chips = $derived((['failed', 'moving', 'pending', 'done'] as const).filter((s) => s !== 'failed' || model.counts.failed));
  const sizeOf = (v: number | null) => (v === null ? '—' : bytes(v));
  const count = (parts: Part[], s: MoveItemState) => parts.filter((p) => p.state === s).length;
  const said = (name: string, parts: Part[]) => t('movesp.crowd.said', { name, done: some(count(parts, 'done')), moving: some(count(parts, 'moving')), pending: some(count(parts, 'pending')), failed: some(count(parts, 'failed')) });
</script>

<div class="crowd" style:--roomy="{least}px" data-testid="move-flow" data-frozen={silent !== undefined ? 'true' : 'false'} data-crowd="true">
  <DrawDefs />
  {#if silent !== undefined}
    <p class="muted note" data-testid="move-flow-silent">{t('phys.moves.flow.silent', { time: timeOfDay(silent) })}</p>
  {/if}
  <DrawBox label={t('phys.moves.flow.title')} minH={least}>
    {#snippet children(W: number, H: number)}
      {@const x = columns(W)}
      {@const bw = x.r - x.l - 20}
      {@const at = layout(H)}
      {@const each = scale(x)}
      {@const flows = ribbons(x, H, at)}
      <text class="m" x={x.a + 8} y="14">{tn('movesp.crowd.give', crowd.givers.length)}</text>
      <text class="m" x={x.b - 10} y="14" text-anchor="end">{t(over ? 'movesp.draw.given' : 'movesp.draw.left')}</text>
      <foreignObject x={x.l} y="0" width={x.r - x.l} height="30"><Search {model} {onfind} /></foreignObject>
      <text class="m" x={x.c} y="14">{crowd.takers ? tn('movesp.crowd.take', crowd.takers.length) : tn('movesp.crowd.takers', model.receivers.length)}</text>
      <text class="m" x={x.d - 12} y="14" text-anchor="end">{t(over ? 'movesp.draw.got' : stopped ? 'movesp.draw.left' : 'movesp.draw.endAt')}</text>
      <text class="m" x={x.d - 12} y={H - 4} text-anchor="end" font-size="12" data-testid="move-crowd-square">{tn('movesp.crowd.square', each)}</text>
      <rect class="job" x={x.l} y={TOP} width={x.r - x.l} height={H - TOP} rx="10" />
      {#each flows.give as r (r.key)}<DrawFlow points={r.pts} tint={r.tint} />{/each}
      {#each flows.take as r (r.key)}
        {#if r.part < 1}<DrawFlow points={r.pts} tint={r.late ? 'warn' : r.tint} />{/if}
        {#if r.part > 0}<DrawFlow points={r.done} tint={r.late ? 'warn' : r.tint} strong />{/if}
      {/each}
      {#each flows.bars as b, i (b.rack)}
        {@const r = racks[i]}
        <rect x={x.l} y={b.y} width="5" height={b.h} rx="2" fill={TINTS[b.tint]} />
        <text class={[r.late ? 'warn' : 'm', 'halo']} x={x.l + 14} y={b.top} font-size="12">{r.late ? t('movesp.crowd.perBroker', { name: r.late.host, rate: `${bytes(r.late.rate)}/s` }) : t('movesp.crowd.rackShare', { rack: r.rack, pct: r.part === null ? '—' : `${Math.round(100 * r.part)} %` })}</text>
      {/each}

      <DrawPicto name="reassign" x={x.l + 12} y={TOP + 14} size={24} />
      <text class="b" x={x.l + 42} y={TOP + 22} font-size="13">{fitMiddle(title, x.r - x.l - 52, '600 13px sans-serif')}<title>{title}</title></text>
      <text class="m" x={x.l + 44} y={TOP + 41}>{t('movesp.launched', { time: timeOfDay(job.created) })}</text>
      <rect class={['held', box.level]} x={x.l + 10} y={TOP + 54} width={bw} height="48" rx="9" />
      <DrawPicto name={box.icon} x={x.l + 18} y={TOP + 66} size={24} />
      <text class="b" x={x.l + 50} y={TOP + 74} font-size="15">{box.title}</text>
      <text class={box.level ?? 'm'} x={x.l + 50} y={TOP + 92} font-size="12">{fitMiddle(box.sub, bw - 46, '400 12px sans-serif')}</text>
      <text class="b halo" x={(x.l + x.r) / 2} y={H - 30} text-anchor="middle" font-size="24">{share}</text>
      <text class="halo" x={(x.l + x.r) / 2} y={H - 11} text-anchor="middle" font-size="12">{words}</text>

      {#each at.give as z (z.rack)}
        <Zone x={x.a} y={z.y} w={x.b - x.a} h={z.h} tint={rackTint(z.rack, model.racks)} icon="rack" title={z.rack} />
        {#each z.lines as g, n (g.host)}
          {@const y = z.y + HEAD + n * z.step}
          {@const left = leftOf(g)}
          {@const next = nextHost(g.host)}
          <DrawPick label={g.host} pressed={pickedHost === g.host} zoom={next && { x: x.b - 14, y: y + 10, ...next }} onpick={() => onhost(g.host)} data-testid="move-crowd-giver-{g.host}">
            <g use:tip={said(g.host, g.parts)}>
            <rect class={['row', pickedHost === g.host && 'picked']} x={x.a + 6} {y} width={x.b - x.a - 10} height={z.step - 1} rx="5" />
            <text class="b" x={x.a + 10} y={y + z.step / 2 + 4} font-size="12">{fitMiddle(g.host, NAME - 8, '600 12px sans-serif')}</text>
            {#each squares(g.parts, each, x.a + NAME + 10, y + (z.step - ROWS * CELL) / 2) as s (s.state)}
              <path d={s.d} style:fill={fill(s.state, rackTint(z.rack, model.racks))} opacity={shown && shown !== s.state ? 0.2 : 1} />
            {/each}
            <text class={left === 0 && !over ? 'ok' : 'm'} x={x.b - 12} y={y + z.step / 2 + 4} text-anchor="end" font-size="12">{left === 0 && !over ? '✓' : sizeOf(left)}</text>
            </g>
          </DrawPick>
        {/each}
      {/each}
      {#each at.take as z (z.key)}
        <Zone x={x.c} y={z.y} w={x.d - x.c} h={z.h} tint={rackTint(z.rack, model.racks)} icon={z.icon} title={z.title} right={z.right} edge="right" />
        {#each z.lines as l, n (l.key)}
          {@const y = z.y + HEAD + n * z.step}
          {@const on = l.broker === null ? pickedHost === l.host : picked === l.broker}
          {@const late = slow?.host === l.host}
          {@const next = l.broker !== null ? nextOf(l.broker, l.label) : nextHost(l.host)}
          <DrawPick label={l.label} pressed={on} zoom={next && { x: x.c + NAME - 2, y: y + z.step / 2 - 1, ...next }} onpick={() => (l.broker === null ? onhost(l.host) : onpick(l.broker))} data-testid={l.broker === null ? `move-crowd-taker-${l.host}` : `move-flow-node-${l.broker}-to`}>
            <g use:tip={next ? '' : said(l.label, l.parts)}>
            <rect class={[l.broker === null && !late && !l.lost ? 'row' : 'node', l.lost && 'gone', late && 'late', on && 'picked']} x={x.c + 8} {y} width={x.d - x.c - 18} height={z.step - 2} rx="6" />
            <text class="b" x={x.c + 16} y={y + z.step / 2 + 3} font-size="12">{fitMiddle(l.label, NAME - 14, '600 12px sans-serif')}</text>
            {#each squares(l.parts, each, x.c + NAME + 8, y + (z.step - 2 - ROWS * CELL) / 2) as s (s.state)}
              <path d={s.d} style:fill={fill(s.state, rackTint(z.rack, model.racks))} opacity={shown && shown !== s.state ? 0.2 : 1} />
            {/each}
            {#if l.failed}<text class="bad b" x={x.d - 66} y={y + z.step / 2 + 3} text-anchor="end" font-size="12">✗ {num(l.failed)}</text>{/if}
            {#if over || l.end !== 'busy'}
              <text class={l.end === 'done' ? 'ok b' : 'm'} x={x.d - 16} y={y + z.step / 2 + 3} text-anchor="end" font-size="12">{l.end === 'done' ? '✓' : l.end === 'cancelled' ? t('movesp.draw.cancelled') : sizeOf(l.size)}</text>
            {:else}
              <text class={['b', late && 'warn']} x={x.d - 16} y={y + z.step / 2 + 3} text-anchor="end" font-size="12">{l.lost ? t('movesp.draw.lost') : stopped || !l.endMs ? '—' : timeOfDay(l.endMs)}</text>
            {/if}
            </g>
          </DrawPick>
        {/each}
      {/each}
    {/snippet}
  </DrawBox>
  <div class="foot">
    {#each chips as s (s)}
      <button type="button" class="pill" aria-pressed={shown === s} data-testid="move-crowd-chip-{s}" onclick={() => onstate(shown === s ? null : s)}>
        <i class={s}></i>{t(`movesp.crowd.${s}`, { n: num(model.counts[s]) })}
      </button>
    {/each}
    <span class="legend muted" data-testid="move-flow-legend">
      <span>{t(over ? 'movesp.draw.sign.ribbonOver' : 'movesp.draw.sign.ribbon')}</span>
      {#if model.drawn < model.partitions}<span data-testid="move-flow-cut">{tn('movesp.draw.cut', model.drawn, { total: num(model.partitions) })}</span>{/if}
      {#if model.dropped > 0}<span>{t('phys.moves.flow.dropped', { n: num(model.dropped) })}</span>{/if}
    </span>
  </div>
</div>

<style>
  .crowd {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  @media (max-width: 1100px), (max-height: 699px) {
    .crowd {
      --draw-min: var(--roomy);
    }
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  rect.job {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
    stroke: var(--border-strong);
  }
  rect.node,
  rect.held {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  rect.row {
    fill: transparent;
  }
  rect.row.picked,
  rect.node.picked {
    stroke: var(--accent);
    stroke-width: 2;
  }
  rect.held.warn,
  rect.node.late {
    stroke: var(--warn);
    stroke-width: 2;
  }
  rect.held.bad,
  rect.node.gone {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
  .crowd :global(text.ok) {
    fill: var(--ok-ink);
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s2);
    font-size: var(--t2);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--surface);
    color: var(--text);
    font-family: inherit;
    font-size: var(--t1);
    cursor: pointer;
  }
  .pill[aria-pressed='true'] {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .pill i {
    width: 10px;
    height: 10px;
    border-radius: var(--r1);
    background: var(--rack-n);
  }
  .pill i.failed {
    background: var(--bad);
  }
  .pill i.pending {
    background: color-mix(in srgb, var(--rack-n) 25%, var(--surface));
  }
  .pill i.done {
    background: color-mix(in srgb, var(--rack-n) 62%, var(--surface));
  }
  .legend {
    font-size: var(--t2);
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin-left: auto;
  }
</style>
