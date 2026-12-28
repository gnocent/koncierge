<script lang="ts">
  // The column of a subject opened: the field chosen in the two versions, what each direction makes of it, and the ways out.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { SchemaHistory } from '../../lib/api';
  import type { SchemaRow, SchemaUsage } from '../../lib/api/schemas';
  import { count } from '../../lib/groupSay';
  import { observed } from '../../lib/schemaHistory';
  import { t, tn } from '../../lib/i18n';
  import { href, router } from '../../lib/router.svelte';
  import { defaultOf, typeWord } from './fields';
  import SubjectMenu from './SubjectMenu.svelte';
  import { dateSaid } from './top';

  let { subject, base, row, from, to, judged, usage, history, version, mode }: {
    subject: string;
    base: string;
    /** Undefined: no field to speak of, the column has the ways out alone. */
    row?: SchemaRow;
    from?: number;
    to?: number;
    /** The two directions were judged. */
    judged: boolean;
    usage?: SchemaUsage;
    history?: SchemaHistory;
    /** The version whose date and author are told. */
    version?: number;
    /** The mode of the registry. */
    mode?: string;
  } = $props();

  const words = { t, tn };
  const topic = $derived(usage?.topics[0]?.name);
  const NAMED = 3;
  // When the version was registered and by whom, as well as it is known; then the topics and the registry.
  const about = $derived.by(() => {
    const c = history?.changes.find((c) => c.kind === 'registered' && c.version === version);
    const names = usage?.topics.map((x) => x.name) ?? [];
    const over = names.length - NAMED;
    const list = names.slice(0, NAMED).join(', ');
    const by = c && (c.actor ?? t(observed(c, history!.since_ms) ? 'sch.field.unknownBy' : 'sch.field.beforeTracking'));
    return [
      ...(c
        ? [
            { label: t('sch.field.registered', { v: version! }), value: c.at_ms && c.precision !== 'unknown' ? dateSaid({ at: c.at_ms, lo: c.lo_ms, bounded: c.precision === 'bounded' }, words) : t('sreg.when.unknown'), whole: true },
            { label: t('sch.field.by'), value: by!, title: by, whole: true },
          ]
        : []),
      ...(names.length ? [{ label: t('sch.field.topics'), value: over > 0 ? tn('sch.field.moreTopics', over, { list, n: count(over) }) : list, title: names.join(', '), whole: true }] : []),
      ...(mode ? [{ label: t('sch.field.mode'), value: mode }] : []),
    ];
  });
  const field = $derived.by(() => {
    if (!row || to === undefined) return [];
    const broken = (side: 'backward' | 'forward') => !!row.why?.some((w) => w.startsWith(`${side}:`));
    // A default written as a JSON string is shown without its quotes.
    const given = defaultOf(row);
    const fallback = given === undefined ? t('sch.field.none') : given.replace(/^"(.+)"$/, '$1');
    const said = (label: string, f: SchemaRow['old']) => ({ label, value: f ? typeWord(f, words) : t('sch.field.absent'), title: f?.type });
    return [
      ...(from === undefined ? [] : [said(t('sch.field.in', { v: from }), row.old)]),
      said(to ? t('sch.field.in', { v: to }) : t('sch.test.inYours'), row.new),
      { label: t('sch.field.default'), value: fallback, tone: given === undefined && row.why?.some((w) => w.endsWith(':field_without_default')) ? ('bad' as const) : undefined },
      ...(judged ? (['backward', 'forward'] as const).map((side) => ({ label: side.toUpperCase(), value: t(broken(side) ? 'sch.field.broken' : 'sch.field.holds'), tone: broken(side) ? ('bad' as const) : undefined })) : []),
    ];
  });
  const rows = $derived([...field, ...about]);
  // The history is another view of this subject: a gesture, not a way out.
  const openHistory = () => router.go(href(`${base}/schemas`, { ...Object.fromEntries(router.query), view: 'history' }));
  const actions = $derived([{ text: t('sch.subject.history'), onclick: openHistory, testid: 'schema-view-history' }]);
</script>

<ObjectDetail icon="schema" title={row ? (row.new ?? row.old)!.path : subject} {rows} links={[]} {actions} />
<SubjectMenu {subject} {base} {topic} />
