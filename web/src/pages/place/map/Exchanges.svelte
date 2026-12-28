<script lang="ts">
  // Who exchanges with whom: the families that write, the racks of the leaders, the consumer groups that read and the copies that go
  // from rack to rack, on one scale.
  import { untrack } from 'svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import { api } from '../../../lib/api';
  import type { Exchanges, ExchangeUnit } from '../../../lib/api/home';
  import { fitMiddle } from '../../../lib/fitText';
  import { bytes, locale, shortCount, pct } from '../../../lib/format';
  import { rackTint } from '../../../lib/groupDraw';
  import { count } from '../../../lib/groupSay';
  import { t, tnk } from '../../../lib/i18n';
  import { again } from '../../../lib/again.svelte';
  import { menuOuvert } from '../../../lib/menu';
  import { Poll } from '../../../lib/poll.svelte';
  import { router } from '../../../lib/router.svelte';
  import { escapes } from '../../../lib/zoomOn';
  import { tip } from '../../../lib/tip';
  import type { Facts } from '../board/facts';
  import { exchangeUndo, exchangeZoom, measuredRate, messagesOf, layout, onlyOf, pickedOf, touches, type Line, type Row } from './exchanges';

  interface Props { cluster: string; at: number | undefined; unit: ExchangeUnit; facts: Facts; width: number; height: number; onchoose: (kind: 'broker' | 'machine' | 'rack', name: string) => void }
  let { cluster, at, unit, facts, width, height, onchoose }: Props = $props();

  // The address narrows the exchanges to a family, a topic or a consumer group; `lu` holds what is chosen.
  const only = $derived(onlyOf(router.query));
  // The same narrowing from one address to the next is one reading: a click that only chooses reads nothing again.
  const onlyKey = $derived(JSON.stringify(only));
  const lu = $derived(router.query.get('lu'));
  // A line is a family, or a topic once the drawing is narrowed to a family or a topic.
  const lineKind = $derived(only.family || only.topic ? 'topic' : 'family');
  const z = again({ narrow: exchangeZoom, widen: exchangeUndo });
  const isOn = (kind: string, name: string) => lu === `${kind}:${name}`;
  const zoomOf = (kind: string, name: string, label: string, x: number, y: number, open = false) => {
    if (!isOn(kind, name)) return undefined;
    const next = open ? { name: label, open: true } : z.next(`${kind}:${name}`, label);
    return next && { x, y, name: next.name, open: next.open };
  };
  const unnarrow = () => {
    const to = exchangeUndo(router.query);
    if (to !== null) router.go(to ? `${router.path}?${to}` : router.path);
  };
  const onkeydown = (e: KeyboardEvent) => {
    if (!escapes(e) || menuOuvert()) return;
    if (pickedOf(lu)) router.set({ lu: null });
    else if (!lu && narrow) unnarrow();
    else return;
    // One Escape takes one thing back: the map around leaves this one.
    e.preventDefault();
  };
  const narrow = $derived(only.family ?? only.topic ?? only.group);

  const poll = new Poll();
  let data = $state.raw<Exchanges | null>(null);
  // A line with nothing weighed in bytes often has its messages counted: they are said in place of the bytes.
  let counted = $state.raw(new Map<string, number>());
  $effect(() => {
    const [c, d, u] = [cluster, at, unit];
    void onlyKey;
    return untrack(() => {
      const o = only;
      data = null;
      poll.reset();
      poll.start(async (signal) => {
        const got = await api.exchanges(c, u, d, signal, o);
        const unweighed = u === 'bytes' && [...got.families, ...got.groups].some((l) => measuredRate(l.rate, l.unmeasured) === undefined);
        const msgs = unweighed ? await api.exchanges(c, 'msgs', d, signal, o).catch(() => null) : null;
        if (signal.aborted) return;
        counted = messagesOf(msgs);
        data = got;
      }, d === undefined);
      return () => poll.stop();
    });
  });

  // In a crowd a rack shows its machines, not each of its brokers.
  const crowd = $derived(facts.brokers.length > 14);
  const rows = $derived.by(() => {
    const out = new Map<string, (Row & { broker?: number; hot: boolean; lost: boolean })[]>();
    if (!data) return out;
    const rates = new Map(data.racks.flatMap((r) => r.brokers.map((b) => [b.id, measuredRate(b.rate, b.unmeasured)])));
    const lacks = new Map(data.racks.flatMap((r) => r.brokers.map((b) => [b.id, b.unmeasured ?? 0])));
    const absent = new Set(data.racks.flatMap((r) => r.brokers.flatMap((b) => (r.absent || b.absent ? [b.id] : []))));
    const fact = new Map(facts.brokers.map((b) => [b.id, b]));
    for (const rack of data.racks) {
      const l = rack.brokers.map((b) => ({ id: b.id, f: fact.get(b.id) }));
      const hot = (id: number) => !!fact.get(id)?.cells.bytes_in?.uneven;
      if (crowd) {
        const by = new Map<string, typeof l>();
        for (const x of l) {
          const m = x.f?.machine ?? String(x.id);
          by.set(m, [...(by.get(m) ?? []), x]);
        }
        out.set(rack.name, [...by].map(([machine, own]) => {
          const got = own.flatMap((b) => rates.get(b.id) ?? []);
          return { id: machine, label: machine, rate: got.length ? got.reduce((a, v) => a + v, 0) : undefined, unmeasured: own.reduce((a, b) => a + (lacks.get(b.id) ?? 0), 0) + (got.length ? own.length - got.length : 0), hot: own.some((b) => hot(b.id)), lost: own.every((b) => absent.has(b.id) || b.f?.lost) };
        }));
      } else out.set(rack.name, l.map((b) => ({ id: String(b.id), broker: b.id, label: t('pb.tile.name', { id: b.id }), rate: rates.get(b.id), unmeasured: lacks.get(b.id), hot: hot(b.id), lost: absent.has(b.id) || !!b.f?.lost })));
    }
    return out;
  });

  const drawing = $derived(data && layout(data, rows, width, height - 4));
  const rowOf = $derived(new Map([...rows.values()].flat().map((r) => [r.id, r])));
  const rackOf = (kind: string, name: string) => (kind === 'broker' ? facts.brokers.find((b) => String(b.id) === name)?.rack : kind === 'machine' ? facts.machines.find((m) => m.name === name)?.rack : undefined);
  const lines = $derived({ families: drawing?.families.map((f) => f.id) ?? [], groups: drawing?.groups.map((g) => g.id) ?? [] });
  const hit = (r: { kind: 'produced' | 'read' | 'copy'; from: string; to: string }) => touches(r, lu, rackOf, lines);
  const focusing = $derived(!!drawing && drawing.ribbons.some((r) => hit(r) === true));
  const leaderless = $derived(data?.total.leaderless);
  const names = $derived(data?.racks.map((r) => r.name) ?? []);
  const most = $derived(Math.max(0, ...[...rows.values()].flat().map((r) => r.rate ?? 0)));

  const num = (v: number) => (v >= 1e5 ? shortCount(v) : v < 10 ? v.toLocaleString(locale(), { maximumFractionDigits: 1 }) : count(v));
  const val = (v: number | undefined) => (v === undefined ? '–' : unit === 'msgs' ? num(v) : bytes(v));
  const inMessages = (l: Line, kind: 'family' | 'group') => (l.rate === undefined && !l.others ? counted.get(`${kind}:${l.name}`) : undefined);
  const amount = (l: Line, kind: 'family' | 'group') => {
    const m = inMessages(l, kind);
    return m !== undefined ? t('pb.msgRate', { v: num(m) }) : l.rate === undefined && kind === 'group' && l.unmeasured && !l.others ? t('pb.notMeasured') : val(l.rate);
  };
  const speed = (v: number) => (unit === 'msgs' ? t('pb.msgRate', { v: num(v) }) : t('pb.rate', { v: bytes(v) }));
  const rackName = (name: string) => (!name ? t('pb.x.noRack') : name.startsWith('rack') ? name : t('pb.rack', { name }));
  const lacking = (n: number) => (n ? tnk('pb.x.unmeasured', n, { n: count(n) }) : '');
  const cut = (s: string, w: number, weight = '600 ') => fitMiddle(s, w, `${weight}13px sans-serif`);
  const nameOf = (l: Line, key: 'pb.x.otherTopics' | 'pb.x.otherGroups') => (l.others ? tnk(key, l.count, { n: count(l.count) }) : l.name);
  const groupSays = (l: Line) => (l.state === 'stopped' && !l.rate ? t('pb.x.stopped') : l.state === 'late' ? t('pb.x.late', { v: amount(l, 'group') }) : amount(l, 'group'));
  const bubbleOf = (name: string, l: Line, kind: 'family' | 'group') => {
    const m = inMessages(l, kind);
    return [name, l.rate !== undefined ? speed(l.rate) : m !== undefined ? t('pb.msgRate', { v: num(m) }) : t('pb.notMeasured'), lacking(l.unmeasured)].filter(Boolean).join(' · ');
  };

  // How many replicas a link carries, and how many of them are late: nothing is said when none is counted.
  const copiesSay = (n: number, late: number) => (n ? [tnk('pb.x.replicas', n, { n: count(n) }), late ? t('pb.x.replicasLate', { n: count(late) }) : ''].filter(Boolean).join(', ') : '');
  const ribbonSays = (r: { kind: 'produced' | 'read' | 'copy'; from: string; to: string; rate?: number; crosses: boolean; copies: number; late: number }) => {
    const line = (l: Line[], id: string, key: 'pb.x.otherTopics' | 'pb.x.otherGroups') => nameOf(l.find((x) => x.id === id)!, key);
    if (r.kind === 'produced') return `${line(drawing!.families, r.from, 'pb.x.otherTopics')} → ${rackName(r.to)} : ${speed(r.rate!)}`;
    if (r.kind === 'read') return `${rackName(r.from)} → ${line(drawing!.groups, r.to, 'pb.x.otherGroups')} : ${speed(r.rate!)}`;
    const head = `${t(r.crosses ? 'pb.x.copyAcross' : 'pb.x.copyWithin')} · ${rackName(r.from)} → ${rackName(r.to)}`;
    if (r.rate === undefined) return [head, [copiesSay(r.copies, r.late), t('pb.x.rateNotMeasured')].filter(Boolean).join(', ')].join(' · ');
    return [`${head} : ≈ ${speed(r.rate)}`, copiesSay(r.copies, r.late)].filter(Boolean).join(' · ');
  };

  const groupCount = $derived(data?.groups.reduce((x, g) => x + g.groups, 0) ?? 0);
  const legend = $derived.by(() => {
    if (!drawing) return [];
    const items: { paint: string; text: string; pale?: boolean }[] = [
      { paint: 'url(#gt-produced-flow)', text: t('pb.x.produced') },
      { paint: 'url(#gt-read-flow)', text: t('pb.x.read') },
      ...(names.length > 1 ? [{ paint: 'url(#gd-plain)', text: t('pb.x.copyAcross') }] : []),
      ...(drawing.ribbons.some((r) => r.kind === 'copy' && !r.crosses) ? [{ paint: 'url(#gd-plain)', text: t('pb.x.copyWithin'), pale: true }] : []),
      { paint: '', text: data!.traffic === 'not_kept' ? t('pb.x.notKept') : t(unit === 'msgs' ? 'pb.x.thickMsgs' : 'pb.x.thickBytes') },
    ];
    let x = 14;
    return items.map((it) => {
      const from = x;
      x += (it.paint ? 30 : 0) + it.text.length * 7 + 26;
      return { ...it, x: from };
    });
  });
