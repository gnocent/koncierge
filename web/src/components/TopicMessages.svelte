<script lang="ts">
  // The messages of a topic: the strip of its log, then what is read there. A
  // reading is explicit: every one goes to the audit trail, so opening the tab
  // reads nothing. The whole position is in the address: a permalink.
  // The screen keeps the strip, the groups and the address; the form (messages/MessagesAsk), what a reading found
  // (messages/MessagesResult) and the reading itself (lib/messages/reader) are apart.
  import { tick, untrack } from 'svelte';
  import { api, type KeyFormat, type MessagePage, type ValueFormat, type TopicMasking, type TimelineCommit, type TopicLog, type TopicTimeline } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { dateTime, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { categoriesOf, hiding } from '../lib/masking';
  import { Poll } from '../lib/poll.svelte';
  import { spanWords } from '../lib/heat';
  import { periodColumns } from '../lib/period';
  import { enc, href, router } from '../lib/router.svelte';
  import { CAPS, LASTS, addressOfRequest, go, readsOnOpen, restate, spanMs, type Address } from '../lib/messages/address';
  import { lastReads, type KeptRead } from '../lib/messages/lastReads.svelte';
  import LastReads from './messages/LastReads.svelte';
  import { INTERNAL_FORMATS } from '../lib/messages/valueFormat';
  import { formatOf, keepKeyFormat, keptKeyFormat } from '../lib/messages/keyFormat';
  import { fromParams, type Params } from '../lib/messages/where';
  import { Reader, type ReadRequest } from '../lib/messages/reader.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import FilterLine from './frame/FilterLine.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import LiveTail from './LiveTail.svelte';
  import { coloursOf, stateOf } from './LogStrip.svelte';
  import JumpBox from './messages/JumpBox.svelte';
  import KeysAsk from './messages/KeysAsk.svelte';
  import KeysResult from './messages/KeysResult.svelte';
  import SavedReads from './messages/SavedReads.svelte';
  import type { MessageKeys } from '../lib/api/messages';
  import MessagesAsk from './messages/MessagesAsk.svelte';
  import SchemaContext from './messages/SchemaContext.svelte';
  import MessagesResult from './messages/MessagesResult.svelte';
  import ProduceForm from './ProduceForm.svelte';
  import ReadProgress from './messages/ReadProgress.svelte';
  import TimeStrip from './TimeStrip.svelte';

  let {
    cluster,
    name,
    at,
    canWrite,
    masking,
    screen = false,
    producing = $bindable(false),
    shut = $bindable(undefined),
  }: {
    cluster: string;
    name: string;
    at: number | undefined;
    canWrite: boolean;
    masking: TopicMasking | null;
    /** The reading of the tab Messages of the cluster: the topic is chosen above, and the strip and the readers of the page of a topic are not drawn. */
    screen?: boolean;
    /** The writing side of the log (the switch Lire / Produire, and the gesture of the bar of the topic): the page of the topic owns it. */
    producing?: boolean;
    /** The reason the reading is refused (the setting is off, or the account does not read): the bar of the screen shuts its gestures with it. */
    shut?: string | undefined;
  } = $props();

  /** The axis of time is read again at this pace, live: a topic of many partitions is a big answer. */
  const TIMELINE_MS = 30_000;
  $effect(() => {
    shut = !log ? undefined : !log.enabled ? t('messages.disabledScreen') : !log.readable ? t('messages.deniedScreen') : undefined;
  });

  // The writing of messages has its own setting, closed by default, on top of the actions: the preview of a message answers 403 without it.
  const produceOpen = $derived(!!clusters.byId(cluster)?.actions_produce);
  /** The two sides of the log, as the blocks of the header: reading, or writing (the same `producing` as the gesture of the bar). */
  const sides = $derived<Choice<'read' | 'produce'>[]>([
    { value: 'read', text: t('msgs.mode.read') },
    { value: 'produce', text: t('msgs.mode.produce'), off: !produceOpen, why: produceOpen ? undefined : t('msgs.produce.closed', { cluster: clusters.byId(cluster)?.name ?? cluster }) },
  ]);

  const poll = new Poll();
  let log = $state.raw<TopicLog | null>(null);

  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() =>
      poll.start(async (signal) => {
        const r = await api.topicLog(c, n, d, signal);
        if (!signal.aborted) log = r;
      }, d === undefined),
    );
    return () => poll.stop();
  });

  // The contexts of the registry of the cluster, which the collection of its schemas knows (none for a cluster without registry, or Karapace).
  let schemaContexts = $state<string[]>([]);
  $effect(() => {
    const c = cluster;
    schemaContexts = [];
    if (!clusters.byId(c)?.schema_registry) return;
    const ctrl = new AbortController();
    api.schemas(c, { limit: 1, offset: 0 }, ctrl.signal).then((p) => {
      if (!ctrl.signal.aborted) schemaContexts = p.contexts ?? [];
    }).catch(() => {});
    return () => ctrl.abort();
  });

  // --- the position, in the address ---------------------------------------------------
  // A partition, or `all` (the reading of every partition, which only the person chooses: an address with no partition reads nothing).
  const partition = $derived(router.num('partition'));
  let keysPart = $state<number | null>(null);
  const everyPart = $derived(router.query.get('partition') === 'all');
  const placed = $derived(partition !== undefined || everyPart);
  // Where the last page of a reading of every partition stopped: opaque, the server says it and takes it back.
  const cursor = $derived(router.query.get('cursor') ?? undefined);
  const offset = $derived(router.num('offset'));
  const from = $derived(router.num('from'));
  // `from=-PT15M`: a duration back from now, which waits for « Lire » (the form counts it then).
  const fromSpan = $derived(spanMs(router.query.get('from')) !== undefined ? (router.query.get('from') as string) : undefined);
  const until = $derived(router.num('until'));
  // The end of a window in offsets, excluded: the continuation of a reading around an offset.
  const untilOffset = $derived(router.num('until_offset'));
  // A reading around an offset: `before` messages before it, it, and `after` after it (10 and 40 unless the address says).
  const around = $derived(router.num('around'));
  const aroundBefore = $derived(router.num('before') ?? 10);
  const aroundAfter = $derived(router.num('after') ?? 40);
  const key = $derived(router.query.get('key') ?? '');
  const value = $derived(router.query.get('value') ?? '');
  const group = $derived(router.query.get('group') ?? undefined);
  const header = $derived(router.query.get('header') ?? '');
  const field = $derived(router.query.get('field') ?? '');
  // A text that a value of a field of the decoded value holds, names left out (`value` looks at the text as shown).
  const decoded = $derived(router.query.get('decoded') ?? '');
  const where = $derived(router.query.get('where') ?? '');
  // The format that the keys are read in: the address says it, or what this browser kept for the topic. Not a filter.
  // The decoding forced on the values, for a registry that does not answer: asked at the result, for this reading only (not kept).
  const valueAs = $derived(INTERNAL_FORMATS.find((f) => f === router.query.get('value_as')) ?? '');
  // The context of the registry that the identifiers follow (`schema_context`): the address says it, it waits for « Lire » and is no filter.
  const schemaContext = $derived(router.query.get('schema_context') ?? '');
  const keyAs = $derived(router.query.has('key_as') ? formatOf(router.query.get('key_as')) : keptKeyFormat(cluster, name));
  // The follow of the new messages is the mode of the form (`tail=1`): the address fills it and nothing is followed before the person starts it.
  const tail = $derived(router.query.get('tail') === '1');
  // `wait=1` (the link of the flow): the address places the reading, and nothing is read before « Lire ».
  const wait = $derived(router.query.get('wait') === '1');
  const filtered = $derived(!!key || !!value || !!header || !!field || !!decoded || !!where);
  // How many messages a reading holds at most: 100 unless the address says 500 or 1,000.
  const limit = $derived(CAPS.find((c) => c === router.num('limit')) ?? CAPS[0]);

  // The N of « Les derniers », when the address says it.
  const last = $derived(LASTS.find((c) => c === router.num('last')));

  const addr = $derived<Address>({ partition, everyPart, placed, cursor, offset, from, fromSpan, until, untilOffset, around, aroundBefore, aroundAfter, key, value, group, header, field, decoded, where, keyAs, valueAs, schemaContext, filtered, limit, last, tail, wait });

  // --- where a group stands -------------------------------------------------------------
  const positions = $derived((log?.partitions ?? []).flatMap((p) => (p.groups ?? []).map((g) => ({ ...g, partition: p.partition }))));
  /** The partition most behind of a group, which is where to look first. */
  const worstOf = (g: string) => positions.filter((p) => p.group === g).sort((a, b) => b.lag - a.lag)[0];
  // The groups with offsets on this topic, the most behind first.
  const readers = $derived.by(() => {
    const by = new Map<string, { group: string; lag: number; active: boolean }>();
    for (const p of positions) {
      const seen = by.get(p.group);
      if (seen) seen.lag += p.lag;
      else by.set(p.group, { group: p.group, lag: p.lag, active: p.active });
    }
    return [...by.values()].sort((a, b) => b.lag - a.lag || a.group.localeCompare(b.group));
  });
  // The colour of each group, the one of its markers on the strip.
  const colours = $derived(coloursOf(positions.map((p) => p.group)));
  const stateWord = (s: string) => t(`log.state.${s}` as Key);

  // --- the strip: an axis of time over the period of the band (`win`) ------------------------------
  const RANGES = ['1h', '6h', '24h', '7d', '15d'];
  const range = $derived(RANGES.find((r) => r === router.query.get('win')) ?? '24h');
  const period = $derived(periodColumns(range));
  /** A topic of many partitions opens on one line for all of them; the other mode is a choice of the person. */
  const MANY = 48;
  let lines = $state<'aggregate' | 'one' | undefined>(undefined);
  const aggregate = $derived((lines ?? ((log?.partitions.length ?? 0) > MANY ? 'aggregate' : 'one')) === 'aggregate');
  // The groups drawn on the axis: the one chosen, or the six most behind. A past date knows none.
  const SHOWN = 6;
  const dated = $derived(at === undefined && !aggregate ? (group ? [group] : readers.slice(0, SHOWN).map((r) => r.group).sort()) : []);
  const stateAt = $derived(new Map((log?.partitions ?? []).flatMap((p) => (p.groups ?? []).map((g) => [`${g.group}|${p.partition}`, stateOf(g)] as const))));
  const lags = $derived(new Map(readers.map((r) => [r.group, r.lag])));

  interface Axis {
    tl: TopicTimeline;
    commits: Map<string, Map<number, TimelineCommit | null>>;
  }
  const tpoll = new Poll();
  let axis = $state.raw<Axis | null>(null);
  let axisOf = '';
  const wanted = $derived(JSON.stringify([cluster, name, at ?? null, range, dated]));
  $effect(() => {
    const [c, n, d, r, gs] = JSON.parse(wanted) as [string, string, number | null, string, string[]];
    // The same topic, date and range with other groups keeps its lines while the marks come.
    const same = JSON.stringify([c, n, d, r]);
    untrack(() => {
      if (same !== axisOf) axis = null;
      axisOf = same;
      tpoll.start(
        async (signal) => {
          const asks = gs.length ? gs : [undefined];
          const all = await Promise.all(asks.map((g) => api.topicTimeline(c, n, { range: r, steps: periodColumns(r).cols, group: g, at: d ?? undefined }, signal)));
          if (signal.aborted) return;
          axis = { tl: all[0], commits: new Map(gs.map((g, i) => [g, new Map(all[i].items.map((it) => [it.partition, it.commit ?? null]))])) };
        },
        d === null,
        TIMELINE_MS,
      );
    });
    return () => tpoll.stop();
  });

  /** A click on the axis reads where it is: the partition of the line, or the one chosen, or the first. */
  function readAt(ms: number, p?: number) {
    // The line of all the partitions, while all of them are read, reads all of them from there.
    if (p === undefined && everyPart) {
      router.set({ from: ms, until: null, cursor: null, last: null, wait: null }, false);
      return readNow();
    }
    const target = p ?? partition ?? log?.partitions[0]?.partition;
    if (target === undefined) return;
    go(target, undefined, { from: ms });
    readNow();
  }

  // A link with ?group= and no position goes straight to where it stopped, and
  // says why that partition: the one where the group is most behind.
  let jumped = $state.raw<{ group: string; partition: number; behind: boolean } | null>(null);
  $effect(() => {
    if (group === undefined || placed || from !== undefined || fromSpan !== undefined || !log?.readable) return;
    const stop = untrack(() => worstOf(group));
    if (!stop) return;
    jumped = { group, partition: stop.partition, behind: stop.lag > 0 };
    // On the screen of the cluster the position is read around, the way the lag of a group is looked into.
    router.set(screen ? { partition: stop.partition, around: stop.offset } : { partition: stop.partition, offset: stop.offset });
  });
  const why = $derived(jumped && jumped.group === group && jumped.partition === partition ? jumped : null);

  // --- reading ----------------------------------------------------------------------------
  const reader = new Reader();
  const page = $derived(reader.page);

  // Every partition is read between dates, or by its last messages: with neither the server would refuse it, so nothing is asked.
  const request = $derived<ReadRequest | undefined>(
    tail || (partition === undefined && !(everyPart && (from !== undefined || last !== undefined)))
      ? undefined
      : { cluster, name, partition: everyPart ? 'all' : (partition as number), offset, from, until, untilOffset, around, before: aroundBefore, after: aroundAfter, cursor, key, value, header, field, decoded, where, limit, last, keyAs, valueAs, schemaContext },
  );
  // What makes the address read: everything of it but the cap, which is chosen and waits for « Lire ».
  const want = $derived(request ? JSON.stringify({ ...request, limit: 0, keyAs: '', valueAs: '', schemaContext: '' }) : '');
  const readable = $derived(!!log?.readable);

  $effect(() => {
    if (!want || !readable) {
      // A duration waiting for « Lire » is a reading asked and not made: what is shown stays.
      if (!untrack(() => addr.fromSpan)) reader.clear();
      return;
    }
    // An address that does not read leaves what is shown as it is: it fills the form, and « Lire » reads.
    if (untrack(() => readsOnOpen(addr))) untrack(() => reader.readAddress(request!));
  });
  $effect(() => () => reader.stop());
  // The format of the keys is chosen at the result, kept for the topic, and written to the address; it reads nothing: the result says it is to be read again.
  function chooseKeyFormat(f: KeyFormat) {
    keepKeyFormat(cluster, name, f);
    router.set({ key_as: f === 'auto' ? null : f }, false);
  }
  // « Lire comme » on an internal topic: the choice is kept in the address and waits for « Lire ».
  function chooseReadAs(f: ValueFormat) {
    router.set({ value_as: f }, false);
  }
  // « Lire quand même, sans le registre »: the reading again, with the decoding forced; « Réessayer le registre »: the same, with the registry's own.
  async function forceValue(f: ValueFormat | '') {
    router.set({ value_as: f || null }, false);
    await tick();
    readNow();
  }
  // --- the last readings ------------------------------------------------------------------------
  // A reading that came back is kept, with the masking of the topic as it was (the API's own answer); the buttons bring one back without reading
  // anything from the cluster, after the masking was asked again: a reading is not brought back under other rules.
  let goneRead = $state(false);
  const kept = $derived(lastReads.of(cluster, name));
  $effect(() => {
    const d = reader.done;
    const pg = reader.page;
    if (!d || !pg) return;
    untrack(() => {
      if (kept.some((k) => k.at === d.at)) return;
      void keep(d, pg);
    });
  });
  // The masking is that of the topic as the page of the topic knows it: when it has not answered yet (null), it is asked now, so that the reading is
  // judged later against what was in force when it was made, not against an unknown. Where it cannot be had, the reading is not kept.
  async function keep(d: { request: ReadRequest; at: number }, pg: MessagePage) {
    const [c, n] = [cluster, name];
    const m = masking ?? (await api.topicMasking(c, n).catch(() => null));
    if (!m) return;
    lastReads.add({ at: d.at, cluster: c, topic: n, request: d.request, page: pg, masking: JSON.stringify(m) });
    goneRead = false;
  }
  async function bringBack(k: KeptRead) {
    const fresh = await api.topicMasking(cluster, name).catch(() => null);
    if (!fresh || JSON.stringify(fresh) !== k.masking) {
      lastReads.drop(cluster, name, k.at);
      goneRead = true;
      return;
    }
    goneRead = false;
    reader.restore(k.request, k.page, k.at);
    restate(addressOfRequest(k.request, group), {});
  }

  // The two gestures of the bar of the screen Messages: they take the controls that hold the save and the export of the reading.
  export async function saveReading() {
    const fold = document.querySelector<HTMLDetailsElement>('[data-testid="saved-reads"]');
    if (fold) fold.open = true;
    await tick();
    const field = document.querySelector<HTMLElement>('[data-testid="save-name"]');
    (field ?? fold)?.scrollIntoView({ block: 'center', behavior: 'smooth' });
    field?.focus({ preventScroll: true });
  }
  export function exportResult() {
    document.querySelector<HTMLElement>('[data-testid="selection-export"]')?.click();
  }

  // « Exporter la lecture entière pour traiter à froid », under the result: the Export button of the form, which the link takes the focus to when it is on.
  let exportOff = $state<string | undefined>();
  async function goExport() {
    await tick();
    const btn = askEl?.querySelector<HTMLElement>('[data-testid="export-button"]');
    btn?.scrollIntoView({ block: 'center', behavior: 'smooth' });
    btn?.focus({ preventScroll: true });
  }

  /** « Lire »: the form wrote the address, and what it says is read, whether or not it moved. */
  // `span` (« depuis 24 h ») is the duration the window was made from: the request carries it, since the address holds only the date it came to,
  // and a saved reading keeps the span. A reading again of the same date keeps it; `null` says the window was not made from a span.
  function readNow(span?: string | null) {
    const kept = request?.from !== undefined && request.from === reader.done?.request.from ? reader.done.request.span : undefined;
    const s = span === undefined ? kept : (span ?? undefined);
    if (request && readable) reader.read(s ? { ...request, span: s } : request);
  }

  let tailEl = $state<{ begin: () => void }>();
  // « Modifier la lecture »: back to the form, on the mode that was read (or on the dates, when the result offers to read from a date).
  let askEl = $state<HTMLElement>();
  let keysResult = $state<MessageKeys | null>(null);
  async function editReading(focus?: 'date') {
    await tick(); // the form has taken the address that the result wrote
    askEl?.scrollIntoView({ block: 'start', behavior: 'smooth' });
    askEl?.querySelector<HTMLElement>(focus === 'date' ? '[data-testid="messages-from"]' : '[data-testid^="messages-how-"][aria-pressed="true"]')?.focus({ preventScroll: true });
  }

  const failedSet = $derived(new Set((page?.partitions_failed ?? []).map((f) => f.partition)));

  // What the rules hide of this topic, for an account that is not exempted from them: the banner and the
  // note of the filter are there whatever the page read, and a filter that finds nothing says why.
  const rules = $derived(hiding(masking));
  const masked = $derived(!!masking && !masking.unmasked && rules.length > 0);
  const clear = $derived(!!masking && masking.unmasked && rules.length > 0);
  // The result is the reading that was made, not the address: a partition chosen since, or a mode, waits for « Lire », and what is shown
  // (the columns, the state, « Suivant », « Continuer ») goes on with the reading that its page answers.
  const shown = $derived<Address>(reader.done ? addressOfRequest(reader.done.request, group) : addr);
  const nextOf = $derived(group === undefined ? undefined : positions.find((p) => p.group === group && p.partition === shown.partition)?.offset);
  /** The message the reading is about: the offset asked around, or the one a group reads next. */
  const pivot = $derived(shown.around ?? nextOf);

  // What the filters look at, block by block: the five older parameters and `where` say the same blocks.
  const looksOf = (p: Params) => {
    const b = fromParams(p);
    return [...b.and, ...b.or];
  };
  const looks = $derived(looksOf({ key, value, header, field, decoded, where }));
  /** Whether a rule that hides something reaches the field: the rule is on the value, on the field or on what holds it (`*` is any one name). */
  const fieldHiddenAt = (path: string) => {
    if (!path) return false;
    const want = path.split('.');
    return rules.some((r) => {
      const [root, ...at] = r.field.split('.');
      return root === 'value' && at.length <= want.length && at.every((seg, i) => seg === '*' || seg === want[i]);
    });
  };
  const fieldHidden = $derived(masked && looks.some((b) => b.on === 'field' && fieldHiddenAt(b.name.trim())));
  // Whether a filter looks into what a rule hides: the key, the whole value (the text and the decoded text), the header, the field.
  // Only then does "masked fields are not searched in the clear" say why nothing was found; it is the filter of the reading shown.
  const searchMasked = $derived.by(() => {
    if (!masked || !shown.filtered) return false;
    const holds = (root: string) => rules.some((r) => r.field.split('.')[0] === root);
    return looksOf(shown).some((b) => {
      if (b.on === 'key') return holds('key');
      if (b.on === 'value') return holds('value');
      if (b.on === 'field') return fieldHiddenAt(b.name.trim());
      if (b.on === 'header') {
        const name = b.name.trim();
        return rules.some((r) => {
          const [root, ...at] = r.field.split('.');
          return root === 'headers' && (!at.length || at[0] === '*' || at.join('.') === name);
        });
      }
      return false;
    });
  });
