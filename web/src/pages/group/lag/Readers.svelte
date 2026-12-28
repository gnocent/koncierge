<script lang="ts">
  // The right half of the drawing: the members that read, the values of the axis, the ribbons that reach them and, without a member, the
  // box that says so. A machine, a member and a topic are chosen; a broker is a link to its page; a rack and a subnet only have their bubble.
  import { zoomable } from '../zoom.svelte';
  import DrawObject from '../../../components/group/draw/DrawObject.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import type { GroupDetail } from '../../../lib/api/groups';
  import { subnetOf } from '../../../lib/groupAxes';
  import type { Chosen } from '../../../lib/groupChoice';
  import type { AxisCode, AxisKey } from '../../../lib/groupLagChain';
  import { shareOfLag, type GroupModel, type Row } from '../../../lib/groupModel';
  import { list, part, per, when, DASH } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { prefs } from '../../../lib/prefs.svelte';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Fault from './Fault.svelte';
  import type { LagFrame, ValueBox } from './frame';

  const zoomAt = zoomable();
  let {
    f,
    model,
    group,
    picked,
    href,
    onpick,
  }: {
    f: LagFrame;
    model: GroupModel;
    group: GroupDetail;
    picked: Chosen | null;
    /** The page of a broker. */
    href: (id: number) => string;
    onpick: (c: Chosen) => void;
  } = $props();

  const x = $derived(f.x);
  const client = $derived(f.side === 'client');
  const none = $derived(!model.members.length);
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label || t('gd.undeclared')])));
  const nameOfMember = (id: string | null) => (id === null ? t('glag.nobody') : (labels.get(id) ?? id));

  const OF: Record<AxisCode, (r: Row) => AxisKey> = {
    host: (r) => r.host,
    member: (r) => r.member,
    client_rack: (r) => r.hostRack,
    broker: (r) => r.leader,
    broker_rack: (r) => r.rack,
    subnet: (r) => subnetOf(r.host ?? undefined) || null,
    topic: (r) => r.topic,
  };

  function label(axis: AxisCode, key: AxisKey): string {
    if (axis === 'member') return nameOfMember(key as string | null);
    if (axis === 'broker') return key === null ? t('glag.noLeader') : t('glag.broker', { id: key });
    if (axis === 'broker_rack') return key === null ? t('glag.noRack') : t('glag.rack', { rack: key });
    if (axis === 'client_rack') return key === null ? t('glag.noRack') : String(key);
    return key === null || key === '' ? DASH : String(key);
  }
  const icon = (axis: AxisCode): Picto => (axis === 'broker' || axis === 'broker_rack' ? 'broker' : axis === 'member' ? 'people' : axis === 'topic' ? 'messages' : 'host');

  /** What the late partitions share on the other axes, in words. */
  const shared = $derived.by(() => {
    const late = model.rows.filter((r) => r.late);
    if (late.length < 2) return '';
    const said = (Object.keys(OF) as AxisCode[]).flatMap((code) => {
      if (code === f.axis || (code === 'topic' && model.topics.length === 1) || (model.manual && code === 'member')) return [];
      const keys = new Set(late.map(OF[code]));
      const [k] = keys;
      if (keys.size !== 1 || k === null || k === '') return [];
      const v = code === 'member' ? nameOfMember(k as string) : String(k);
      return [t(`glag.same.${code}` as Key, { v })];
    });
    return said.length ? t('glag.value.shared', { list: list(said) }) : '';
  });
  const sentence = $derived(group.axes?.sentence ? group.axes.sentence[prefs.lang] : '');

  function value(v: ValueBox) {
    const name = label(f.axis, v.key);
    const rack = v.racks.length > 1 ? tn('glag.nRacks', v.racks.length) : v.racks.length ? t('glag.rack', { rack: v.racks[0] }) : t('glag.noRack');
    const share = part(shareOfLag(v, model.total), 1);
    const load = part(v.produced, model.total.produced);
    const late = v.late > 0;
    const racks = v.racks.length > 1 ? t('glag.racks', { list: list(v.racks) }) : rack;
    const said = [name, racks, ...(late ? [t('glag.value.late', { p: share })] : []), t('glag.value.load', { p: load }), ...(late ? [sentence, shared] : [])].filter(Boolean).join('\n');
    const choice: Chosen | null =
      v.key === null || v.key === '' ? null : f.axis === 'host' || f.axis === 'member' || f.axis === 'topic' ? { kind: f.axis, key: String(v.key) } : null;
    const link = f.axis === 'broker' && typeof v.key === 'number' && v.key >= 0 ? href(v.key) : null;
    return { name, rack, racks, share, load, late, said, choice, link, on: !!choice && picked?.kind === choice.kind && picked.key === choice.key };
  }
</script>

