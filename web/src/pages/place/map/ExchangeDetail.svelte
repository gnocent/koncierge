<script lang="ts">
  // The right column of the exchanges for a family, a topic or a consumer group chosen on the drawing: what it writes or reads here, its
  // share, the racks where it happens, then the box of the links.
  import Around from '../../../components/frame/Around.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api } from '../../../lib/api';
  import type { Exchanges, ExchangeUnit } from '../../../lib/api/home';
  import { bytes, fullRate, pct } from '../../../lib/format';
  import { count, DASH } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { PlaceProps } from '../screen';
  import { measuredRate, pickedOf } from './exchanges';

  interface Props { cluster: string; lu: string; unit: ExchangeUnit; at?: number; keep: PlaceProps['keep']; onclose?: () => void }
  let { cluster, lu, unit, at, keep, onclose }: Props = $props();

  const picked = $derived(pickedOf(lu)!);
  const [kind, name] = $derived(picked);
  let got = $state.raw<{ key: string; one: Exchanges; all: Exchanges } | null>(null);
  const key = $derived(`${cluster}|${lu}|${unit}|${at ?? ''}`);
  $effect(() => {
    const [k, c, u, d, [kd, nm]] = [key, cluster, unit, at, picked];
    const ctrl = new AbortController();
    void Promise.all([api.exchanges(c, u, d, ctrl.signal, { [kd]: nm }), api.exchanges(c, u, d, ctrl.signal)]).then(([one, all]) => (got = { key: k, one, all }), () => {});
    return () => ctrl.abort();
  });
  const here = $derived(got?.key === key ? got : null);

  const speed = (v: number | undefined) => (v === undefined ? DASH : unit === 'msgs' ? t('pb.msgRate', { v: fullRate(v) }) : t('pb.rate', { v: bytes(v) }));
  const share = (a: number | undefined, b: number | undefined) => (a === undefined || !b ? DASH : pct((a / b) * 100));
  const rows = $derived.by(() => {
    if (!here) return [];
    const [one, all] = [here.one, here.all];
    const reads = kind === 'group';
    const [mine, whole] = reads ? [measuredRate(one.total.read, one.total.read_unmeasured), measuredRate(all.total.read, all.total.read_unmeasured)] : [measuredRate(one.total.in, one.total.in_unmeasured), measuredRate(all.total.in, all.total.in_unmeasured)];
    const flows = reads ? one.from_rack : one.to_rack;
    const byRack = new Map<string, number>();
    for (const f of flows) byRack.set(f.rack, (byRack.get(f.rack) ?? 0) + f.rate);
    const sum = [...byRack.values()].reduce((a, v) => a + v, 0);
    const racks = [...byRack].filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]).map(([rack, v]) => t('pb.x.d.rackShare', { rack: rack || t('pb.x.noRack'), p: share(v, sum) }));
    const out = [
      { label: t(reads ? 'pb.x.d.read' : 'pb.x.d.written'), value: speed(mine) },
      { label: t('pb.x.d.share'), value: share(mine, whole) },
    ];
    if (racks.length) out.push({ label: t('pb.x.d.racks'), value: racks.join(', '), whole: true } as (typeof out)[number]);
    if (reads) out.push({ label: t('pb.x.d.families'), value: count(one.families.length) });
    else {
      out.push({ label: t('pb.x.d.readers'), value: count(one.groups.reduce((a, g) => a + g.groups, 0)) });
      if (kind === 'family') out.push({ label: t('pb.x.d.topics'), value: count(one.families.reduce((a, f) => a + f.topics, 0)) });
    }
    return out;
  });
  const target = $derived(kind === 'group' ? ({ kind: 'group', name } as const) : kind === 'topic' ? ({ kind: 'topic', name } as const) : ({ kind: 'family', name } as const));
</script>

{#snippet box()}
  <Around {cluster} {target} {keep} {at} />
{/snippet}

<ObjectDetail around={box} icon={kind === 'group' ? 'people' : kind === 'topic' ? 'messages' : 'folder'} title={name} titleTestid="board-chosen" {rows} links={[]} {onclose} />