</script>

{#if at !== undefined}
  <p class="banner past" data-testid="messages-past">{t('messages.past', { date: dateTime(at) })}</p>
{/if}

{#if !log}
  {#if poll.status === 'notfound'}
    <div class="banner warn">{t('topic.unknown', { name })}</div>
  {:else if poll.status === 'nodata'}
    <div class="banner warn" data-testid="no-data">{t('panel.noData')}</div>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
{:else}
  <div class="columns" class:alone={screen}>
  <section class="panel zone" aria-label={t('log.title')} data-testid="log">
    <header>
      <h2>{t('log.of', { name })} <span class="muted sub" data-testid="log-sub">{tn('log.parts', log.partitions.length)}</span></h2>
      <span class="muted period" data-testid="log-period">{t('log.period', { span: spanWords(period.cols * period.step) })}</span>
      <Info text={t('time.help')} />
      <span class="spacer"></span>
      {#if canWrite && !screen}
        <Blocks label={t('msgs.mode')} name="messages-mode" bare choices={sides} value={producing && produceOpen ? 'produce' : 'read'} onchange={(m) => (producing = m === 'produce')} />
      {/if}
    </header>
    <div class="partfilter">
      <FilterLine
        groupes={[{ id: 'part', titre: t('donnees.msgs.part'), options: log.partitions.map((p) => ({ id: String(p.partition), titre: t('donnees.msgs.partN', { p: p.partition }) })) }]}
        actifs={partition !== undefined ? [`part:${partition}`] : []}
        onchange={(a) => router.set({ partition: a.length ? a[a.length - 1].slice(5) : null })}
        testids={Object.fromEntries(log.partitions.map((p) => [`part:${p.partition}`, `messages-filter-part-${p.partition}`]))}
      />
    </div>
    {#if log.partitions.length > MANY}
      <div class="scope">
        <Blocks
          label={t('time.parts')}
          name="time-lines"
          choices={[
            { value: 'aggregate', text: t('time.agg') },
            { value: 'one', text: t('time.one') },
          ]}
          value={aggregate ? 'aggregate' : 'one'}
          onchange={(v) => (lines = v)}
          said={aggregate ? undefined : t('time.oneSay')}
        />
      </div>
    {/if}
    {#if axis}
      <TimeStrip tl={axis.tl} commits={axis.commits} {colours} stateOf={(g, p) => stateAt.get(`${g}|${p}`)} {lags} {aggregate} canRead={readable} maxLines={screen ? 2 : 3} fixed={from} onpick={readAt} />
    {:else if tpoll.status === 'failed'}
      <p class="banner warn" data-testid="time-error">{t('common.error', { msg: tpoll.message })}</p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  </section>
  {#if !screen}
  <aside class="panel zone readers" aria-label={t('topic.readers')} data-testid="log-groups">
    <header><h2>{t('topic.readers')}</h2></header>
    {#each readers as g (g.group)}
      {@const s = stateOf({ ...g, offset: 0 })}
      <div class="reader {s}">
        <button
          aria-pressed={group === g.group}
          onclick={() => router.set({ group: group === g.group ? null : g.group })}
          data-testid={`log-group-${g.group}`}
          data-state={s}
        >
          <i class="dot" style:background={colours.get(g.group)} data-testid={`log-dot-${g.group}`}></i>
          <span class="who">
            <span class="name">{g.group}</span>
            <span class="facts"><span class="word">{stateWord(s)}</span>{g.lag > 0 ? ` · ${num(g.lag)}` : ''}</span>
          </span>
        </button>
        <a class="open" href={href(`/c/${enc(cluster)}/g/${enc(g.group)}`, { at: router.query.get('at'), win: router.query.get('win') })} aria-label={t('log.openGroup', { group: g.group })} data-testid={`log-open-${g.group}`}><CurveIcon name="people" size={14} /> ↗</a>
      </div>
    {:else}
      <p class="muted">{t('log.noGroup')}</p>
    {/each}
    {#if log.groups_total > readers.length}<p class="muted">{tn('issue.others', log.groups_total - readers.length)}</p>{/if}
  </aside>
  {/if}
  </div>

  {#if canWrite && !produceOpen && !screen}
    <p class="reason small" data-testid="produce-closed">{t('msgs.produce.closed', { cluster: clusters.byId(cluster)?.name ?? cluster })}</p>
  {/if}
  {#if producing && produceOpen && !screen}
    <ProduceForm {cluster} topic={name} partitions={log.partitions.map((p) => p.partition)} onclose={() => (producing = false)} />
  {/if}

  {#if !log.enabled}
    <p class="panel locked" data-testid="messages-denied"><Icon name="shield" size={18} /> {t(screen ? 'messages.disabledScreen' : 'messages.disabled')}</p>
  {:else if !log.readable}
    <p class="panel locked" data-testid="messages-denied"><Icon name="shield" size={18} /> {t(screen ? 'messages.deniedScreen' : 'messages.denied')}</p>
    <div class="panel zone"><JumpBox ids={log.partitions.map((p) => p.partition)} partition={undefined} disabled why={t('messages.jump.off')} onjump={() => {}} /></div>
  {:else}
    <section class="panel zone list" aria-label={t('messages.title')}>
      {#if at === undefined}<LiveTail bind:this={tailEl} {partition} {cluster} {name} keyFilter={key} valueFilter={value} headerFilter={header} fieldFilter={field} decodedFilter={decoded} whereFilter={where} keyAsFilter={keyAs} />{/if}
      <div bind:this={askEl}><MessagesAsk past={at !== undefined} ontail={() => tailEl?.begin()} {cluster} {name} {addr} ids={log.partitions.map((p) => p.partition)} {failedSet} {masked} onread={(span) => readNow(span ?? null)} bind:offexport={exportOff} /></div>
      {#if schemaContexts.length > 1}<SchemaContext contexts={schemaContexts} value={schemaContext} onchange={(c) => router.set({ schema_context: c || null }, false)} />{/if}
      <KeysAsk {cluster} {name} current={partition} bind:only={keysPart} bind:result={keysResult} />{#if keysResult}{#key keysResult}<KeysResult result={keysResult} onpartition={(p) => (keysPart = p)} />{/key}{/if}
      <SavedReads {cluster} {name} addr={shown} />
      {#if masked}
        <p class="note filternote"><span data-testid="masking-filter-note">{t('masking.filterNote')}</span> <span data-testid="masking-filter-which">{t('masking.filterWhich')}</span></p>
        {#if fieldHidden}<p class="note fieldnote" data-testid="masking-field-note">{t('masking.fieldNote')}</p>{/if}
      {/if}
      {#if why}
        <p class="why" data-testid="messages-why">{t(why.behind ? 'messages.worst' : 'messages.worstNone', { p: why.partition, group: why.group })}</p>
      {/if}

      {#if reader.slow}<ReadProgress progress={reader.progress} limit={reader.limit} onstop={() => reader.stopKeep()} stopping={reader.stopping} />{/if}
      <LastReads reads={kept} current={reader.done?.at} gone={goneRead} onpick={bringBack} />
      <MessagesResult onread={() => readNow()} onedit={editReading} addr={shown} {page} done={reader.done} loading={reader.loading} failure={reader.failure} failureCode={reader.failureCode} {log} {pivot} {nextOf} {searchMasked} {keyAs} keyMasked={masked && rules.some((r) => r.field === 'key')} onkeyas={chooseKeyFormat} valueMasked={masked && rules.some((r) => r.field === 'value' || r.field.startsWith('value.'))} onforce={forceValue} readAs={valueAs} onreadas={chooseReadAs} {exportOff} onexport={goExport} {name} {screen} />
      {#if masked}
        <p class="banner mask foot"><span data-testid="masking-banner">{tn('masking.banner', rules.length, { cats: categoriesOf(rules).join(', ') })}</span> {t('masking.tailToo')} <button type="button" class="link" onclick={() => router.set({ tab: 'config', view: 'masking', partition: null })} data-testid="masking-see-rules">{t('masking.seeRules')}</button></p>
      {:else if clear}
        <p class="banner mask foot" data-testid="masking-exempt">{t('masking.clearList', { by: t(`masking.by.${masking?.exempt_by ?? 'user'}` as Key) })}</p>
      {/if}
      <p class="muted audit">{t('messages.audit')}</p>
    </section>
  {/if}
  {#if clusters.operates(cluster)}
    <details class="fold" data-testid="reads-fold">
      <summary>{t('msgs.journal')}</summary>
      <p class="reads"><a href={`/c/${enc(cluster)}/journal?show=reads&object=${enc(name)}&period=7d`} data-testid="topic-reads">{t('audit.topic.reads')} ↗</a></p>
    </details>
  {/if}
{/if}

<style>
  .past {    border-color: var(--border-strong);    font-size: var(--t1);    margin-bottom: var(--s2);  }
  .zone {    padding: var(--s2) var(--s3) var(--s2);    margin-bottom: var(--s2);    min-width: 0;  }
  .sub {    font-size: var(--t1);    font-weight: 400;  }
  .zone header {    display: flex;    align-items: center;    gap: var(--s1);    margin-bottom: var(--s1);    min-height: 1.7rem;  }
  h2 {    margin: 0;    font-size: var(--t2);  }
  .columns {    display: grid;    grid-template-columns: minmax(0, 1fr) 240px;    gap: var(--s2);    align-items: start;    margin-bottom: var(--s2);  }
  @media (max-width: 1000px) {    .columns {      grid-template-columns: minmax(0, 1fr);    }  }
  .columns.alone {    grid-template-columns: minmax(0, 1fr);  }
  .partfilter {    margin-bottom: var(--s1);  }
  .columns .zone {    margin-bottom: 0;  }
  .scope {    display: flex;    flex-wrap: wrap;    gap: var(--s1) var(--s4);    align-items: flex-end;    margin-bottom: var(--s2);  }
  .reader {    display: flex;    align-items: flex-start;    gap: var(--s1);  }
  .reader button {    display: flex;    flex: 1;    min-width: 0;    align-items: flex-start;    gap: var(--s2);    padding: var(--s1) var(--s1);    border: 1px solid transparent;    border-radius: var(--r1);    background: none;    color: var(--text);    font-weight: 400;    text-align: left;  }
  .reader button:hover {    background: var(--layer);  }
  .reader button[aria-pressed='true'] {    border-color: var(--border-strong);    background: var(--layer);  }
  .dot {    flex: none;    width: 0.62rem;    height: 0.62rem;    margin-top: var(--s1);    border-radius: 50%;  }
  /* The dot is the colour of the group; its state is said in words, in colour. */  .late .word {    color: var(--warn-ink);  }
  .stopped .word {    color: var(--bad-ink);    font-weight: 500;  }
  .who {    display: grid;    min-width: 0;  }
  .name {    font-size: var(--t1);    font-weight: 500;    overflow-wrap: anywhere;  }
  .facts {    font-size: var(--t1);    color: var(--muted);    font-variant-numeric: tabular-nums;  }
  .open {    display: inline-flex;    align-items: center;    gap: var(--s1);    padding: var(--s1) var(--s1);    color: var(--muted);  }
  .locked {    display: flex;    align-items: center;    gap: var(--s2);    margin: 0;    padding: var(--s3) var(--s3);    color: var(--muted);  }
  .note {    color: var(--warn-ink);  }
  .filternote {    margin: 0 0 var(--s1);    font-size: var(--t1);  }
  .fieldnote {    margin: 0 0 var(--s1);    font-size: var(--t1);    color: var(--menu-ink, var(--warn-ink));  }
  .banner.mask {    margin: 0 0 var(--s2);    padding: var(--s1) var(--s2);    border-color: var(--accent-ring);    background: color-mix(in srgb, var(--accent) 7%, var(--surface));    font-size: var(--t1);    font-weight: 600;  }
  .banner.mask.foot {    margin: var(--s2) 0 0;  }
  .small {    font-size: var(--t1);  }
  .why {    margin: 0 0 var(--s1);    font-size: var(--t1);    font-weight: 500;  }
  .fold {    margin: var(--s2) 0;    padding: var(--s1) var(--s3);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--surface);  }
  .fold summary {    cursor: pointer;    font-size: var(--t1);    font-weight: 600;  }
  .fold .reads {    margin: var(--s1) 0 0;  }
  .audit {    margin: var(--s2) 0 0;    font-size: var(--t1);  }
  button.link {    padding: 0;    border: 0;    background: none;    color: var(--accent);    font-family: inherit;    font-size: inherit;    line-height: inherit;    cursor: pointer;  }
  button.link:hover {    text-decoration: underline;  }
</style>
