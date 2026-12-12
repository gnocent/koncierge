<script lang="ts">
  // The tab « Envoyés » (figure 10 of the mock-up): one line per team or channel (the three last served in view, the others folded), one
  // envelope per send laid on the time, a stack with its number where two touch, the alerts of the period behind. A click shows the send as it
  // went. Only the journal as the server gives it is read; nothing here sends or changes anything.
  import { onMount } from 'svelte';
  import Blocks from '../Blocks.svelte';
  import { ApiError, alertsApi, composeApi, type AlertEpisode, type MessageRecipient, type MessageSent } from '../../lib/api';
  import { shortTime, timeOfDay } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { offsetAt } from '../../lib/localDate';
  import { pictos } from '../../lib/pictos';
  import { SHOWN, SPANS, X0, X1, channelName, episodesBehind, marksOf, outcomeOf, placesOf, rowsOf, shorten, stateOf, stillSending, ticksOf, xOf, type Mark, type Span } from '../../lib/sentFrise';

  // The send picked and the recipients are the page's: the detail of a send is drawn in the column on the right.
  let {
    picked = $bindable([]),
    recipients = $bindable([]),
    failure = $bindable(null),
  }: { picked?: MessageSent[]; recipients?: MessageRecipient[]; failure?: { reserved: boolean; msg: string } | null } = $props();

  const ROW = 60;
  const NAME = 22;
  let span = $state<Span>('7d');
  let sends = $state<MessageSent[] | null>(null);
  let episodes = $state<AlertEpisode[]>([]);
  let to = $state(0);
  let folded = $state(true);
  let seq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const from = $derived(to - SPANS[span]);
  const rows = $derived(rowsOf(sends ?? []));
  const shown = $derived(folded ? rows.slice(0, SHOWN) : rows);
  const hidden = $derived(rows.slice(shown.length));
  // The alerts worth drawing (linked to a send or open when one went), their names along the top in as many lanes as they need.
  const behind = $derived(episodesBehind(episodes, sends ?? [], to));
  const word = (e: AlertEpisode) => tk(`alerts.kind.${e.kind}`, {}, e.subject || e.alert);
  const places = $derived(placesOf(behind.map((e) => xOf(e.opened, from, to)), behind.map((e) => word(e).length)));
  const TOP = $derived(12 + 12 * Math.max(1, ...places.map((p) => p.lane + 1)));
  const height = $derived(TOP + Math.max(1, shown.length) * ROW + 36);
  const ticks = $derived(ticksOf(from, to, span, (ms) => offsetAt(ms)));
  const spans = $derived((Object.keys(SPANS) as Span[]).map((v) => ({ value: v, text: t(`compose.sent.span.${v}`) })));
  const name = (ch: string) => channelName(ch, recipients, say);
  const say = (k: string, v?: Record<string, string>) => t(k as Key, v);

  /** `quiet`: a new reading of the same period (a send was going on): what is drawn stays until the answer. */
  async function load(quiet = false) {
    clearTimeout(timer);
    const mine = ++seq;
    if (!quiet) {
      sends = null;
      failure = null;
      picked = [];
    }
    const now = Date.now();
    const since = now - SPANS[span];
    try {
      const [s, e, r] = await Promise.all([
        composeApi.messagesSent(since, 500),
        // The alerts and the names of the teams are the background: a reading that fails leaves the frise without them.
        alertsApi.alertHistory('', since, now).then((h) => h.episodes ?? [], () => [] as AlertEpisode[]),
        composeApi.messageRecipients().then((x) => x.items, () => [] as MessageRecipient[]),
      ]);
      if (mine !== seq) return;
      to = now;
      sends = s.items;
      // The send in hand follows the reading (a send « en cours » turns into what it came to; the mark is pressed by reference).
      picked = picked.map((p) => s.items.find((x) => x.id === p.id) ?? p);
      episodes = e;
      recipients = r;
      // A send still going on is read again, so that the envelope turns into what it came to.
      if (stillSending(s.items)) timer = setTimeout(() => void load(true), 4000);
    } catch (err) {
      if (mine !== seq || quiet) return;
      failure = { reserved: err instanceof ApiError && err.status === 403, msg: err instanceof Error ? err.message : String(err) };
    }
  }
  onMount(() => {
    void load();
    return () => {
      clearTimeout(timer);
      seq++;
    };
  });

  const label = (mk: Mark, row: string) => `${name(row)}, ${timeOfDay(mk.sends[0].at)}, ${t(`compose.state.${stateOf(mk.sends)}`)}${mk.sends.length > 1 ? `, ${t('compose.sent.stack', { n: mk.sends.length })}` : ''}`;
  const pick = (mk: Mark) => {
    picked = [...mk.sends].sort((a, b) => b.at - a.at);
  };
  const tick = (ms: number) => (span === '24h' ? shortTime(ms) : new Intl.DateTimeFormat(prefs.lang, { weekday: 'short', day: 'numeric' }).format(ms));
</script>

