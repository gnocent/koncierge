<script lang="ts">
  // The drawing of the Clean-up screen: every object goes through three gates, left to right, as thick as the disk it takes. What
  // passes all three comes out at the right as space given back; what is held stops at its gate, with the cause.
  import type { CleanupCandidate } from '../../lib/api/cleanup';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { askedWord, type Held } from '../../pages/cleanup/send';
  import type { Tint } from '../../lib/groupDraw';
  import { bytes, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import type { Picto } from '../../lib/pictos';
  import { GATES, given, thickness, tickable, why, type Gate, type Item } from '../../pages/cleanup/gates';
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawDefs from '../group/draw/DrawDefs.svelte';
  import DrawFigure from '../group/draw/DrawFigure.svelte';
  import DrawFlow from '../group/draw/DrawFlow.svelte';
  import DrawMark from '../group/draw/DrawMark.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Zone from '../group/draw/Zone.svelte';

  let { cluster, asked, reserve = 0, items, selected, chosen, security, ontoggle, onchoose }: { cluster: string; asked: ReadonlyMap<string, Held>; reserve?: number; items: Item[]; selected: ReadonlySet<string>; chosen?: string; security: boolean; ontoggle: (key: string) => void; onchoose: (key: string) => void } = $props();

  const KINDS: { kind: CleanupCandidate['kind']; tint: Tint; icon: Picto }[] = [
    { kind: 'topic', tint: 'produced', icon: 'cylinder' },
    { kind: 'group', tint: 'read', icon: 'people' },
    { kind: 'acl', tint: 'rack1', icon: 'lock' },
  ];
  const TOP = 38, HEAD = 24, GAP = 8, FOOT = 34;
  let innerHeight = $state(900);

  // The rows take what the window leaves, so that the page holds on one screen.
  const kinds = $derived(KINDS.filter((k) => items.some((i) => i.object.kind === k.kind)).length);
  const rowHeight = $derived(Math.max(26, Math.min(52, Math.floor((innerHeight - 428 - reserve - TOP - FOOT - kinds * (HEAD + 4 + GAP)) / Math.max(1, items.length)))));
  const zones = $derived.by(() => {
    let y = TOP;
    return KINDS.flatMap((k) => {
      const rows = items.filter((i) => i.object.kind === k.kind);
      if (!rows.length) return [];
      const zone = { ...k, y, h: HEAD + 4 + rows.length * rowHeight, rows: rows.map((item, n) => ({ item, y: y + HEAD + (n + 0.5) * rowHeight })) };
      y += zone.h + GAP;
      return [zone];
    });
  });
  const end = $derived(zones.length ? zones[zones.length - 1].y + zones[zones.length - 1].h : TOP);
  const height = $derived(Math.max(end, TOP + 240) + FOOT);
  const rows = $derived(zones.flatMap((z) => z.rows.map((r) => ({ ...r, icon: z.icon }))));
  const going = $derived(rows.filter((r) => r.item.ready));
  const most = $derived(Math.max(0, ...items.map((i) => i.object.bytes ?? 0)));
  const freed = $derived(going.reduce((n, r) => n + (r.item.object.bytes ?? 0), 0));
  const unsized = $derived(going.filter((r) => r.item.object.kind === 'topic' && r.item.object.bytes === undefined).length);
  const counts = $derived(
    KINDS.flatMap((k) => {
      const n = going.filter((r) => r.item.object.kind === k.kind).length;
      if (!n) return [];
      const words = k.kind === 'topic' ? tn('menage.sel.topics', n, { n: num(n) }) : k.kind === 'group' ? tn('menage.sel.groups', n, { n: num(n) }) : tn('cls.draw.acls', n, { n: num(n) });
      return [{ icon: k.icon, words }];
    }),
  );

  const family = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (s: string, w: number) => fitMiddle(s, w, `600 13px ${family()}`);
  const width = (s: string) => textWidth(s, `13px ${family()}`);

  const name = (c: CleanupCandidate) => (c.acl ? c.acl.principal.replace(/^User:/, '') : c.name);
  function side(c: CleanupCandidate): string {
    if (c.kind === 'topic') return c.bytes === undefined ? t('cls.draw.unread') : bytes(c.bytes);
    if (c.kind === 'group') return tn('cls.draw.offsets', c.partitions, { n: num(c.partitions) });
    return c.acl ? `${c.acl.operation} ${c.acl.name}${c.acl.pattern === 'prefixed' ? '*' : ''}` : '';
  }
  const said = (g: Gate) => {
    const w = why(g.gate);
    return t(w.key as 'cls.why.held', w.vars);
  };
  const MARKS = [
    { key: 'cls.draw.legend.passed', state: 'ok' },
    { key: 'cls.draw.legend.stop', state: 'warn' },
    { key: 'cls.draw.legend.unknown', state: 'unknown' },
  ] as const;
  // Where each entry of the legend starts: the grey ribbon, then the three marks.
  function legendAt(): number[] {
    let x = 56 + width(t('cls.draw.legend.go'));
    const at = [x];
    x += 56 + width(t('cls.draw.legend.held'));
    for (const m of MARKS) {
      at.push(x);
      x += 34 + width(t(m.key));
    }
    return at;
  }
  const press = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== ' ' && e.key !== 'Enter') return;
    e.preventDefault();
    act();
  };
