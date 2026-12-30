<script lang="ts">
  import { room } from '../../lib/room';
  // The mails sent: what left, to whom, and what did not arrive. The head figures, the line of the views, the lanes, and at the right the
  // recipient or the mails picked, as they went. Only reads: nothing here sends or changes anything.
  import { untrack, type Snippet } from 'svelte';
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import Blocks from '../../components/Blocks.svelte';
  import Detail from './Detail.svelte';
  import Failure from './Failure.svelte';
  import { failureOf, itemName } from './failure.ts';
  import { restarted } from '../../lib/channels';
  import Lanes from './Lanes.svelte';
  import Table from './Table.svelte';
  import { readAddress, SPANS, type MailSpan } from './address.ts';
  import { MailsData, wholeMails } from './data.svelte';
  import { lanes } from './lanes.ts';
  import { chosenLine, cut, itemsOf, linesByGenre, linesByRecipient, lineName, pageState, type Item, type Line } from './read.ts';
  import { topline } from './top.ts';
  import type { Etat } from '../../lib/frame.svelte';
  import type { MessageSent } from '../../lib/api';
  import { timeOfDay, written } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { exportName, toCSV, toJSON, type Format, type Job } from '../../lib/export';
  import { offsetAt } from '../../lib/localDate';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import type { Tr } from '../../lib/fleetSummary';

  let { titre, volets }: { titre: Snippet; volets: Snippet } = $props();

  const address = $derived(readAddress(router.query));
  const span = $derived(address.span);
  const reading = new MailsData();
  $effect(() => reading.start(span));

  const words = { t: t as Tr['t'], tn: tn as Tr['tn'] };
  const data = $derived(reading.data);
  const page = $derived(data ? pageState(data) : undefined);
  // The server leaves out what the person may not read: the mails of a cluster they do not operate, and those of others that name none.
  const whole = $derived(!!data?.scope?.all && !!session.info?.super);
  const top = $derived(data ? topline(data, span, reading.from, { ...words, num: (n) => written(n), when: timeOfDay }) : undefined);
  const all = $derived(data ? (address.by === 'genre' ? linesByGenre(data) : linesByRecipient(data)) : []);
  const name = (l: Line) => lineName(l, words);

  let filter = $state('');
  const lines = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    return q ? all.filter((l) => name(l).toLowerCase().includes(q) || l.items.some((i) => itemName(i, words.t).toLowerCase().includes(q))) : all;
  });

  let width = $state(0);
  let height = $state(0);
  const geo = $derived(
    data && width
      ? lanes({ lines, by: address.by, width: Math.max(900, width), height: Math.max(300, height - 2), from: reading.from, to: reading.to, offset: (ms) => offsetAt(ms), counted: data.counted_since, unlisted: !data.alerts })
      : undefined,
  );

  // What is picked: one mail, or the mails of a recipient.
  let stack = $state<number[]>([]);
  // The recipient advised on: the first whose sends do not arrive (the lines are ordered, the failing first). One that sends again is no
  // such recipient: what it gave up cannot be retried, and it is said so, once none is down.
  const broken = $derived(data ? linesByRecipient(data).find((l) => failureOf(data, l)) : undefined);
  const again = $derived(!broken && data ? linesByRecipient(data).find((l) => l.tone === 'bad' && restarted(l.channel)) : undefined);
  const line = $derived(chosenLine(all, address, stack.length > 0, broken ?? again));
  const ids = $derived(address.id ? [address.id] : stack.length ? stack : (line?.items.flatMap((i) => (i.mail ? [i.mail.id] : [])) ?? []));
  // Read again when the pick changes, or when the state of one of its mails does.
  const wanted = $derived(ids.map((id) => `${id}:${data?.mails.find((m) => m.id === id)?.state ?? ''}`).join(','));
  let picked = $state<MessageSent[]>([]);
  let unread = $state('');
  $effect(() => {
    void wanted;
    const ctrl = new AbortController();
    untrack(() =>
      wholeMails(ids, reading.from, ctrl.signal).then(
        (m) => ((picked = m.sort((a, b) => b.at - a.at)), (unread = '')),
        (e) => !ctrl.signal.aborted && (unread = e instanceof Error ? e.message : String(e)),
      ),
    );
    return () => ctrl.abort();
  });
  const pickLine = (l: Line) => {
    stack = [];
    router.set({ ch: l.key === address.channel ? null : l.key, id: null });
  };
  const pickMails = (l: Line, items: Item[]) => {
    const n = items.flatMap((i) => (i.mail ? [i.mail.id] : []));
    // A message given up has no text to open: its envelope picks the line and shows its card, even among written mails or when
    // the line is already picked (no toggle).
    if (items.some((i) => i.state === 'lost')) {
      stack = [];
      return router.set({ ch: l.key, id: null });
    }
    if (!n.length) return pickLine(l);
    stack = n.length > 1 ? n : [];
    router.set({ id: n.length === 1 ? n[0] : null, ch: null });
  };

  // The way drawn is that of the recipient picked when it has one, else of the first one failing, else none.
  const own = $derived(data && line?.channel ? failureOf(data, line) : undefined);
  const failed = $derived(own ? line : address.by === 'to' ? broken : undefined);
  const failure = $derived(own ?? (data && failed ? failureOf(data, failed) : undefined));
  const lineFailure = $derived(data && line?.channel ? failureOf(data, line) : undefined);
  // What left over the period, one row for each send, made from the reading on screen.
  const exportRows = () =>
    data
      ? itemsOf(data).map((i) => ({ genre: i.genre, subject: itemName(i, words.t), recipients: i.channels.filter(Boolean).join(' '), first: new Date(i.at).toISOString(), last: new Date(i.last).toISOString(), sent: i.sent, state: i.state }))
      : [];
  const exportJob = (format: Format, at: number): Job => ({
    once: true,
    run: async () => {
      const e = { cluster: 'all', view: 'mails', at, filters: { span }, items: exportRows() };
      const blob = new Blob([format === 'csv' ? toCSV(e) : toJSON(e)], { type: format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' });
      return { name: exportName(e.cluster, e.view, at, format), blob, rows: e.items.length };
    },
  });

  const etat = $derived.by<Etat | undefined>(() => {
    const conseils = [{ texte: '', suite: advice }];
    if (reading.poll.status === 'failed') return { niveau: 'bad', texte: t('compose.sent.failed', { msg: reading.poll.message }), court: t('compose.pill.failed'), conseils };
    const v = top?.verdict;
    if (page === 'reserved') return { niveau: 'mute', texte: '', rien: t('frame.todo.none') };
    return v ? { niveau: v.niveau === 'note' ? 'ok' : v.niveau, texte: v.texte || v.nom, court: v.nom, conseils } : undefined;
  });
  const write = () => router.set({ tab: 'draft', tpl: 'new', id: null, ch: null });
  const spans = $derived((Object.keys(SPANS) as MailSpan[]).map((v) => ({ value: v, text: t(`mlb.span.${v}`) })));
  const keys = $derived.by(() => {
    if (!data || !geo) return [];
    const has = (f: (l: Line) => boolean) => all.some(f);
    return [
      ...(has((l) => l.items.some((i) => i.state === 'late')) ? ['late'] : []),
      ...(has((l) => l.refused > 0) ? ['refused'] : []),
      ...(has((l) => l.lost > 0) ? ['lost'] : []),
      ...(has((l) => l.unsure > 0) ? ['unsure'] : []),
      ...(data.mails.length ? ['mail'] : []),
      ...(data.alerts?.length ? ['alert'] : []),
      ...(geo.rows.some((r) => r.columns?.length) ? [data.alerts ? 'days' : 'alertDays'] : []),
      ...(geo.cells.length ? ['days'] : []),
      ...(geo.uncounted ? ['uncounted'] : []),
    ].filter((k, i, a) => a.indexOf(k) === i);
  });
</script>

{#snippet bar()}
  <ActionBar items={[{ id: 'new', libelle: t('mlb.new'), onclick: write, primaire: true, testid: 'mails-new' }]} />
{/snippet}
{#snippet uncounted()}{t('mlb.counted', { at: timeOfDay(data!.counted_since!) })}{/snippet}
{#snippet foot()}
  <ExportButton cluster="all" view="mails" title={t('mlb.export.title')} at={undefined} filters={{ span }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={async () => exportRows().length} />
{/snippet}
{#snippet advice()}
  <span data-testid="mails-todo">
    {#if broken}{t('mlb.todo.broken')} <b>{name(broken)}</b>{t('mlb.todo.broken.after')}
    {:else if again}{t('mlb.todo.restarted')} <b>{name(again)}</b>{t('mlb.todo.restarted.after')}
    {:else if page === 'empty'}{t('mlb.todo.empty')}
    {:else}{t('mlb.todo.pick')}{/if}
  </span>
{/snippet}
{#snippet side()}
  {#if unread}<p role="alert">{t('compose.sent.failed', { msg: unread })}</p>{/if}
  <Detail {line} name={line ? name(line) : ''} span={t(`mlb.span.${span}`)} failure={lineFailure} {picked} recipients={reading.recipients} short={(col) => !!data && cut(data, address.by, col)} draftOf={(id) => data?.mails.find((m) => m.id === id)?.draft ?? 0} />
{/snippet}

<Screen id="courriers" {titre} {volets} {etat} actions={page === 'reserved' ? undefined : bar} droite={data && page !== 'reserved' ? side : undefined} droiteSansTitre pied={data && page !== 'reserved' ? foot : undefined} tient>
  <div class="page" data-testid="sent">
    {#if reading.poll.status === 'failed'}
      <p class="bad" role="alert" data-testid="sent-failed">
        {t('compose.sent.failed', { msg: reading.poll.message })}
        <button type="button" data-testid="sent-retry" onclick={() => reading.retry()}>{t('compose.draft.retry')}</button>
      </p>
    {/if}
    {#if !data}
      {#if reading.poll.status !== 'failed'}<p class="muted" data-testid="sent-loading">{t('common.loading')}</p>{/if}
    {:else}
      {#if top?.verdict && page !== 'empty'}<div class="gap"><Indicators testid="mails-top" verdict={top.verdict} items={top.items} /></div>{/if}
      {#if page === 'reserved'}
        <Card testid="mails-card" plein><Empty testid="sent-reserved" phrase={t('mlb.reserved')} /></Card>
      {:else}
        <div class="gap">
          <ChoiceLine
            name="mails"
            question={t('mlb.question')}
            axes={[
              { value: 'to', text: t('mlb.by.to') },
              { value: 'genre', text: t('mlb.by.genre') },
            ]}
            axe={address.by}
            onaxe={(v) => router.set({ by: v === 'genre' ? 'genre' : null, ch: null })}
            vues={[
              { forme: 'drawing', id: 'draw', testid: 'mails-view-draw' },
              { forme: 'table', id: 'table', testid: 'mails-view-table' },
            ]}
            vue={address.table ? 'table' : 'draw'}
            onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
          />
        </div>
        <Card testid="mails-card" plein>
          <div class="tools">
            <Blocks label={t('mlb.question')} choices={spans} value={span} onchange={(v) => router.set({ span: v === '7d' ? null : v, id: null })} name="sent-span" bare />
            <input type="search" placeholder={t('mlb.find')} aria-label={t('mlb.find')} bind:value={filter} data-testid="mails-filter" />
          </div>
          {#if data.mails_partial}<p class="muted">{t('mlb.mailsPartial')}</p>{/if}
          {#if data.messages_partial}<p class="muted" data-testid="mails-messages-partial">{t('mlb.messagesPartial')}</p>{/if}
          {#if failure && failed}<Failure {failure} name={name(failed)} webhook={failed.channel?.kind === 'webhook'} text={picked.find((m) => m.id === failure.mail?.id)?.text} />{/if}
          {#if page === 'empty'}
            <Empty testid="sent-empty" picto="mail" phrase={t(whole ? 'mlb.empty' : 'mlb.empty.seen', { span: t(`mlb.span.${span}`) })} action={{ texte: t('mlb.new'), testid: 'sent-empty-new', onclick: write }} exemple={data.counted_since !== undefined && data.counted_since > reading.from ? uncounted : undefined} />
          {:else if address.table}
            <div class="drawing">
              {#if lines.length}
                <Table {lines} by={address.by} {name} short={(col) => cut(data, address.by, col)} channel={line?.key} online={pickLine} />
              {:else}
                <p class="muted">{t('mlb.nomatch')}</p>
              {/if}
            </div>
          {:else}
            <div class="drawing" {@attach room((w, h) => { width = w; height = h; })}>
              {#if geo && lines.length}
                <Lanes {geo} width={Math.max(900, width)} {name} hours={span === '24h'} channel={line?.key} mail={address.id} online={pickLine} onmails={pickMails} short={(col) => cut(data, address.by, col)} />
              {:else if !lines.length}
                <p class="muted">{t('mlb.nomatch')}</p>
              {/if}
            </div>
            <ul class="keys">
              {#each keys as k (k)}<li class={k}><i></i>{t(`mlb.key.${k as 'late'}`)}</li>{/each}
            </ul>
          {/if}
        </Card>
      {/if}
    {/if}
  </div>
</Screen>

<style>
  .page { display: flex; flex-direction: column; flex: 1; min-height: 0; }
  .page > :global(.carte) { flex: 1; }
  .page :global(.carte > .dedans) { display: flex; flex-direction: column; }
  .gap { margin-bottom: var(--s2); }
  .tools { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--s2); padding: var(--s2) var(--s3); }
  .tools input { max-width: 12rem; }
  .drawing { flex: 1; min-height: 20rem; overflow: auto; }
  .keys { display: flex; flex-wrap: wrap; gap: var(--s2) var(--s4); margin: 0; padding: var(--s2) var(--s3); list-style: none; font-size: var(--t1); color: var(--muted); }
  .keys li { display: flex; align-items: center; gap: var(--s1); }
  .keys i { width: 20px; height: 10px; border: 1px solid var(--muted); border-radius: var(--r1); background: color-mix(in srgb, var(--muted) 30%, var(--surface)); }
  .keys .late i { border-color: var(--bad); background: repeating-linear-gradient(45deg, var(--surface) 0 3px, color-mix(in srgb, var(--bad) 55%, var(--surface)) 3px 6px); }
  /* The envelope given up is barred by a red stroke: not to be taken for « refused ». */
  .keys .lost i { border-color: var(--bad); background: linear-gradient(45deg, transparent calc(50% - 1px), var(--bad) calc(50% - 1px) calc(50% + 1px), transparent calc(50% + 1px)), color-mix(in srgb, var(--bad) 9%, var(--surface)); border-radius: var(--r1); }
  .keys .refused i { border-color: var(--bad); background: var(--surface); border-radius: var(--r1); }
  .keys .unsure i { border: 1px dashed var(--warn); background: var(--surface); border-radius: var(--r1); }
  .keys .mail i { border-color: var(--accent); background: var(--surface); border-radius: var(--r1); }
  .keys .uncounted i { border-color: transparent; background: color-mix(in srgb, var(--muted) 14%, var(--surface)); }
</style>
