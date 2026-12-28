<script lang="ts">
  // The one field of the Flow screen: the search as one types, the zoom of the address as a token with its cross, and the drawer of
  // what to show (in trouble, without a reader, nature, family).
  import FilterLine from '../../components/frame/FilterLine.svelte';
  import type { Flow } from '../../lib/api/flow';
  import { NATURES, unreadTopics, type Nature } from '../../lib/flowFilter';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { removeZoom, type Zoom } from './address';
  import { brokersSaid, understood, withoutWords } from './understood';

  let { flow, zoom, natures, path = false }: { flow: Flow; zoom: Zoom | null; natures: Nature[]; /** The end to end axis: its words are topics, brokers and consumers. */ path?: boolean } = $props();

  const q = $derived(router.query.get('q') ?? '');
  // End to end, each word read asks the server for the whole chain: the typing waits for a pause.
  let typing: ReturnType<typeof setTimeout> | undefined;
  $effect(() => () => clearTimeout(typing));
  function type(v: string) {
    clearTimeout(typing);
    if (!path) return router.set({ q: v || null });
    typing = setTimeout(() => router.set({ q: v || null }), 250);
  }
  const trouble = $derived(router.query.get('trouble') === '1');
  const unread = $derived(router.query.get('unread') === '1');
  // A zoom on a family alone is one of the families of the drawer; a deeper one has its own token.
  const family = $derived(zoom && !zoom.topic && !zoom.group && !zoom.group_family && !zoom.broker && !zoom.member ? zoom.family : undefined);
  // Several brokers are told by their rack or their machine when they are exactly its own.
  const brokers = (list: string) => brokersSaid(flow, list, t, router.query.get('on'));
  const deeper = $derived(zoom && !family ? [zoom.broker && brokers(zoom.broker), zoom.topic, zoom.member ?? zoom.group ?? zoom.group_family ?? (zoom.topic ? undefined : zoom.family)].filter(Boolean).join(' · ') : '');
  // End to end, the server crosses every name of the address: one token for each, with its cross, in the order they were posed.
  const NAMES = ['family', 'group_family', 'topic', 'group', 'member', 'broker'] as const;
  const names = $derived(
    path && zoom
      ? [...new Set(router.query.keys())].filter((k): k is (typeof NAMES)[number] => (NAMES as readonly string[]).includes(k) && !!zoom[k as (typeof NAMES)[number]]).map((k) => ({ key: k, title: k === 'broker' ? brokers(zoom.broker!) : zoom[k]! }))
      : [],
  );
  const several = $derived(names.length > 1);
  const families = $derived([...new Set([...(family ? [family] : []), ...(zoom ? [] : (flow.topics ?? []).filter((n) => n.kind === 'family').map((n) => n.name))])]);
  const unreadCount = $derived(unreadTopics(flow.topics));
  const natureCount = (n: Nature) => (flow.groups ?? []).filter((g) => g.kind === 'group' && (g.nature ?? 'app') === n).length;

  // The words of the text the server read as a place, a consumer or a connector: one token each, its cross takes that word out of the text.
  const read = $derived(path ? understood(flow, (k, v) => t(k, v)) : []);
  const groups = $derived([
    ...(several ? [{ id: 'zoom', titre: t('flowp.find.zoom'), options: names.map((n) => ({ id: n.key, titre: n.title })) }] : deeper ? [{ id: 'zoom', titre: t('flowp.find.zoom'), options: [{ id: 'on', titre: deeper }] }] : []),
    ...(read.length ? [{ id: 'read', titre: t('flowp.find.read'), options: read.map((r) => ({ id: r.id.slice('read:'.length), titre: r.title })) }] : []),
    {
      id: 'show',
      titre: t('flow.show'),
      options: [
        { id: 'trouble', titre: t('flow.filter.trouble'), n: flow.reads.late },
        { id: 'unread', titre: t('flow.filter.unread'), n: unreadCount, desactive: unreadCount === 0 && !unread },
      ],
    },
    // A family of consumer groups has no nature.
    ...(flow.groups_by !== 'family' || natures.length
      ? [{ id: 'nature', titre: t('flow.filter.nature'), options: NATURES.map((n) => ({ id: n, titre: t(`flow.filter.nature.${n}`), n: natureCount(n), desactive: natureCount(n) === 0 && !natures.includes(n) })) }]
      : []),
    ...(families.length ? [{ id: 'family', titre: t('flow.filter.family'), options: families.map((f) => ({ id: f, titre: f })) }] : []),
  ]);
  const testids = $derived<Record<string, string>>({
    'zoom:on': 'flow-filter-zoom',
    ...Object.fromEntries(names.map((n, i) => [`zoom:${n.key}`, i === 0 ? 'flow-filter-zoom' : `flow-filter-zoom-${n.key}`])),
    ...Object.fromEntries(read.map((r) => [r.id, `flow-filter-${r.id.replaceAll(':', '-')}`])),
    'show:trouble': 'flow-filter-trouble',
    'show:unread': 'flow-filter-unread',
    ...Object.fromEntries(NATURES.map((n) => [`nature:${n}`, `flow-filter-nature-${n}`])),
    ...Object.fromEntries(families.map((f) => [`family:${f}`, `flow-filter-family-${f}`])),
  });
  const active = $derived([...(several ? names.map((n) => `zoom:${n.key}`) : deeper ? ['zoom:on'] : []), ...read.map((r) => r.id), ...(trouble ? ['show:trouble'] : []), ...(unread ? ['show:unread'] : []), ...natures.map((n) => `nature:${n}`), ...(family ? [`family:${family}`] : [])]);

  function change(next: string[]) {
    clearTimeout(typing);
    const picked = next.filter((a) => a.startsWith('family:') && a !== `family:${family}`).pop()?.slice('family:'.length);
    // One level up: the names of the address that are not the token removed stay.
    const off = several
      ? Object.fromEntries(names.filter((n) => !next.includes(`zoom:${n.key}`)).map((n) => [n.key, null]))
      : (deeper && !next.includes('zoom:on')) || (family && !next.includes(`family:${family}`))
        ? removeZoom(router.query)
        : {};
    // A word of the text read that is no longer in the line goes out of the text; the others stay.
    const gone = read.filter((r) => !next.includes(r.id)).flatMap((r) => r.words);
    router.set({
      ...off,
      ...(gone.length && next.length ? { q: withoutWords(q, gone) || null } : {}),
      ...(picked ? { family: picked } : {}),
      trouble: next.includes('show:trouble') ? '1' : null,
      unread: next.includes('show:unread') ? '1' : null,
      nature: NATURES.filter((n) => next.includes(`nature:${n}`)).join(',') || null,
      // « Tout effacer » leaves nothing typed.
      ...(next.length ? {} : { q: null }),
    });
  }
</script>

<div data-testid="flow-show">
  <FilterLine compact groupes={groups} actifs={active} onchange={change} {testids} libre={{ titre: t(path ? 'flowp.find.placeholder.path' : 'flowp.find.placeholder'), valeur: q, onchange: type, testid: 'flow-search' }} />
</div>