</script>

<svelte:window bind:innerHeight />

<div data-testid="menage-gates">
  <DrawDefs />
  <DrawBox label={t('cls.draw.title')} h={height} minW={760}>
    {#snippet children(W)}
      {@const ow = W > 1000 ? 320 : 280}
      {@const bw = W > 1000 ? 210 : 160}
      {@const bx = W - 14 - bw}
      {@const x0 = 14 + ow}
      {@const even = [0.32, 1.32, 2.32].map((k) => x0 + (k * (bx - x0)) / 3.35)}
      <!-- A verdict is never cut: the last gate moves towards the outcome when the causes of the second one need the room. -->
      {@const spoken = (g: Gate) => g.state !== 'passed' && g.state !== 'none'}
      <!-- The causes of the last two gates stand between their marks: room for both when a line has both. -->
      {@const need = Math.max(0, ...rows.map((r) => {
        const two = r.item.gates.slice(1, 3);
        const w = two.filter(spoken).reduce((sum, g) => sum + textWidth(said(g), `600 13px ${family()}`) + 10, 0);
        return w ? w + (two.every(spoken) ? 34 : 22) : 0;
      }))}
      {@const gx = [even[0], even[1], Math.max(even[2], Math.min(even[1] + need, bx - 60))]}
      {@const oh = Math.max(240, Math.min(end - TOP, 268))}
      {@const say = given(going.length, freed, unsized)}
      {@const oy = TOP + Math.max(0, (end - TOP - oh) / 2)}
      {#each zones as z (z.kind)}
        <Zone x={14} y={z.y} w={bx - 44} h={z.h} tint={z.tint} icon={z.icon} title={t(`cls.draw.kind.${z.kind}`)} />
      {/each}
      <text class="m" x="14" y="24">{fit(t('cls.draw.title'), gx[0] - 62)}</text>
      {#each GATES as g, i (g)}
        <path class="rail" d="M{gx[i]} 32V{end}" />
        <text class="b" x={gx[i]} y="24" text-anchor="middle">{t(`cls.draw.gate.${g}`)}</text>
      {/each}

      {#each rows as r (r.item.key)}
        {@const w = thickness(r.item.object.bytes, most, rowHeight)}
        {#if r.item.ready}
          {@const k = going.indexOf(r)}
          <DrawFlow tint="kept" strong points={[{ x: x0 - 8, y: r.y, w }, { x: gx[2], y: r.y, w }, { x: bx, y: oy + 30 + ((k + 0.5) * (oh - 60)) / going.length, w }]} />
        {:else}
          {@const stop = GATES.indexOf(r.item.stop?.name ?? 'read')}
          <DrawFlow points={[{ x: x0 - 8, y: r.y, w }, { x: gx[Math.max(0, stop)], y: r.y, w }]} />
          {#if stop < 2}<path class="after" d="M{gx[stop]} {r.y}H{gx[2]}" />{/if}
        {/if}
      {/each}

      <rect class="out" x={bx} y={oy} width={bw} height={oh} rx="12" />
      <DrawPicto name="disk" x={bx + bw / 2 - 20} y={oy + 20} size={40} />
      <g data-testid="menage-given">
        <DrawFigure x={bx + bw / 2} y={oy + 96} value={say === 'size' ? bytes(freed) : say === 'count' ? num(going.length) : say === 'unread' ? '?' : bytes(0)} words={say === 'size' ? t('cls.draw.given') : say === 'count' ? tn('cls.draw.canGo', going.length) : say === 'unread' ? t('cls.draw.sizeUnread') : t('cls.draw.nothingGoes')} />
      </g>
      {#each counts as c, i (c.icon)}
        <DrawPicto name={c.icon} x={bx + 14} y={oy + 142 + i * 28} />
        <text x={bx + 38} y={oy + 155 + i * 28}>{c.words}</text>
      {/each}
      {#if unsized}<text class="m" x={bx + bw / 2} y={oy + oh - 14} text-anchor="middle">{tn('cls.top.unsized', unsized, { n: num(unsized) })}</text>{/if}

      {#each rows as r (r.item.key)}
        {@const c = r.item.object}
        {@const can = tickable(r.item, security)}
        {@const on = selected.has(r.item.key)}
        {@const h = Math.min(40, rowHeight - 4)}
        {@const request = asked.get(r.item.key)}
        {@const askedSaid = request === undefined ? '' : t(askedWord(request), { id: request.id })}
        {@const word = askedSaid && `${askedSaid} ↗`}
        {@const taken = word ? width(word) + 10 : 0}
        <!-- The name first: the right word takes what it leaves, never under a quarter of the row. -->
        {@const right = fit(side(c), Math.max(ow * 0.25, ow - 80 - taken - width(name(c)) * 1.06))}
        <!-- The row chooses the object; its box, apart, ticks it. -->
        <g
          class="row"
          class:on
          class:chosen={chosen === r.item.key}
          role="button"
          aria-pressed={chosen === r.item.key}
          aria-label={name(c)}
          tabindex="0"
          onclick={() => onchoose(r.item.key)}
          onkeydown={(e) => press(e, () => onchoose(r.item.key))}
          data-testid="menage-row"
          data-name={c.name}
          data-ready={r.item.ready}
        >
          <title>{name(c)}</title>
          <rect class="box" x="24" y={r.y - h / 2} width={ow - 18} height={h} rx="9" />
          {#if !can && request === undefined}<DrawPicto name={r.icon} x={33} y={r.y - 8} />{/if}
          <text class="b" x="56" y={r.y + 4.5}>{fit(name(c), ow - 76 - taken - width(right))}</text>
          <text class="m" x={ow - 4} y={r.y + 4.5} text-anchor="end">{right}</text>
        </g>
        {#if request !== undefined}
          <g role="checkbox" aria-checked="false" aria-disabled="true" aria-label={`${name(c)} : ${askedSaid}`} data-testid="menage-tick-asked" data-name={c.name}>
            <rect class="tick shut" x="34" y={r.y - 7} width="14" height="14" rx="4" />
          </g>
          <a href={href(`/c/${enc(cluster)}/approvals`, { approval: request.id })} data-testid="menage-row-request">
            <text class="asked" x={ow - 10 - width(right)} y={r.y + 4.5} text-anchor="end">{word}</text>
          </a>
        {:else if can}
          <g class="box-tick" class:on role="checkbox" aria-checked={on} aria-label={name(c)} tabindex="0" onclick={() => ontoggle(r.item.key)} onkeydown={(e) => press(e, () => ontoggle(r.item.key))} data-testid="menage-tick" data-name={c.name}>
            <rect class="hit" x="28" y={r.y - h / 2 + 2} width="26" height={h - 4} />
            <rect class="tick" x="34" y={r.y - 7} width="14" height="14" rx="4" />
            {#if on}<path class="check" d="M37.5 {r.y}l2.5 3l5 -6" />{/if}
          </g>
        {/if}
        {#each r.item.gates as g, i (g.name)}
          {#if g.state === 'passed'}
            <DrawMark x={gx[i]} y={r.y} r={9} state="ok" label={t('cls.draw.passed', { gate: t(`cls.draw.gate.${g.name}`) })} />
          {:else if g.state !== 'none'}
            {@const cause = said(g)}
            <!-- The cause of the last gate is written before its mark, the outcome taking the other side. -->
            {@const before = i === 2 && spoken(r.item.gates[1]) ? width(said(r.item.gates[1])) + 14 : 0}
            {@const room = (i === 2 ? gx[2] - gx[1] - before : gx[i + 1] - gx[i]) - 30}
            {@const text = fit(cause, room)}
            {@const tw = width(text) + 10}
            {@const lx = i === 2 ? gx[i] - 14 - tw : gx[i] + 12}
            <DrawMark x={gx[i]} y={r.y} r={9} state={g.state === 'held' ? 'warn' : 'unknown'} label={`${t(`cls.draw.gate.${g.name}`)} : ${cause}`} />
            <g data-testid="menage-cause" data-state={g.state}>
              <title>{cause}</title>
              <rect class="tag" x={lx} y={r.y - 10} width={tw} height="20" rx="4" />
              <text class="b" class:warn={g.state === 'held'} x={lx + 4} y={r.y + 4.5}>{text}</text>
            </g>
          {/if}
        {/each}
      {/each}

      {@const at = legendAt()}
      <g transform="translate(14 {height - 20})">
        <rect class="key go" y="-8" width="30" height="10" />
        <text class="m" x="38" y="2">{t('cls.draw.legend.go')}</text>
        <rect class="key" x={at[0]} y="-8" width="30" height="10" />
        <text class="m" x={at[0] + 38} y="2">{t('cls.draw.legend.held')}</text>
        {#each MARKS as m, i (m.key)}
          <DrawMark x={at[i + 1]} y={-3} state={m.state} label={t(m.key)} />
          <text class="m" x={at[i + 1] + 14} y="2">{t(m.key)}</text>
        {/each}
      </g>
    {/snippet}
  </DrawBox>
</div>

<style>
  .rail {
    stroke: var(--border);
    stroke-width: 1.5;
    stroke-dasharray: 2 4;
  }
  .after {
    stroke: var(--mute);
    stroke-dasharray: 2 5;
  }
  .out,
  .box {
    fill: var(--surface);
    stroke: var(--border);
  }
  .row,
  .box-tick {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .row.on .box,
  .row.chosen .box,
  .box-tick:focus-visible .tick,
  .row:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .tick {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-width: 1.4;
  }
  .on .tick {
    fill: var(--accent);
    stroke: var(--accent);
  }
  .check {
    fill: none;
    stroke: var(--surface);
    stroke-width: 1.8;
  }
  .tick.shut {
    fill: color-mix(in srgb, var(--mute) 35%, var(--surface));
  }
  .asked {
    fill: var(--accent);
  }
  .tag {
    fill: var(--surface);
    opacity: 0.85;
  }
  .warn {
    fill: var(--warn-ink);
  }
  .key {
    fill: var(--mute);
    opacity: 0.35;
  }
  .key.go {
    fill: var(--kept);
    opacity: 0.8;
  }
</style>