</script>

<svelte:window {onkeydown} />

{#if poll.status === 'notfound' && narrow}
  <Empty testid="board-exchanges-gone" phrase={t('pb.x.gone', { name: narrow })} action={{ texte: t('pb.x.all'), testid: 'board-exchanges-all', onclick: unnarrow }} />
{:else if !drawing}
  <p class="muted wait" data-testid="board-exchanges-wait">{poll.message || t('pb.x.reading')}</p>
{:else}
  <DrawDefs />
  {@const { cols } = drawing}
  {@const produced = measuredRate(data!.total.in, data!.total.in_unmeasured)}
  <svg width={drawing.width} height={drawing.height} viewBox="0 0 {drawing.width} {drawing.height}" data-testid="board-exchanges">
    <text class="m" x={cols.p[0]} y="22" use:tip={produced === undefined && !data!.total.in_unmeasured ? t('pb.notMeasured') : lacking(data!.total.in_unmeasured ?? 0)}>{t('pb.x.producedHead', { v: produced === undefined ? '—' : data!.total.in_unmeasured ? t('pb.atLeast', { v: speed(produced) }) : speed(produced) })}</text>
    <text class="m" x={cols.r[0]} y="22">{t('pb.x.leadersHead')}{leaderless ? `, ${tnk('pb.x.leaderless', leaderless, { n: count(leaderless) })}` : ''}</text>
    <text class="m" x={cols.g[0]} y="22" use:tip={data!.total.read_deduced ? t('pb.x.readDeduced') : undefined}>{tnk('pb.x.groupsHead', groupCount, { n: count(groupCount) })}</text>
    <text class="m" x={cols.g[0]} y={drawing.copiesTop - 11}>{t('pb.x.copiesHead')}</text>

    {#each drawing.ribbons as r (`${r.kind}|${r.from}|${r.to}`)}
      <DrawFlow points={r.points} tint={r.kind === 'copy' ? (r.late ? 'warn' : 'plain') : r.kind} strong={(r.kind !== 'copy' || r.crosses) && (!focusing || hit(r) === true)} on={focusing && hit(r) === true} dashed={r.rate === undefined} bubble={ribbonSays(r)} />
    {/each}

    {#each drawing.families as f (f.id)}
      {@const name = nameOf(f, 'pb.x.otherTopics')}
      {#snippet body()}
        <g data-testid="board-exchange-family" use:tip={bubbleOf(name, f, 'family')}>
          <rect class="box" class:on={isOn(lineKind, f.name)} x={f.x} y={f.y} width={f.w} height={f.h} rx="9" />
          <DrawPicto name={f.others ? 'folder' : 'messages'} x={f.x + 8} y={f.y + f.h / 2 - 7.5} size={15} />
          <text class="b" x={f.x + 30} y={f.y + f.h / 2 + 4.5}>{cut(name, f.w - 44 - Math.max(48, amount(f, 'family').length * 7))}</text>
          <text class="m" x={f.x + f.w - 9} y={f.y + f.h / 2 + 4.5} text-anchor="end">{amount(f, 'family')}</text>
        </g>
      {/snippet}
      {#if f.others}{@render body()}{:else}
        <DrawPick label={name} pressed={isOn(lineKind, f.name)} onpick={() => z.pick(`${lineKind}:${f.name}`)} zoom={zoomOf(lineKind, f.name, f.name, f.x + f.w, f.y)}>{@render body()}</DrawPick>
      {/if}
    {/each}

    {#each drawing.groups as g (g.id)}
      {@const name = nameOf(g, 'pb.x.otherGroups')}
      {@const late = g.state === 'late'}
      {@const says = groupSays(g)}
      {#snippet body()}
        <g data-testid="board-exchange-group" use:tip={bubbleOf(name, g, 'group')}>
          <rect class="box" class:late class:on={isOn('group', g.name)} x={g.x} y={g.y} width={g.w} height={g.h} rx="9" />
          <DrawPicto name="people" x={g.x + 9} y={g.y + g.h / 2 - 7.5} size={15} />
          <text class="b" x={g.x + 32} y={g.y + g.h / 2 + 4.5}>{cut(name, g.w - 46 - says.length * 7)}</text>
          <text class={late ? 'bad' : 'm'} x={g.x + g.w - 10} y={g.y + g.h / 2 + 4.5} text-anchor="end">{says}</text>
        </g>
      {/snippet}
      {#if g.others}{@render body()}{:else}
        <DrawPick label={name} pressed={isOn('group', g.name)} onpick={() => z.pick(`group:${g.name}`)} zoom={zoomOf('group', g.name, g.name, g.x + g.w, g.y)}>{@render body()}</DrawPick>
      {/if}
    {/each}

    {#each drawing.copies as c (c.rack)}
      {#snippet body()}
      <g data-testid="board-exchange-copy" use:tip={[c.rate === undefined ? t('pb.notMeasured') : t('pb.x.copyFrom', { v: speed(c.crossing!) }), copiesSay(c.copies, c.late)].filter(Boolean).join(' · ')}>
        <rect class="paper" class:on={isOn('rack', c.rack)} x={c.x} y={c.y} width={c.w} height={c.h} rx="7" />
        <Zone x={c.x} y={c.y} w={c.w} h={c.h} tint={rackTint(c.rack, names)} edge="right" />
        <DrawPicto name="rack" x={c.x + 9} y={c.y + c.h / 2 - 7.5} size={15} />
        <text class="b" x={c.x + 32} y={c.y + c.h / 2 + 4.5}>{cut(c.rack || t('pb.x.noRack'), c.w - 120 - (c.late ? 96 : 0))}</text>
        {#if c.late}<text class="warn" data-testid="board-exchange-late" x={c.x + 44 + Math.min(cut(c.rack || t('pb.x.noRack'), c.w - 216).length * 7.4, c.w - 216)} y={c.y + c.h / 2 + 4.5}>{t('pb.x.replicasLate', { n: count(c.late) })}</text>{/if}
        <text class="m" x={c.x + c.w - 14} y={c.y + c.h / 2 + 4.5} text-anchor="end">{c.rate === undefined ? '–' : `${c.partial ? '≥ ' : '≈ '}${val(c.rate)}`}</text>
      </g>
      {/snippet}
      {#if c.rack}
        <DrawPick label={c.rack} pressed={isOn('rack', c.rack)} onpick={() => onchoose('rack', c.rack)} zoom={zoomOf('rack', c.rack, c.rack, c.x + c.w, c.y, true)}>{@render body()}</DrawPick>
      {:else}{@render body()}{/if}
    {/each}

    {#each drawing.racks as r (r.name)}
      <g data-testid={`board-exchange-rack-${r.name}`}>
        <rect class="paper" class:on={isOn('rack', r.name)} x={r.x} y={r.y} width={r.w} height={r.h} rx="10" />
        <Zone x={r.x} y={r.y} w={r.w} h={r.h} tint={rackTint(r.name, names)} icon="rack" title={rackName(r.name)} right={r.share === undefined ? undefined : t('pb.x.share', { p: pct(r.share * 100) })} />
        <!-- The brokers without a rack are no thing to choose. -->
        {#if r.name}<DrawPick label={rackName(r.name)} pressed={isOn('rack', r.name)} onpick={() => onchoose('rack', r.name)} zoom={zoomOf('rack', r.name, rackName(r.name), r.x + r.w, r.y, true)}>
          <rect class="hit" x={r.x} y={r.y} width={r.w} height="26" />
        </DrawPick>{/if}
        {#each r.rows as cell (cell.id)}
          {@const row = rowOf.get(cell.id)!}
          {@const short = cell.w < 150}
          {@const label = short ? cell.w - 66 : row.broker === undefined ? Math.min(150, cell.w - 74) : 80}
          {@const bar = cell.w - label - 76}
          {@const y = cell.y + cell.h / 2}
          {@const own = row.broker !== undefined ? `broker:${row.broker}` : `machine:${row.id}`}
          <DrawPick label={row.label} pressed={lu === own} onpick={() => onchoose(row.broker !== undefined ? 'broker' : 'machine', row.broker !== undefined ? String(row.broker) : row.id)} zoom={lu === own ? { x: cell.x + cell.w, y: cell.y, name: row.label, open: true } : undefined}>
          <g class:on={lu === own} use:tip={[row.label, row.lost ? t('pb.tile.lost') : row.rate === undefined ? t('pb.notMeasured') : speed(row.rate), lacking(row.unmeasured ?? 0)].filter(Boolean).join(' · ')}>
            <rect class="hit" x={cell.x} y={cell.y} width={cell.w} height={cell.h} />
            <text class:b={row.hot} x={cell.x} y={y + 4.5}>{cut(row.label, label - 4, '')}</text>
            {#if bar >= 26}
              <rect class="track" x={cell.x + label} y={y - 5} width={bar} height="10" rx="3" />
              {#if row.rate}<rect class="fill" x={cell.x + label} y={y - 5} width={Math.max(2, (bar * row.rate) / most)} height="10" rx="3" />{/if}
            {/if}
            <text class={row.lost ? 'bad' : row.hot ? 'b warn' : 'm'} x={cell.x + cell.w - 8} y={y + 4.5} text-anchor="end">{row.lost ? t('pb.tile.lost') : row.unmeasured && row.rate !== undefined ? `≥ ${val(row.rate)}` : val(row.rate)}</text>
          </g>
          </DrawPick>
        {/each}
      </g>
    {/each}

    {#each legend as l (l.text)}
      {#if l.paint}<rect x={l.x} y={drawing.height - 17} width="24" height="10" rx="2" fill={l.paint} opacity={l.pale ? 0.4 : 0.9} />{/if}
      <text class="m" x={l.x + (l.paint ? 30 : 0)} y={drawing.height - 8}>{l.text}</text>
    {/each}
  </svg>
{/if}

<style>
  .wait {
    padding: var(--s4);
  }
  /* The size the names are measured at; the rack titles, written by `Zone`, take the colours too. */
  svg {
    display: block;
    fill: var(--text);
    font-size: var(--t2);
  }
  text {
    fill: var(--text);
  }
  .m,
  svg :global(.m) {
    fill: var(--muted);
  }
  .b,
  svg :global(.b) {
    font-weight: 600;
  }
  .bad {
    fill: var(--bad-ink);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.late {
    fill: url(#gd-unread);
    fill-opacity: 0.45;
    stroke: var(--bad);
  }
  .paper {
    fill: var(--surface);
  }
  .hit {
    fill: transparent;
  }
  .paper.on,
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .track {
    fill: color-mix(in srgb, var(--muted) 12%, var(--surface));
  }
  .fill {
    fill: url(#gd-produced);
    stroke: var(--series-1);
    stroke-width: 0.8;
  }
</style>
