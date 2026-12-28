<script lang="ts">
  // From the account of Koncierge to each Kafka right, then to what the right opens. A missing right is hatched in red with all it shuts beside
  // it; violet reads, blue acts, amber is held for some objects only, dashed is unknown (never a lack), grey with a lock is shut on purpose.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Clusters, { columnHeight } from './Clusters.svelte';
  import type { ClusterRights, FunctionRights, RightNeed, RightView } from '../../lib/api';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { ribbon } from '../../lib/groupDraw';
  import { t, tk, tn } from '../../lib/i18n';
  import type { Tr } from '../../lib/fleetSummary';
  import type { Picto } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import { grantedWords, onWords, readKey, rightKey, zones, type Zone } from './shape';

  let {
    c,
    named,
    rest,
    selected,
    query,
    columnWidth,
    oncluster,
    onread,
  }: {
    c: ClusterRights;
    named: ClusterRights[];
    rest: ClusterRights[];
    /** What the right side shows: the id of a function, or `Operation.Resource`. */
    selected: string;
    query: string;
    columnWidth: (w: number) => number;
    oncluster: (id: string) => void;
    onread: (key: string) => void;
  } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = `600 13px ${family}`;
  const ICON: Record<Zone, Picto> = { topics: 'queue', groups: 'people', cluster: 'cluster', internal: 'controller', none: 'plug' };
  const ACTS = ['Write', 'Create', 'AlterConfigs', 'Alter', 'Delete'];

  const list = $derived(zones(c));
  const rights = $derived(new Map<string, RightView>(c.rights.map((r) => [rightKey(r), r])));
  const needle = $derived(query.trim().toLowerCase());
  const has = (s: string) => c.functions.some((f) => f.state === s);

  const matches = (...words: string[]) => !needle || words.some((w) => w.toLowerCase().includes(needle));

  function bubbleOf(f: FunctionRights) {
    const lost = f.needs.filter((n) => n.state === 'missing' || n.state === 'partial').map((n) => onWords(n, t));
    const name = `${tk(`kr.fn.${f.id}`)} (${tk(`kr.state.${f.state}`)})`;
    return lost.length ? t('krb.lost', { fn: name, needs: lost.join(', ') }) : name;
  }

  interface Pill {
    f: FunctionRights;
    x: number;
    w: number;
    words: string;
    tint: 'produced' | 'read' | 'ok';
  }
  /** The pills of a row: the short names, shorter ones when they do not all fit, then cut to share the room. */
  function pills(functions: FunctionRights[], x0: number, x1: number, pad: number, gap: number): Pill[] {
    const size = (l: string[]) => l.reduce((a, w) => a + textWidth(w, font) + pad + gap, -gap);
    let words = functions.map((f) => tk(`krb.short.${f.id}`));
    // The room between the pills goes before any letter does.
    if (size(words) > x1 - x0) [pad, gap] = [29, 3];
    if (size(words) > x1 - x0) words = functions.map((f, i) => (/^(topic-configs|broker-configs|reassignments-read|scram-write|acl-write|schema-history|connect|registry)$/.test(f.id) ? tk(`krb.tiny.${f.id}`) : words[i]));
    if (size(words) > x1 - x0) pad = 26;
    const over = size(words) - (x1 - x0);
    const text = words.reduce((a, w) => a + textWidth(w, font), 0);
    let x = x0;
    return functions.map((f, i) => {
      const room = textWidth(words[i], font) * (over > 0 ? Math.max(0, (text - over) / text) : 1);
      const said = over > 0 ? fitMiddle(words[i], room, font) : words[i];
      const w = textWidth(said, font) + pad;
      const pill: Pill = { f, x, w, words: said, tint: f.group === 'write' ? 'produced' : f.group === 'service' || !f.needs.length ? 'ok' : 'read' };
      x += w + gap;
      return pill;
    });
  }

  function layout(w: number, h: number) {
    const wide = w > 1500;
    const tight = w < 1000;
    const pick = (big: number, mid: number, small: number) => (wide ? big : tight ? small : mid);
    const a = { x: 14, w: columnWidth(w) };
    const b = { x: a.x + a.w + pick(60, 28, 22), w: pick(112, 112, 95) };
    const c0 = b.x + b.w + pick(110, 54, 34);
    const cw = pick(300, 254, 236);
    const tw = pick(150, 122, 106);
    const d0 = c0 + cw + pick(70, 28, 18);
    const d1 = w - 14;
    const y0 = 38;
    const y1 = h - 36;
    const rows = list.reduce((s, z) => s + z.rows.length, 0);
    const pitch = Math.min(28, (y1 - y0 - 6 * (list.length - 1) - 8 * list.length) / Math.max(1, rows));
    const ph = Math.min(24, pitch - 3);
    const mid = (y0 + Math.min(y1, y0 + rows * pitch + 14 * list.length)) / 2;
    let y = y0;
    const boxes = list.map((z) => {
      const box = { zone: z.zone, y, h: z.rows.length * pitch + 8, tw: z.zone === 'internal' ? tw - (tight ? 25 : 20) : tw };
      const lines = z.rows.map((row, i) => {
        const ry = box.y + 4 + (i + 0.5) * pitch;
        const need = row.need;
        const right = need ? rights.get(row.key) : undefined;
        const shut = row.functions.length > 0 && row.functions.every((f) => f.state === 'shut');
        const state = right?.state ?? need?.state;
        const look = shut && state !== 'granted' ? 'shut' : state;
        const act = !!need && ACTS.includes(need.operation);
        return {
          ...row,
          y: ry,
          sy: mid + (ry - mid) * 0.16,
          state,
          look,
          act,
          note: state === 'partial' && right?.of ? `${right.have ?? 0}/${right.of}` : '',
          label: need ? (need.name && need.name !== '*' ? need.name : need.operation) : '',
          key: need ? readKey(need) : '',
          words: need ? onWords(need, t) : '',
          shut,
          pills: pills(row.functions, d0, d1, 33, 6),
        };
      });
      y += box.h + 6;
      return { ...box, lines };
    });
    return { a, b, c0, cw, d0, pitch, ph, mid, boxes, tight };
  }

  // The account is cut where its name breaks, on six lines at most.
  function accountLines(name: string, w: number): string[] {
    const lines: string[] = [];
    for (const bit of name.split(/(?<=[-._=, ])/)) {
      const last = lines.at(-1);
      if (last !== undefined && textWidth(last + bit, font) <= w) lines[lines.length - 1] = last + bit;
      else lines.push(bit);
    }
    return lines.slice(0, 6).map((l) => fitMiddle(l, w, font));
  }

  const tall = $derived(Math.max(580, 38 + columnHeight(named, rest, 186) + 26));
  const keyed = (e: KeyboardEvent, go: () => void) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      go();
    }
  };
