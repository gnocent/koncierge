<script lang="ts">
  // The form of a reading: where to read (one partition, or every one; an offset, dates or around an offset), what to
  // keep (the five filters), how many, and the buttons Read and Export. It writes the address; what reads is the screen.
  import { onMount, tick, untrack } from 'svelte';
  import { api, type KeyFormat, type ValueFormat } from '../../lib/api';
  import { messagesJob, type Format } from '../../lib/export';
  import { dateTime, num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { local, localMoment } from '../../lib/localDate';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { recalled, remember } from '../../lib/messages/recall';
  import { CAPS, LASTS, MAX_LAST_PARTITIONS, go, spanMs, type Address, type Mode } from '../../lib/messages/address';
  import { spanText, type Jump } from '../../lib/messages/jump';
  import { takeFilterBlocks } from '../../lib/messages/fromValue';
  import { newBlock } from '../../lib/messages/where';
  import { LIMITS, fault, fromParams, readable, sameParams, toParams, type Blocks as FilterSet, type Params } from '../../lib/messages/where';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ExportButton from '../ExportButton.svelte';
  import PartitionPicker from '../PartitionPicker.svelte';
  import FilterBuilder from './FilterBuilder.svelte';
  import { formatOf, keptKeyFormat } from '../../lib/messages/keyFormat';
  import ReadCost from './ReadCost.svelte';
  import JumpBox from './JumpBox.svelte';
  import ReadModes from './ReadModes.svelte';

  let {
    cluster,
    name,
    addr,
    ids,
    failedSet,
    masked,
    onread,
    ontail,
    past = false,
    offexport = $bindable(),
  }: {
    cluster: string;
    name: string;
    addr: Address;
    /** The partitions of the topic. */
    ids: number[];
    /** The partitions that the last reading could not read. */
    failedSet: Set<number>;
    /** The rules hide something of this topic for this account: an export says so. */
    masked: boolean;
    /** The form wrote the address: read what it says. */
    /** `span`: the duration (« depuis 24 h ») the window was made from, which the address no longer says once it holds the date it came to. */
    onread: (span?: string) => void;
    /** The form wrote the address for a follow: start it. */
    ontail: () => void;
    /** The strip is at a past date: nothing is written there that could be followed. */
    past?: boolean;
    /** Why the Export button is off (none when it is on): the result offers the same export, and says the same. */
    offexport?: string | undefined;
  } = $props();

  // A partition that « Aller à » named waits here, not in the address (a partition and an offset there would read): « Lire » writes it.
  let pendingPart = $state<number | undefined>(undefined);
  $effect(() => {
    void [addr.partition, addr.everyPart];
    untrack(() => (pendingPart = undefined));
  });
  const partition = $derived(pendingPart ?? addr.partition);
  const everyPart = $derived(addr.everyPart && pendingPart === undefined);
  // Nothing chosen reads every partition: « Toutes » is taken from the start.
  const wide = $derived(everyPart || partition === undefined);
  const last = $derived(addr.last);
  const offset = $derived(addr.offset);
  const from = $derived(addr.from);
  const until = $derived(addr.until);
  // A duration that « Aller à » understood waits here as well, until the address says another.
  let jumpSpan = $state<string | undefined>(undefined);
  const fromSpan = $derived(jumpSpan ?? addr.fromSpan);
  const untilOffset = $derived(addr.untilOffset);
  const around = $derived(addr.around);
  const aroundBefore = $derived(addr.aroundBefore);
  const aroundAfter = $derived(addr.aroundAfter);
  const key = $derived(addr.key);
  const value = $derived(addr.value);
  const group = $derived(addr.group);
  const header = $derived(addr.header);
  const field = $derived(addr.field);
  const decoded = $derived(addr.decoded);
  const where = $derived(addr.where);
  const limit = $derived(addr.limit);

  // --- the export of the reading -------------------------------------------------------------
  // What is exported is the reading in the address (the one the Read button made), whole, to the cap of the server.
  const EXPORT_CAP = 10_000;
  const exportFilters = $derived({ key, value, header, field, decoded, where, key_as: addr.keyAs || undefined, value_as: addr.valueAs || undefined, last, around, before: around === undefined ? undefined : aroundBefore, after: around === undefined ? undefined : aroundAfter, until_offset: untilOffset });
  // What is exported is the reading of the address: while a field of the form says another, the button is off and says to read first.
  let formEl = $state<HTMLFormElement | undefined>(undefined);
  let typed = $state(0);
  $effect(() => {
    // The address moved (a reading was made, a link was followed): the fields say it again once the form has taken it.
    void exportFilters;
    void offset;
    void around;
    void last;
    void from;
    void until;
    untrack(() => void tick().then(() => typed++));
  });
  const differs = $derived.by(() => {
    void typed;
    void [fromText, untilText, aroundText];
    if (!formEl) return false;
    const f = new FormData(formEl);
    const text = (k: string) => String(f.get(k) ?? '').trim();
    const digits = (k: string) => text(k).replace(/\D/g, '');
    // The blocks say what the address says, or the reading is another.
    if (hasFault || !sameParams(toParams(blocks), addrParams)) return true;
    if (spot === 'last') return lastN !== last;
    if (spot === 'around') return digits('around') !== String(around ?? '') || (digits('before') || String(aroundBefore)) !== String(aroundBefore) || (digits('after') || String(aroundAfter)) !== String(aroundAfter);
    if (spot === 'dates') return spanned || fromText !== fieldOf(from) || untilText !== fieldOf(until);
    return digits('offset') !== String(offset ?? '') || digits('until_offset') !== String(untilOffset ?? '');
  });
  /** Why the Export button is off, when it is: on « Toutes » it reads one partition; with fields that are not the reading's it exports another. */
  const exportOff = $derived(wide ? t('messages.exportAll') : differs ? t('messages.exportDiffers') : undefined);
  $effect(() => {
    offexport = exportOff;
  });
  const exportScope = $derived.by(() => {
    if (partition === undefined) return '';
    if (around !== undefined) return `${t('export.scope.partition', { p: partition })} · ${t('export.scope.around', { offset: num(around), before: num(aroundBefore), after: num(aroundAfter) })}`;
    const start = from !== undefined ? dateTime(from, true) : offset !== undefined ? t('export.scope.offset', { offset: num(offset) }) : t('export.scope.start');
    const end = until !== undefined ? dateTime(until, true) : untilOffset !== undefined ? t('export.scope.untilOffset', { offset: num(untilOffset) }) : t('export.scope.end');
    return `${t('export.scope.partition', { p: partition })} · ${start} → ${end}`;
  });
  function exportJob(format: Format, to: number) {
    const [c, n, p, o, f, u, k, v, h, fl, dc, wh] = [cluster, name, partition ?? 0, offset, from, until, key, value, header, field, decoded, where];
    const [ar, bf, af, uo, la] = [around, aroundBefore, aroundAfter, untilOffset, last];
    // How the keys and the values were read is part of the reading: the file holds them as the screen showed them.
    const [ka, va] = [(addr.keyAs || undefined) as KeyFormat | undefined, (addr.valueAs || undefined) as ValueFormat | undefined];
    // The reading around an offset is the window of its own: nothing else is asked with it.
    const place = la !== undefined ? { last: la } : ar === undefined ? { offset: o, from: f, until: u, until_offset: uo } : { around: ar, before: bf, after: af };
    const facts = [...(masked ? [t('export.masked')] : []), t('export.audited')];
    return messagesJob({
      cluster: c,
      view: `${n}-p${p}`,
      at: to,
      filters: { partition: p, ...place, key: k, value: v, header: h, field: fl, decoded: dc, where: wh, key_as: ka, value_as: va },
      format: format === 'json' ? 'json' : 'csv',
      read: (signal) => api.messagesExport(c, n, { partition: p, ...place, key: k || undefined, value: v || undefined, header: h || undefined, field: fl || undefined, decoded: dc || undefined, where: wh || undefined, key_as: ka, value_as: va }, signal),
      facts,
    });
  }

  // A partition picked is in the address and the path, and waits for « Lire »; none is ever picked silently.
  // Coming from « Toutes », the dates stay: they are what that reading was.
  const pick = (list: number[]) => list.length && (wide ? go(list[0], undefined, { from: from ?? null, until: until ?? null, last: last ?? null }) : go(list[0], undefined, { last: last ?? null }));

  // --- what to read: the last messages, from a date, or at an offset ------------------------------------
  // The address says which one a reading was made in; the person's click says which one the next is. Every partition
  // has no offsets to speak of: « Les derniers » is where it starts, and « Depuis une date » the other.
  type Spot = 'last' | 'offset' | 'dates' | 'around' | 'tail';
  const spotOfAddress = $derived<Spot | undefined>(
    addr.tail ? 'tail' : last !== undefined ? 'last' : around !== undefined ? 'around' : from !== undefined || fromSpan !== undefined || until !== undefined ? 'dates' : offset !== undefined || untilOffset !== undefined ? 'offset' : undefined,
  );
  let chosen = $state<Spot | undefined>(undefined);
  $effect(() => {
    const s = spotOfAddress;
    if (s) untrack(() => (chosen = s));
  });
  // A partition alone reads forward from its start, as it always did; nothing or every partition, the last messages.
  // A topic of more partitions than a reading of the last ones goes over (the server's 1,000) has « Les derniers » shut on « Toutes »: dates are left.
  const tooMany = $derived(wide && ids.length > MAX_LAST_PARTITIONS);
  const spot = $derived<Spot>(wide ? (chosen === 'tail' ? 'tail' : chosen === 'dates' || tooMany ? 'dates' : 'last') : (chosen ?? 'offset'));
  const mode = $derived<Mode>(spot === 'last' ? 'last' : spot === 'dates' ? 'date' : spot === 'tail' ? 'tail' : 'offset');
  /** Why a mode is shut, when it is: an offset names a message on one partition only; the last ones of too many partitions are not read. */
  const shut = (m: Mode) => (wide && m === 'offset' ? t('messages.spot.locked') : past && m === 'tail' ? t('messages.tailPast') : tooMany && m === 'last' ? t('messages.lastTooMany', { max: num(MAX_LAST_PARTITIONS) }) : undefined);
  function pickMode(m: Mode) {
    if (shut(m)) return;
    chosen = m === 'last' ? 'last' : m === 'date' ? 'dates' : m === 'tail' ? 'tail' : chosen === 'around' ? 'around' : 'offset';
  }
  // The N of « Les derniers »: 100 unless the address says another.
  let lastN = $state<number>(100);
  $effect(() => {
    if (last !== undefined) lastN = last;
  });
  const lasts = $derived<Choice<number>[]>(LASTS.map((c) => ({ value: c, text: num(c) })));
  // How N is shared, said before the reading: by what each partition holds, so no figure is told before it is read.
  const shared = $derived.by(() => {
    if (!wide || !ids.length) return t('messages.lastOne');
    if (ids.length > lastN) return t('messages.lastSharedMany', { parts: num(ids.length), n: num(lastN) });
    return t('messages.lastShared', { parts: tn('messages.partsOf', ids.length) });
  });

  // --- the window of dates ------------------------------------------------------------------------
  // The fields are on the clock of the zone chosen (the browser's, or UTC). A block fills both and reads; touching a field takes the block off.
  type Window = 'hour' | 'today' | 'yesterday';
  const WINDOWS: Window[] = ['hour', 'today', 'yesterday'];
  const windows = $derived<Choice<Window>[]>(WINDOWS.map((w) => ({ value: w, text: t(`messages.window.${w}` as Key) })));
  const subs = $derived<Choice<'around' | 'from'>[]>([
    { value: 'around', text: t('messages.sub.around') },
    { value: 'from', text: t('messages.sub.from') },
  ]);
  const caps = $derived<Choice<number>[]>(CAPS.map((c, i) => ({ value: c, text: num(c), tag: i === 0 ? t('messages.capUnit') : undefined })));
  const fieldOf = (ms: number | undefined) => (ms === undefined ? '' : local(ms));
  // The clock of the fields, said beside them: the browser's with its zone name, or UTC.
  const clock = $derived(prefs.zone === 'utc' ? t('messages.clockUtc') : t('messages.clockLocal', { zone: Intl.DateTimeFormat().resolvedOptions().timeZone }));
  // --- the filters, as blocks -------------------------------------------------------------------
  // The blocks are the form's; the address says them as the five older parameters and `where`. A move of the address that is not
  // the one the blocks wrote fills them again.
  const addrParams = $derived<Params>({ key, value, header, field, decoded, where });
  let blocks = $state<FilterSet>({ and: [], or: [] });
  $effect(() => {
    const p = addrParams;
    untrack(() => {
      if (!sameParams(toParams(readable(blocks)), p)) blocks = fromParams(p);
    });
  });
  // The filters read before, newest first, of this account on this topic (see lib/messages/recall): the up arrow in a field recalls the one before,
  // the down arrow the one after.
  const user = $derived(session.info?.user ?? '');
  let back = -1;
  let draft: FilterSet | undefined;
  function recallFilters(e: KeyboardEvent) {
    if ((e.key !== 'ArrowUp' && e.key !== 'ArrowDown') || !(e.target instanceof HTMLInputElement)) return;
    const list = recalled(user, cluster, name);
    const next = back + (e.key === 'ArrowUp' ? 1 : -1);
    if (next >= list.length || next < -1) return;
    e.preventDefault();
    if (back === -1) draft = blocks;
    back = next;
    blocks = next === -1 ? (draft ?? { and: [], or: [] }) : fromParams(list[next]);
  }
  // « Filtrer sur » from an unfolded message: the block joins the others and waits for « Lire ».
  onMount(() =>
    takeFilterBlocks((b) => {
      const same = (x: (typeof b)) => x.on === b.on && x.op === b.op && x.name === b.name && x.value === b.value;
      if (blocks.and.some(same)) return true;
      if (blocks.and.length >= LIMITS.and) return false;
      blocks = { ...blocks, and: [...blocks.and, b] };
      return true;
    }),
  );
  const hasFault = $derived([...blocks.and, ...blocks.or].some((b) => !!fault(b)));
  let fromText = $state('');
  let untilText = $state('');
  let aroundText = $state('');
  // A duration back from now (`from=-PT15M`) is the start until the field is touched: it is counted at « Lire », not before.
  let spanTaken = $state(true);
  const spanned = $derived(fromSpan !== undefined && (jumpSpan !== undefined || spanTaken) && spanMs(fromSpan) !== undefined);
  $effect(() => {
    fromText = fieldOf(from);
    untilText = fieldOf(until);
    spanTaken = addr.fromSpan !== undefined;
    untrack(() => (jumpSpan = undefined));
  });
  $effect(() => {
    aroundText = around === undefined ? '' : String(around);
  });
  let taken = $state<{ window: Window; from: string; until: string } | undefined>(undefined);
  // The block stays while the fields are the ones it filled and the zone of dates is the one in use: a click on the strip or a link moves them.
  const shown = $derived(spot === 'dates' && taken && taken.from === fromText && taken.until === untilText ? taken.window : null);

  function bounds(w: Window, now = Date.now()): [number, number] {
    const d = new Date(now);
    const midnight = (n: number) =>
      prefs.zone === 'utc' ? Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate() + n) : new Date(d.getFullYear(), d.getMonth(), d.getDate() + n).getTime();
    if (w === 'hour') {
      const end = Math.floor(now / 1000) * 1000;
      return [end - 3_600_000, end];
    }
    return w === 'today' ? [midnight(0), midnight(1)] : [midnight(-1), midnight(0)];
  }

  function takeWindow(w: Window) {
    const [a, b] = bounds(w);
    fromText = local(a);
    untilText = local(b);
    taken = { window: w, from: fromText, until: untilText };
    chosen = 'dates';
    if (wide) router.set({ partition: 'all', from: a, until: b, cursor: null, last: null, tail: null, wait: null }, false);
    else go(partition as number, undefined, { from: a, until: b });
  }

  // « Toutes » shuts the offsets: what was chosen there becomes « Les derniers »; a window of dates stays.
  function pickAll() {
    if (chosen === 'offset' || chosen === 'around') chosen = 'last';
    router.set({ partition: 'all', offset: null, until_offset: null, around: null, before: null, after: null, cursor: null, last: chosen === 'last' ? lastN : (last ?? null) }, false);
  }

  // The format that the keys are read in (the address, or what this browser kept for the topic): the cost of an exact key depends on it.
  const keyAs = $derived(router.query.has('key_as') ? formatOf(router.query.get('key_as')) : keptKeyFormat(cluster, name));
  // The partition that an exact key is on: chosen, the reading goes to that one only (and waits for « Lire »).
  const readKeyPartition = (p: number) => router.set({ partition: p, cursor: null }, false);

  // What the form would read, as the estimate of its cost asks it: the fields as they are typed, before « Lire ».
  const costAsk = $derived.by(() => {
    void typed;
    const f = formEl ? new FormData(formEl) : undefined;
    const text = (k: string) => String(f?.get(k) ?? '').trim();
    const digits = (k: string) => text(k).replace(/\D/g, '');
    const p = toParams(readable(blocks));
    const filters = { key: p.key || undefined, value: p.value || undefined, header: p.header || undefined, field: p.field || undefined, decoded: p.decoded || undefined, where: p.where || undefined, key_as: keyAs || undefined };
    const part: number | 'all' = wide ? 'all' : (partition as number);
    if (spot === 'last') return { mode: 'last' as const, partition: part, last: lastN, ...filters };
    if (spot === 'tail') return { mode: 'tail' as const, partition: part, ...filters };
    if (spot === 'dates') {
      if (!Number.isFinite(date)) return undefined;
      return { mode: 'date' as const, partition: part, from: bound(fromText, from, date), until: Number.isFinite(end) ? bound(untilText, until, end) : undefined, limit, ...filters };
    }
    if (wide) return undefined;
    if (spot === 'around') {
      if (!digits('around')) return undefined;
      return { mode: 'around' as const, partition: part, around: Number(digits('around')), before: digits('before') ? Number(digits('before')) : aroundBefore, after: digits('after') ? Number(digits('after')) : aroundAfter, limit, ...filters };
    }
    return { mode: 'from_offset' as const, partition: part, offset: digits('offset') ? Number(digits('offset')) : undefined, limit, ...filters };
  });

  // The start of the window: the duration counted from now (at « Lire » it is counted again), or the date of the field.
  const startNow = () => (spanned ? Date.now() - (spanMs(fromSpan) as number) : localMoment(fromText).ms);
  const date = $derived(spanned ? startNow() : localMoment(fromText).ms);
  const end = $derived(localMoment(untilText).ms);
  // A bound that was not touched keeps the precision of the address: the fields show whole seconds, the address may hold milliseconds.
  const bound = (text: string, ms: number | undefined, typed: number) => (ms !== undefined && text === fieldOf(ms) ? ms : typed);
  // Why Read cannot go yet, when it cannot.
  const readOff = $derived(hasFault ? t('messages.fb.readOff') : wide && spot === 'dates' && !Number.isFinite(date) ? t('messages.allNeedsFrom') : spot === 'around' && !aroundText.replace(/\D/g, '') ? t('messages.aroundNeedsCentre') : undefined);
  // The button says what it reads.
  const readLabel = $derived(
    spot === 'tail'
      ? t('messages.read.tail')
      : spot === 'last'
      ? t('messages.read.last', { n: num(lastN) })
      : spot === 'dates' && Number.isFinite(date)
        ? t('messages.read.date', { date: dateTime(date, true) })
        : spot === 'around' && aroundText.replace(/\D/g, '')
          ? t('messages.read.around', { offset: num(Number(aroundText.replace(/\D/g, ''))) })
          : t('messages.read'),
  );

  // « Aller à »: what it understood goes to the fields of the form, and the form reads it as it would at « Lire ».
  async function jumpTo(j: Jump) {
    if (j.kind === 'around') {
      pendingPart = j.partition;
      chosen = 'around';
      aroundText = String(j.offset);
    } else if (j.kind === 'date') {
      jumpSpan = undefined;
      spanTaken = false;
      chosen = 'dates';
      fromText = local(j.ms);
      untilText = '';
      taken = undefined;
    } else if (j.kind === 'span') {
      jumpSpan = j.span;
      chosen = 'dates';
      fromText = '';
      untilText = '';
      taken = undefined;
    } else if (j.kind === 'text') {
      const has = blocks.and.some((b) => b.on === 'value' && b.op === 'contains' && b.value === j.text);
      // The filter that is not in the form is not read: the answer would not be the one asked.
      if (!has && blocks.and.length >= LIMITS.and) return;
      if (!has) blocks = { ...blocks, and: [...blocks.and, { ...newBlock('value'), value: j.text }] };
    } else return;
    await tick();
    formEl?.requestSubmit();
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (readOff) return;
    const f = new FormData(e.currentTarget as HTMLFormElement);
    const text = (k: string) => String(f.get(k) ?? '').trim();
    // An offset is its digits: what else is typed there is left out.
    const digits = (k: string) => text(k).replace(/\D/g, '') || null;
    const count = (k: string, by: number) => {
      const n = digits(k);
      return n && Number(n) !== by ? n : null;
    };
    // One zone is read, and the others' fields are left out of the address (they keep what was typed in them, for a return).
    const where: Record<string, string | number | null> =
      spot === 'tail'
        ? { offset: null, until_offset: null, from: null, until: null, around: null, before: null, after: null, last: null, tail: 1 }
        : spot === 'last'
        ? { offset: null, until_offset: null, from: null, until: null, around: null, before: null, after: null, last: lastN, tail: null }
        : spot === 'around'
          ? { offset: null, until_offset: null, from: null, until: null, around: digits('around'), before: count('before', 10), after: count('after', 40), last: null, tail: null }
          : spot === 'dates'
            ? { offset: null, until_offset: null, from: spanned ? Math.floor(startNow() / 1000) * 1000 : Number.isFinite(date) ? bound(fromText, from, date) : null, until: Number.isFinite(end) ? bound(untilText, until, end) : null, around: null, before: null, after: null, last: null, tail: null }
            : { offset: digits('offset'), until_offset: digits('until_offset'), from: null, until: null, around: null, before: null, after: null, last: null, tail: null };
    const span = spot === 'dates' && spanned ? fromSpan : undefined;
    const p = toParams(blocks);
    remember(user, cluster, name, p);
    back = -1;
    router.set(
      {
        partition: wide ? 'all' : partition,
        cursor: null,
        ...where,
        key: p.key || null,
        value: p.value || null,
        header: p.header || null,
        field: p.field || null,
        decoded: p.decoded || null,
        where: p.where || null,
        wait: null,
      },
      false,
    );
    if (spot === 'tail') void tick().then(ontail);
    else onread(span);
  }
