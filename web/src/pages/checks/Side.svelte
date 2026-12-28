<script lang="ts">
  // The element read on the right: a broker, a topic, a family, or one check with everything it has to say.
  import Around from '../../components/frame/Around.svelte';
  import Named from '../../components/frame/Named.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api } from '../../lib/api';
  import type { CheckId, ChecksFull } from '../../lib/api/checks';
  import { bytes, num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { findingsOf, PICTO, rowSaid, said, type Context } from './shape';
  import { familyRule, groupedBy, linksOf, whole, type Shown } from './side';

  let { cluster, report, shown, context, onread }: { cluster: string; report: ChecksFull; shown: Shown; context: Context; onread: (lu: string) => void } = $props();

  const base = $derived(`/c/${encodeURIComponent(cluster)}`);
  const p = $derived(report.population);
  const outs = $derived(linksOf(report, shown, base));
  // What this same screen shows is a gesture; the rest leads elsewhere and takes its name from its address.
  const here = $derived(`${base}/checks`);
  const actions = $derived(outs.filter((l) => l.path === here).map((l) => ({ text: t(l.key as Key), onclick: () => onread(l.query?.lu ?? '') })));
  // The controls are of the present: every way out leaves the date of the address.
  const now = (path: string, extra?: Record<string, string | undefined>) => keep(path, { ...extra, at: undefined });
  // The page of a broker alone is said by the box of its links.
  const links = $derived(outs.filter((l) => l.path !== here && !(shown.kind === 'broker' && l.path === `${base}/b/${shown.id}` && !l.query)).map((l) => ({ href: now(l.path, l.query) })));

  type Row = { label: string; value: string | number; tone?: 'warn' | 'bad'; whole?: boolean };
  const row = (label: string, value: string | number, tone?: Row['tone']): Row => ({ label, value, tone, whole: true });
  const toneOf = (s: string): Row['tone'] => (s === 'severe' ? 'bad' : s === 'warn' ? 'warn' : undefined);

  // The size, the partitions and the readers of a topic: the line of its exact name in the list of topics.
  let topic = $state.raw<{ name: string; partitions?: number; size?: number; team?: string; readers?: number } | null>(null);
  const name = $derived(shown.kind === 'topic' ? shown.name : '');
  $effect(() => {
    const n = name;
    if (!n) return;
    const stop = new AbortController();
    api
      .topics(cluster, { q: n, offset: 0, limit: 50 }, stop.signal)
      .then((page) => {
        const v = (page.items ?? []).find((i) => i.name === n);
        topic = v ? { name: n, partitions: v.partitions, size: v.bytes, team: v.team, readers: v.live_readers } : null;
      })
      .catch(() => {});
    return () => stop.abort();
  });

  /** The values a finding gives an object, beside those of the others. */
  const valuesOf = (id: string, scope: 'broker' | 'topic'): Row[] =>
    report.findings
      .filter((f) => (scope === 'topic' ? f.scope !== 'broker' : f.scope === 'broker' || f.scope === 'cluster') && f.objects.includes(id))
      .flatMap((f) => {
        const v = f.values?.find((w) => w.objects.includes(id));
        const key = f.key ?? '';
        const here = !v ? f.found : v.absent ? t('cb.unset') : said(key, v.value, context);
        const there = f.majority_absent ? t('cb.unset') : f.majority_value !== undefined && f.scope !== 'cluster' ? said(key, f.majority_value, context) : f.expected;
        return [row(key || t(`cb.row.${f.check}` as Key), here, toneOf(f.severity)), row(t('cb.side.expected'), there)];
      });

  const detail = $derived.by(() => {
    if (shown.kind === 'broker') {
      const b = p.brokers.find((v) => v.id === shown.id)!;
      const state = b.config === 'unread' ? t('cb.unread') : b.config === 'old' && b.config_at ? t('cb.old', { time: context.clock(b.config_at) }) : t('cb.side.read');
      const rows = [row(t('cb.side.settings'), state, b.config === 'unread' ? 'warn' : undefined), ...(b.reason ? [row(t('cb.side.why'), t(`cb.reason.${b.reason}` as Key))] : []), row(t('cb.side.rack'), b.rack || t('cb.noRack')), ...valuesOf(String(b.id), 'broker')];
      return { icon: 'broker' as const, title: t('cb.broker', { id: b.id }), rows, items: [] };
    }
    if (shown.kind === 'topic') {
      const v = p.topics.find((w) => w.name === shown.name)!;
      const f = v.family === undefined ? undefined : p.families[v.family];
      const more = topic?.name === v.name ? topic : null;
      const rows = [
        ...valuesOf(v.name, 'topic'),
        row(t('cb.side.minIsr'), v.min_isr ?? t('cb.unread')),
        row(t('cb.side.replicas'), v.replicas ?? t('cb.unread')),
        ...(v.unclean ? [row(t('cb.row.unclean_election'), t('cb.state.allows'), 'bad')] : []),
        ...(f ? [row(t('cb.side.family'), f.name)] : []),
        ...(more?.partitions === undefined ? [] : [row(t('cb.side.partitions'), num(more.partitions))]),
        ...(more?.size === undefined ? [] : [row(t('cb.side.size'), bytes(more.size))]),
        ...(more?.readers === undefined ? [] : [row(t('cb.side.readers'), tn('cb.side.groups', more.readers))]),
        ...(more?.team ? [row(t('cb.side.team'), more.team)] : []),
      ];
      return { icon: 'messages' as const, title: v.name, rows, items: [] };
    }
    if (shown.kind === 'family') {
      const f = p.families.find((w) => w.name === shown.name)!;
      const outs = findingsOf(report, 'family_outlier').filter((v) => v.family === f.name);
      const rows = [
        row(t('cb.side.topics'), num(f.topics)),
        row(t('cb.side.groupedBy'), groupedBy(f, context.words)),
        row(t('cb.side.state'), t(`cb.state.${f.state}`)),
        ...f.compared.map((c) => row(c.key, c.value === undefined ? t('cb.noMajority') : t('cb.side.share', { value: said(c.key, c.value, context), n: c.count, of: c.of }))),
        // Which setting is missing: the others may be compared on every topic.
        ...(f.unread_keys ? Object.entries(f.unread_keys).map(([key, n]) => row(key, tn('cb.side.unreadOn', n), 'warn')) : f.unread ? [row(t('cb.unread'), tn('cb.unreadTopics', f.unread), 'warn')] : []),
        ...(f.excluded_total ? [row(t('cb.side.excluded'), f.excluded.join(', '))] : []),
      ];
      const items = outs.flatMap((o) =>
        o.objects.map((n) => ({ label: n, value: [`${o.key} : ${said(o.key ?? '', o.values?.find((v) => v.objects.includes(n))?.value ?? '', context)}`, o.object_bytes?.[n] === undefined ? '' : bytes(o.object_bytes[n])].filter(Boolean).join(' · '), lu: `topic:${n}` })),
      );
      return { icon: 'folder' as const, title: f.name, rows, items };
    }
    const k: CheckId = shown.check;
    if (k === 'family_outlier') return { icon: PICTO[k], title: t(`cb.row.${k}`), rows: familyRule(report, context).map((v) => row(v.label, v.value)), items: shown.quiet ? [] : whole(report, k, context) };
    const told = rowSaid(report, k, context);
    const rows = [row(t('cb.column.found'), [told.a, told.b, told.note].filter(Boolean).join(' · ')), row(t('cb.side.rule'), t(`checks.about.${k}` as Key))];
    return { icon: PICTO[k], title: t(`cb.row.${k}` as Key), rows, items: whole(report, k, context) };
  });
</script>

<div data-testid="checks-side">
  <ObjectDetail icon={detail.icon} title={detail.title} rows={detail.rows} {actions} {links}>
    {#if detail.items.length}
      <ul data-testid="checks-side-list">
        {#each detail.items as i (`${i.label} ${i.value}`)}
          <li><button type="button" class="link" onclick={() => onread(i.lu!)}><Named text={i.label} names={[i.label]} /></button> <span class="muted">{i.value}</span></li>
        {/each}
      </ul>
    {/if}
  </ObjectDetail>
  {#if shown.kind === 'broker'}
    <Around {cluster} target={{ kind: 'broker', ids: [shown.id] }} keep={now} at={undefined} testids={{ flowTestid: 'checks-flow-physical' }} />
  {:else if shown.kind === 'topic'}
    <Around {cluster} target={{ kind: 'topic', name: shown.name }} keep={now} at={undefined} testids={{ flowTestid: 'checks-flow-physical' }} />
  {/if}
</div>

<style>
  ul {
    list-style: none;
    margin: var(--s2) 0;
    padding: 0;
    overflow-wrap: anywhere;
  }
  li {
    margin-bottom: var(--s1);
  }
  button {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent);
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    cursor: pointer;
  }
</style>