</script>

{#snippet swatch(x: number, y: number, fill: string, edge: string, dashed: boolean)}
  <rect {x} y={y - 9} width="23" height="11" rx="3" {fill} stroke={edge} stroke-dasharray={dashed ? '4 3' : undefined} />
{/snippet}

<DrawBox label={t('krb.draw')} minH={tall}>
  {#snippet children(w, h)}
    {@const g = layout(w, h)}
    {@const account = accountLines(c.account ?? t('krb.account.unknown'), g.b.w - 10)}
    {@const granted = c.super_user ? 'super.user' : grantedWords(c, { t: t as Tr['t'], tn: tn as Tr['tn'] })}
    <!-- Words too wide for the box take a second line, clear of its edges. -->
    {@const under = textWidth(granted, font) <= g.b.w - 16 ? [granted] : accountLines(granted, g.b.w - 16)}
    {@const bh = 100 + (account.length + under.length - 1) * 17}
    {@const at = Math.max(0, named.findIndex((x) => x.id === c.id)) * 80 + 38 + 35}
    {@const gx = (g.a.x + g.a.w + g.b.x) / 2}
    <text class="m" x={g.a.x} y="24">{t('krb.head.clusters')}</text>
    <text class="m" x={g.b.x} y="24">{t('krb.head.account')}</text>
    <text class="m" x={g.c0} y="24">{t('krb.head.rights')}</text>
    <text class="m" x={g.d0} y="24">{t('krb.head.opens')}</text>
    <path class="to" d={`M${g.a.x + g.a.w} ${at}C${gx} ${at} ${gx} ${g.mid} ${g.b.x} ${g.mid}`} />

    <!-- What goes from the account to each right, and from each right to what it opens. -->
    {#each g.boxes as box (box.zone)}
      {#each box.lines as l (l.key)}
        {#if l.need}
          {@const x1 = g.b.x + g.b.w}
          {@const thick = Math.max(3, Math.min(7, g.pitch - 14))}
          {#if l.look === 'missing'}
            <path d={ribbon([{ x: x1, y: l.sy, w: thick }, { x: g.c0, y: l.y, w: thick }]).body} fill="url(#gd-stuck)" />
          {:else if l.look === 'unknown'}
            <path class="unknown" d={`M${x1} ${l.sy}C${(x1 + g.c0) / 2} ${l.sy} ${(x1 + g.c0) / 2} ${l.y} ${g.c0} ${l.y}`} />
          {:else if l.look === 'shut' && l.state !== 'granted'}
            <path class="unknown shut" d={`M${x1} ${l.sy}C${(x1 + g.c0) / 2} ${l.sy} ${(x1 + g.c0) / 2} ${l.y} ${g.c0} ${l.y}`} />
          {:else}
            <DrawFlow points={[{ x: x1, y: l.sy, w: thick }, { x: g.c0, y: l.y, w: thick }]} tint={l.state === 'partial' ? 'warn' : l.act ? 'produced' : 'read'} strong={l.state === 'partial' || selected === l.key} />
          {/if}
          {#if l.look === 'missing'}
            <rect x={g.c0 + g.cw - 6} y={l.y - 2.5} width={g.d0 - g.c0 - g.cw + 6} height="5" fill="url(#gd-stuck)" />
          {:else if l.look === 'unknown' || l.shut}
            <path class="unknown" class:shut={l.shut} d={`M${g.c0 + g.cw} ${l.y}H${g.d0}`} />
          {:else}
            <rect class="link" class:write={l.act} class:part={l.state === 'partial'} x={g.c0 + g.cw} y={l.y - 2.5} width={g.d0 - g.c0 - g.cw} height="5" />
          {/if}
        {:else}
          <path class="plain" d={`M${g.c0 + g.cw} ${l.y}H${g.d0}`} />
        {/if}
      {/each}
    {/each}

    <Clusters {named} {rest} current={c} x={g.a.x} y={38} w={g.a.w} onpick={oncluster} />

    <g use:tip={c.account ?? ''} data-testid="rights-account">
      <rect class="body" x={g.b.x} y={g.mid - bh / 2} width={g.b.w} height={bh} rx="12" />
      <DrawPicto name="person" x={g.b.x + g.b.w / 2 - 17} y={g.mid - bh / 2 + 14} size={34} />
      {#each account as line, i (i)}
        <text class={c.account ? 'b' : 'm'} x={g.b.x + g.b.w / 2} y={g.mid - bh / 2 + 68 + i * 17} text-anchor="middle">{line}</text>
      {/each}
      <text class="m" x={g.b.x + g.b.w / 2} y={g.mid + bh / 2 - 14 - (under.length - 1) * 17} text-anchor="middle">{#each under as line, i (i)}<tspan x={g.b.x + g.b.w / 2} dy={i ? 17 : 0}>{line.trim()}</tspan>{/each}</text>
    </g>

    {#each g.boxes as box (box.zone)}
      {@const first = box.y + 4 + g.pitch / 2}
      {@const title = tk(`krb.zone.${box.zone}`)}
      <rect class="zone" class:dashed={box.zone === 'none'} x={g.c0} y={box.y} width={g.cw} height={box.h} rx="10" />
      {#if !(g.tight && box.zone === 'internal')}
        <DrawPicto name={ICON[box.zone]} x={g.c0 + 9} y={first - 8.5} size={17} />
      {/if}
      {@const tx = g.c0 + (g.tight && box.zone === 'internal' ? 12 : 32)}
      {#if box.zone === 'groups' && box.lines.length > 1 && textWidth(title, font) > box.tw - 34}
        {#each title.split(' ') as word, i (i)}
          <text class="b" x={tx} y={first + 4.5 + i * 16}>{word}</text>
        {/each}
      {:else}
        <text class="b" x={tx} y={first + 4.5}>{box.zone === 'none' ? title : fitMiddle(title, box.tw - (g.tight && box.zone === 'internal' ? 14 : 34), font)}</text>
      {/if}

      {#each box.lines as l (l.key)}
        {#if l.need}
          {@const x0 = g.c0 + box.tw}
          {@const rw = g.cw - box.tw - 6}
          <g
            class="pick right {l.look}"
            class:acting={l.act}
            class:sel={selected === l.key}
            class:dim={!matches(l.label, l.words, ...l.functions.map((f) => tk(`kr.fn.${f.id}`)))}
            role="button"
            tabindex="0"
            aria-pressed={selected === l.key}
            aria-label={`${l.words} : ${tk(`kr.need.${l.state ?? 'unknown'}`)}`}
            data-testid={`rights-right-${l.key}`}
            data-state={l.state}
            use:tip={l.words}
            onclick={() => onread(l.key)}
            onkeydown={(e) => keyed(e, () => onread(l.key))}
          >
            <rect x={x0} y={l.y - g.ph / 2} width={rw} height={g.ph} rx="5" fill={l.look === 'missing' || l.look === 'unknown' ? undefined : `url(#gt-${l.look === 'partial' ? 'warn' : l.look === 'shut' && l.state !== 'granted' ? 'plain' : l.act ? 'produced' : 'read'}-chip)`} />
            <text class="b" class:bad={l.look === 'missing'} x={x0 + 8} y={l.y + 4.5}>{fitMiddle(l.label, rw - 9 - l.note.length * 7.5, font)}</text>
            {#if l.note}<text class="b warn" x={x0 + rw - 7} y={l.y + 4.5} font-size="12" text-anchor="end">{l.note}</text>{/if}
          </g>
        {/if}
        {#each l.pills as p (p.f.id)}
          {@const s = p.f.state}
          {@const y = l.y}
          <g
            class="pick fn {s} {p.tint}"
            class:sel={selected === p.f.id}
            class:dim={!matches(p.words, tk(`kr.fn.${p.f.id}`), l.label, l.words)}
            role="button"
            tabindex="0"
            aria-pressed={selected === p.f.id}
            aria-label={bubbleOf(p.f)}
            data-testid={`rights-fn-${p.f.id}`}
            data-state={s}
            use:tip={bubbleOf(p.f)}
            onclick={() => onread(p.f.id)}
            onkeydown={(e) => keyed(e, () => onread(p.f.id))}
          >
            <rect x={p.x} y={y - g.ph / 2} width={p.w} height={g.ph} rx="5" fill={s === 'closed' || s === 'unknown' || s === 'off' ? undefined : `url(#gt-${s === 'degraded' ? 'warn' : s === 'shut' ? 'plain' : p.tint}-chip)`} />
            {#if s === 'closed'}
              <path class="cross" d={`M${p.x + 9} ${y - 4}l8 8m0 -8l-8 8`} />
            {:else if s === 'shut'}
              <DrawPicto name="lock" x={p.x + 6} y={y - 7} size={14} />
            {:else if s === 'complete'}
              <path class="tick" d={`M${p.x + 8} ${y + 0.5}l3.3 3.5l6 -7`} />
            {:else if s === 'degraded'}
              <path class="dash" d={`M${p.x + 8} ${y}h9`} />
            {:else}
              <text class="m" x={p.x + 13} y={y + 4.5} text-anchor="middle">{s === 'off' ? '–' : '?'}</text>
            {/if}
            <text class={s === 'closed' ? 'b bad' : s === 'off' ? 'm' : 'b'} x={p.x + 23} y={y + 4.5}>{p.words}</text>
          </g>
        {/each}
      {/each}
    {/each}

    {@const keys = [
      { fill: 'url(#gt-read-chip)', edge: 'var(--series-2)', words: t('krb.key.read'), show: true },
      { fill: 'url(#gt-produced-chip)', edge: 'var(--series-1)', words: t('krb.key.act'), show: true },
      { fill: 'url(#gt-warn-chip)', edge: 'var(--warn)', words: t('krb.key.partial'), show: has('degraded') },
      { fill: 'url(#gd-stuck)', edge: 'var(--bad)', words: t('krb.key.missing'), show: has('closed') },
      { fill: 'url(#gt-plain-chip)', edge: 'var(--mute)', words: t('krb.key.shut'), show: has('shut') },
      { fill: 'var(--surface)', edge: 'var(--mute)', words: t('krb.key.unknown'), show: has('unknown'), dashed: true },
    ].filter((k) => k.show)}
    {#each keys as k, i (k.words)}
      {@const x = keys.slice(0, i).reduce((s, o) => s + textWidth(o.words, `13px ${family}`) + 55, 14)}
      {@render swatch(x, h - 11, k.fill, k.edge, !!k.dashed)}
      <text class="m" x={x + 30} y={h - 11}>{k.words}</text>
    {/each}
  {/snippet}
</DrawBox>

<style>
  .to {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.8;
  }
  path.unknown {
    fill: none;
    stroke: var(--mute);
    stroke-width: 1.3;
    stroke-dasharray: 4 4;
  }
  path.unknown.shut {
    stroke-dasharray: none;
  }
  .plain {
    stroke: var(--border-strong);
    stroke-width: 1.3;
  }
  .link {
    fill: var(--series-2);
    opacity: 0.45;
  }
  /* Not `.act`: the button of that name sets a height, which a rect obeys. */
  .link.write {
    fill: var(--series-1);
  }
  .link.part {
    fill: var(--warn);
  }
  .body {
    fill: url(#gd-body);
    stroke: var(--border-strong);
  }
  .zone {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .dashed {
    stroke-dasharray: 6 5;
  }
  .pick {
    cursor: pointer;
  }
  .dim {
    opacity: 0.25;
  }
  .right rect {
    stroke: var(--series-2);
    stroke-width: 1.1;
  }
  .right.acting rect {
    stroke: var(--series-1);
  }
  .right.shut rect {
    stroke: var(--border-strong);
  }
  .right.partial rect {
    stroke: var(--warn);
  }
  .right.missing rect {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .right.unknown rect {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-dasharray: 4 3;
  }
  .fn rect {
    stroke: var(--series-2);
  }
  .fn.produced rect {
    stroke: var(--series-1);
  }
  .fn.ok rect {
    stroke: var(--ok);
  }
  .fn.degraded rect {
    stroke: var(--warn);
  }
  .fn.closed rect {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .fn.unknown rect,
  .fn.off rect {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .fn.unknown rect {
    stroke-dasharray: 4 3;
  }
  .fn.shut rect {
    stroke: var(--border-strong);
  }
  .fn.complete rect {
    opacity: 0.8;
  }
  .pick.sel rect {
    stroke: var(--accent);
    stroke-width: 2.2;
  }
  .cross,
  .tick,
  .dash {
    fill: none;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .cross {
    stroke: var(--bad);
    stroke-width: 1.9;
  }
  .tick {
    stroke: var(--ok-ink);
    stroke-width: 1.8;
  }
  .dash {
    stroke: var(--warn-ink);
    stroke-width: 2;
  }
</style>