</script>

      {#snippet capBlocks()}
        <Blocks label={t('messages.cap')} name="messages-cap" choices={caps} value={limit} onchange={(c) => router.set({ limit: c === CAPS[0] ? null : c }, false)} note={t('messages.capBytes')} />
      {/snippet}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <form class="position" bind:this={formEl} onsubmit={submit} oninput={() => (typed++, (back = -1))} onkeydown={(e) => e.ctrlKey && e.key === 'Enter' && (e.preventDefault(), formEl?.requestSubmit())} data-testid="messages-form">
        <div class="row1">
          <PartitionPicker
            {ids}
            picked={partition === undefined ? [] : [partition]}
            single
            title={t('messages.parts')}
            hint={t('messages.partsHint')}
            name="messages-partition"
            onchange={pick}
            all={wide}
            onall={pickAll}
            marked={failedSet.size ? failedSet : undefined}
            markWord={t('messages.failedMark')}
          />
          <JumpBox {ids} {partition} onjump={jumpTo} />
        </div>
        <div class="where">
          <span class="frm-lbl"><b>{t('messages.how')}</b> {t('messages.howHint')}</span>
          <ReadModes {mode} {shut} onpick={pickMode} />
          {#if mode === 'last'}
            <div class="body" data-testid="messages-body-last">
              <Blocks label={t('messages.lastCount')} name="messages-last" choices={lasts} value={lastN} onchange={(n) => (lastN = n)} />
              <p class="muted small" data-testid="messages-last-share">{shared}</p>
              <ReadCost {cluster} {name} ask={costAsk} onkeypartition={readKeyPartition} />
            </div>
          {:else if mode === 'date'}
            <div class="body" data-testid="messages-body-date">
              <Blocks bare label={t('messages.window')} name="messages-window" choices={windows} value={shown} onchange={takeWindow} />
              <div class="two">
                <label>{t('messages.from')}<input type="datetime-local" step="1" bind:value={fromText} oninput={() => ((taken = undefined), (spanTaken = false), (jumpSpan = undefined))} data-testid="messages-from" /></label>
                <label><span>{t('messages.until')} <span class="small">{t('messages.untilExcl')}</span></span><input type="datetime-local" step="1" bind:value={untilText} oninput={() => (taken = undefined)} data-testid="messages-until" /></label>
              </div>
              {#if spanned}<p class="small" data-testid="messages-span">{t('messages.span', { span: spanText(fromSpan as string) })}{past ? ` ${t('messages.spanPast')}` : ''}</p>{/if}
              <p class="muted small zonenote" data-testid="messages-zone">{t('messages.windowZone', { clock })}</p>
              {@render capBlocks()}
              <ReadCost {cluster} {name} ask={costAsk} onkeypartition={readKeyPartition} />
            </div>
          {:else if mode === 'tail'}
            <div class="body" data-testid="messages-body-tail">
              <p class="muted small">{t('messages.tailSays')}</p>
              {#if wide && ids.length > 1}<p class="muted small" data-testid="messages-tail-all">{t('messages.tailAll')}</p>{/if}
              <ReadCost {cluster} {name} ask={costAsk} parts={ids.length} onkeypartition={readKeyPartition} />
            </div>
          {:else}
            <div class="body" data-testid="messages-body-offset">
              <Blocks bare label={t('messages.how.offset')} name="messages-sub" choices={subs} value={spot === 'around' ? 'around' : 'from'} onchange={(v) => (chosen = v === 'around' ? 'around' : 'offset')} />
              {#if spot === 'offset'}{@render capBlocks()}{/if}
              <ReadCost {cluster} {name} ask={costAsk} onkeypartition={readKeyPartition} />
              <div class="spots">
                <!-- A click or a focus in a zone takes it. -->
                <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
                <div class="spot" class:on={spot === 'around'} onfocusin={() => (chosen = 'around')} onclick={() => (chosen = 'around')} data-testid="messages-spot-around-box">
                  <p class="says" title={t('messages.spot.aroundSays')}>{t('messages.spot.aroundSays')}</p>
                  <div class="fields">
                    <label>{t('messages.aroundCentre')}<input name="around" type="text" inputmode="numeric" pattern="[0-9]*" autocomplete="off" placeholder={t('messages.spot.aroundPh')} bind:value={aroundText} data-testid="messages-around" /></label>
                    <div class="two">
                      <label class="count">{t('messages.aroundBefore')}<input name="before" type="text" inputmode="numeric" pattern="[0-9]*" autocomplete="off" value={aroundBefore} data-testid="messages-before" /></label>
                      <label class="count">{t('messages.aroundAfter')}<input name="after" type="text" inputmode="numeric" pattern="[0-9]*" autocomplete="off" value={aroundAfter} data-testid="messages-after" /></label>
                      <span class="muted small" title={t('messages.aroundHelp')}>{t('messages.aroundHelp')}</span>
                    </div>
                  </div>
                </div>
                <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
                <div class="spot" class:on={spot === 'offset'} onfocusin={() => (chosen = 'offset')} onclick={() => (chosen = 'offset')} data-testid="messages-spot-offset-box">
                  <p class="says" title={t('messages.spot.offsetSays')}>{t('messages.spot.offsetSays')}</p>
                  <div class="fields">
                    <label>{t('messages.spot.offsetFrom')}<input name="offset" type="text" inputmode="numeric" pattern="[0-9]*" autocomplete="off" placeholder={t('messages.spot.offsetFromPh')} value={offset ?? ''} oninput={() => (taken = undefined)} data-testid="messages-offset" /></label>
                    <label><span>{t('messages.spot.offsetTo')} <span class="small">{t('messages.spot.offsetToNote')}</span></span><input name="until_offset" type="text" inputmode="numeric" pattern="[0-9]*" autocomplete="off" placeholder={t('messages.spot.offsetToPh')} value={untilOffset ?? ''} data-testid="messages-until-offset" /></label>
                    <p class="muted small" title={t('messages.spot.offsetFromHelp')}>{t('messages.spot.offsetFromHelp')}</p>
                  </div>
                </div>
              </div>
            </div>
          {/if}
        </div>
        {#if around !== undefined && group}
          <p class="muted small zonenote" data-testid="messages-around-from">{t('messages.aroundFrom', { group, offset: num(around), p: partition ?? '?' })}</p>
        {/if}
        <!-- The arrows in a field of the filters go through the filters read before: the keyboard of the one who repeats a search. -->
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="tail">
        <div class="fb" onkeydown={recallFilters}>
          <FilterBuilder {blocks} onchange={(b) => (blocks = b)} exportOff={exportOff} onexport={() => formEl?.querySelector<HTMLElement>('[data-testid="export-button"]')?.focus()} />
        </div>
        <div class="frow">
          <button type="submit" class="read" disabled={!!readOff} title={readOff} data-testid="messages-read">{readLabel}</button>
          <ExportButton
            {cluster}
            view={`${name}-p${partition ?? 0}`}
            title={t('export.title.messages')}
            at={undefined}
            filters={exportFilters}
            scope={exportScope}
            off={exportOff}
            formats={[{ id: 'csv' }, { id: 'json' }]}
            start={exportJob}
            rows={{ label: t('export.messages'), text: () => t('export.upTo', { n: num(EXPORT_CAP) }) }}
            what={t('export.what.messages')}
          />
        </div>
        </div>
      </form>

<style>
  .position {    display: grid;    grid-template-columns: minmax(0, 1fr);    gap: var(--s1);    margin-bottom: var(--s2);  }
  /* The partitions, and the cap of the reading on the same line (under it below 900 px). */  .row1 {    display: grid;    grid-template-columns: minmax(0, 1fr) minmax(0, 26rem);    gap: var(--s2) var(--s5);    align-items: end;  }
  @media (max-width: 900px) {    .row1 {      grid-template-columns: minmax(0, 1fr);    }  }
  .tail {    display: flex;    flex-wrap: wrap;    align-items: flex-start;    gap: var(--s1) var(--s3);  }
  .fb {    flex: 1 1 30rem;    min-width: 0;  }
  .body > :global(.cost) {    flex: 100 1 18rem;    min-width: 0;  }
  .spot label {    display: flex;    align-items: center;    gap: var(--s1);  }
  .spot label input {    flex: 1 1 5rem;    min-width: 0;  }
  .spot .says,  .spot .fields > p,  .two > span.muted {    white-space: nowrap;    overflow: hidden;    text-overflow: ellipsis;    min-width: 0;  }
  .where {    min-width: 0;    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);  }
  .where > .body {    flex: 1 1 100%;    min-width: 0;  }
  .where > :global(.modes) {    flex: 1 1 40rem;    min-width: 0;  }
  .frm-lbl {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1);    font-size: var(--t1);    color: var(--muted);  }
  .frm-lbl b {    color: var(--text);    font-size: var(--t1);  }
  /* The body of the mode taken: its fields stay in one box; at an offset, the two ways to place it are side by side, the one in use in relief. */
  .body {    display: flex;    flex-wrap: wrap;    align-items: flex-end;    gap: var(--s1) var(--s3);    padding: var(--s1) var(--s2);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--surface);  }
  .body .small {    margin: 0;  }
  .two {    display: flex;    flex: 1 1 16rem;    flex-wrap: wrap;    align-items: flex-end;    gap: var(--s1) var(--s2);  }
  .two label {    flex: 1 1 8rem;    min-width: 0;  }
  .two label.count {    flex: 0 0 5rem;  }
  .spots {    flex: 1 1 100%;    display: grid;    grid-template-columns: repeat(2, minmax(0, 1fr));    gap: var(--s2);    align-items: stretch;  }
  @media (max-width: 900px) {    .spots {      grid-template-columns: minmax(0, 1fr);    }  }
  .spot {    display: flex;    flex-direction: row;    flex-wrap: wrap;    align-items: center;    gap: var(--s1);    min-width: 0;    padding: var(--s1) var(--s2);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--layer);    cursor: pointer;  }
  .spot.on {    border-color: var(--pick-border);    background: var(--surface);    box-shadow: 0 0 0 2px var(--accent-ring);    cursor: auto;  }
  .spot .says {    flex: 0 0 8rem;    margin: 0;    font-size: var(--t1);    color: var(--muted);  }
  .spot.on .says {    color: var(--text);  }
  .spot:not(.on) .fields {    opacity: 0.62;  }
  .fields {    display: flex;    flex-wrap: wrap;    align-items: flex-end;    gap: var(--s1) var(--s2);  }
  .fields > label {    flex: 1 1 12rem;    min-width: 0;  }
  .fields > p {    flex: 1 1 8rem;  }
  .spot .fields {    flex: 1 1 22rem;    min-width: 0;  }
  .frow {    display: flex;    flex-wrap: wrap;    align-items: flex-end;    gap: var(--s1) var(--s2);  }
  .zonenote {    margin: 0;  }
  label {    display: grid;    gap: 0;    font-size: var(--t1);    color: var(--muted);  }
  label input {    font-size: var(--t1);    padding-block: var(--s1);    color: var(--text);  }
  label.count input {    width: 100%;  }
  .read {    font-weight: 500;    padding-block: var(--s1);  }
  .small {    font-size: var(--t1);  }
</style>