<!-- the heads -->
{#if client}
  {#if !none}<text class="m" x={x.m0} y="24">{t('glag.head.readers')}</text>{/if}
  <text class="b" x={x.h0} y="24">{t(`group.axes.${f.axis}`)}</text>
{:else}
  <text class="b" x={x.h0} y="24">{t('glag.head.axisServes', { axis: t(`group.axes.${f.axis}`) })}</text>
{/if}

{#if f.empty}
  {@const e = f.empty}
  {@const cx = (e.x0 + e.x1) / 2}
  {@const c = (e.y0 + e.y1) / 2}
  {@const last = model.rows.map((r) => r.lastAdvance).filter((a): a is number => a !== null)}
  <rect class="nobody" x={e.x0} y={e.y0} width={e.x1 - e.x0} height={e.y1 - e.y0} rx="10" />
  <Pic name="people" x={cx - 17} y={c - 52} size={34} />
  <text class="b bad" x={cx} y={c + 6} font-size="15" text-anchor="middle">{t('glag.empty.title')}</text>
  <text class="m" x={cx} y={c + 26} text-anchor="middle">{t('glag.empty.last')}</text>
  <text class="b" x={cx} y={c + 45} text-anchor="middle">{last.length ? when(Math.max(...last), model.now) : DASH}</text>
{/if}

{#each f.members as m (`${m.member} ${m.rows[0].key}`)}
  {@const name = nameOfMember(m.member)}
  {@const w = (x.m1 ?? 0) - (x.m0 ?? 0)}
  {@const on = picked?.kind === 'member' && picked.key === m.member}
  <DrawPick label={name} pressed={on} zoom={m.member === null ? undefined : zoomAt({ kind: 'member', key: m.member }, x.m1! - 2, m.y + 2)} onpick={() => m.member !== null && onpick({ kind: 'member', key: m.member })} data-testid="group-lag-member" data-anchor="lecteurs">
    <g use:tip={[name, m.host ?? '', tn('glag.partitions', m.rows.length)].filter(Boolean).join('\n')}>
      {#if m.late}
        <DrawObject x={x.m0!} y={m.y} {w} h={m.h} icon="people" title={name} level={m.guilty ? 'bad' : undefined} {on} />
      {:else}
        <rect class="box" class:on x={x.m0} y={m.y} width={w} height={m.h} rx="9" />
        <Pic name="people" x={x.m0! + 10} y={m.y + m.h / 2 - 8} size={16} />
        <text class="b" x={x.m0! + 35} y={m.y + m.h / 2 + 5} font-size={f.named ? 13 : 15}>{fitMiddle(name, w - 43, `600 ${f.named ? 13 : 15}px sans-serif`)}</text>
      {/if}
    </g>
  </DrawPick>
{/each}

{#snippet body(v: ValueBox, info: ReturnType<typeof value>)}
  {@const w = x.h1 - x.h0}
  {@const c = v.y + v.h / 2}
  {#if v.kind === 'fault'}
    <Fault x={x.h0} y={v.y} {w} h={v.h} icon={icon(f.axis)} label={info.name} racks={info.racks} share={info.share} load={info.load} read={v.read} produced={v.produced} red={v.red} on={info.on} />
  {:else if v.kind === 'card'}
    <DrawObject
      x={x.h0}
      y={v.y}
      {w}
      h={v.h}
      icon={icon(f.axis)}
      title={info.name}
      sub={info.late ? info.rack : `${info.rack} · ${t('glag.value.load', { p: info.load })}`}
      right={info.late ? t('glag.value.late', { p: info.share }) : undefined}
      rightSub={info.late ? t('glag.value.load', { p: info.load }) : undefined}
      level={v.red ? 'bad' : undefined}
      on={info.on}
    />
  {:else}
    {@const right = info.late ? t('glag.value.late', { p: info.share }) : `${v.racks.length > 1 ? info.rack : (v.racks[0] ?? DASH)} · ${info.load}`}
    <rect class="box" class:bad={v.red} class:on={info.on} x={x.h0} y={v.y} width={w} height={v.h} rx="6" />
    <Pic name={icon(f.axis)} x={x.h0 + 8} y={c - 6.5} size={13} />
    <text class="b" x={x.h0 + 28} y={c + 4.5}>{fitMiddle(info.name, w - 140, '600 13px sans-serif')}</text>
    <text class={info.late ? (v.red ? 'b bad' : 'b') : 'm'} x={x.h1 - 10} y={c + 4.5} font-size={info.late ? 13 : 12} text-anchor="end">{right}</text>
  {/if}
{/snippet}

{#each f.values as v (String(v.key))}
  {@const info = value(v)}
  <g data-testid="group-lag-value" data-anchor="lecteurs" data-key={String(v.key ?? '')} data-red={v.red ? '' : undefined}>
    <g use:tip={info.said}>
      {#if info.choice}
        <DrawPick label={info.name} pressed={info.on} onpick={() => onpick(info.choice!)}>{@render body(v, info)}</DrawPick>
      {:else if info.link}
        <a href={info.link} aria-label={info.name}>{@render body(v, info)}</a>
      {:else}
        {@render body(v, info)}
      {/if}
    </g>
  </g>
{/each}

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  a:focus-visible {
    outline: 2px solid var(--accent);
  }
</style>