<div class="sent" data-testid="sent">
  <Blocks label={t('compose.sent.title')} choices={spans} value={span} onchange={(v) => { span = v; void load(); }} name="sent-span" bare />

  {#if failure}
    <p class="ban {failure.reserved ? 'info' : 'warn'}" role="alert" data-testid={failure.reserved ? 'sent-reserved' : 'sent-failed'}>
      {failure.reserved ? t('compose.sent.reserved') : t('compose.sent.failed', { msg: failure.msg })}
      {#if !failure.reserved}<button type="button" data-testid="sent-retry" onclick={() => load()}>{t('compose.draft.retry')}</button>{/if}
    </p>
  {:else if sends === null}
    <p class="muted" data-testid="sent-loading">{t('common.loading')}</p>
  {:else if sends.length === 0}
    <p class="empty" data-testid="sent-empty">{t('compose.sent.empty')}</p>
  {:else}
    <svg class="frise" viewBox={`0 0 1000 ${height}`} role="group" aria-label={t('compose.sent.title')} data-testid="sent-frise">
      {#each ticks as ms (ms)}
        <path d={`M${xOf(ms, from, to)} ${TOP}V${height - 36}`} stroke="var(--border)" />
        <text class="tk" x={xOf(ms, from, to) + 6} y={height - 18}>{tick(ms)}</text>
      {/each}
      {#each behind as e, i (e.id)}
        {@const a = xOf(e.opened, from, to)}
        <rect class="alert" x={a} y={TOP} width={Math.max(3, xOf(e.closed || to, from, to) - a)} height={height - 36 - TOP} data-testid="sent-alert" data-episode={e.id}><title>{e.subject ? `${word(e)} · ${e.subject}` : word(e)}</title></rect>
        <text class="al" x={places[i].x} y={14 + places[i].lane * 12} text-anchor={places[i].anchor}>{shorten(word(e), 28)}</text>
      {/each}
      {#each shown as row, i (row.channel)}
        {@const y = TOP + i * ROW + 40}
        <g><title>{name(row.channel)}</title><text class="l" x="8" y={y - 4} data-testid="sent-row" data-channel={row.channel}>{shorten(name(row.channel), NAME)}</text></g>
        <path d={`M${X0} ${y}H${X1}`} stroke="var(--border-strong)" />
        {#each marksOf(row, from, to) as mk (mk.sends[0].id)}
          {@const st = stateOf(mk.sends)}
          <g class="mk" role="button" tabindex="0" aria-label={label(mk, row.channel)} aria-pressed={mk.sends.every((s) => picked.includes(s))} data-testid="sent-mark" data-channel={row.channel} data-state={st} data-n={mk.sends.length}
            onclick={() => pick(mk)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), pick(mk))}>
            <rect x={mk.x - 16} y={y - 30} width="32" height="32" fill="transparent" />
            <svg x={mk.x - 13} y={y - 26} width="26" height="26" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" opacity={st === 'sending' ? 0.5 : 1}>{@html pictos.mail}</svg>
            {#if st === 'sending'}<circle cx={mk.x} cy={y - 13} r="15" fill="none" stroke="var(--muted)" stroke-dasharray="3 3" />{/if}
            {#if st === 'failed'}<svg x={mk.x + 2} y={y - 12} width="16" height="16" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round">{@html pictos.caution}</svg>{/if}
            {#if st === 'unknown'}<circle cx={mk.x + 10} cy={y - 2} r="7" fill="var(--warn)" /><text class="q" x={mk.x + 10} y={y + 2}>?</text>{/if}
            {#if mk.sends.length > 1}<circle cx={mk.x + 13} cy={y - 24} r="9" fill="var(--accent)" /><text class="q" x={mk.x + 13} y={y - 20}>{mk.sends.length}</text>{/if}
          </g>
        {/each}
      {/each}
    </svg>
    {#if hidden.length}
      <p class="small"><button type="button" class="lnk" data-testid="sent-more" onclick={() => (folded = false)}>{tn('compose.sent.others', hidden.length, { n: hidden.length, sends: hidden.reduce((n, r) => n + r.sends.length, 0) })}</button></p>
    {/if}
  {/if}
</div>

<style>
  .frise { width: 100%; height: auto; margin: var(--s2) 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--r2); }
  .frise text { font-size: var(--t1); fill: var(--muted); }
  .frise .l { fill: var(--text); font-size: var(--t2); font-weight: 600; }
  .frise .q { fill: #fff; font-weight: 700; font-size: var(--t1); text-anchor: middle; }
  .alert { fill: var(--bad); opacity: 0.16; }
  .mk { cursor: pointer; }
  /* The envelope of a mark: its body takes the paper and its outline the ink of the theme (the drawing is hollow without them). */
  .mk :global(.k) { stroke: var(--pic-line); }
  .mk :global(.w) { fill: var(--pic-paper); }
  .mk:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .mk[aria-pressed='true'] rect { stroke: var(--accent); stroke-width: 2; }
  .empty { max-width: 34rem; margin: var(--s5) auto; text-align: center; color: var(--muted); }
  .ban { padding: var(--s2) var(--s2); border: 1px solid var(--border); border-radius: var(--r1); font-size: var(--t1); }
  .lnk { border: 0; background: none; color: var(--accent); padding: 0; text-decoration: underline; }
</style>
