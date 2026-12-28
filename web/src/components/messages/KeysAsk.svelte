<script lang="ts">
  // « Analyser les clés »: a window of time (the same on every partition), what it would cost (told from the collection alone: nothing
  // is read when the page opens), then the gesture, with how far it is and the way out that keeps what was counted.
  import { onMount } from 'svelte';
  import { api, ApiError, type KeysWindow, type MessageKeys } from '../../lib/api';
  import { dateTime, duration, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import CurveIcon from '../CurveIcon.svelte';

  // `current`: the partition the reading is on, offered as one block next to « all »; `only`: the partition chosen (null: all), which the
  // result may propose too (state k).
  let { cluster, name, result = $bindable(null), current, only = $bindable(null), open = false }: { cluster: string; name: string; result?: MessageKeys | null; current?: number; only?: number | null; open?: boolean } = $props();
  const offered = $derived(only ?? current);

  const WINDOWS: { value: KeysWindow; ms: number }[] = [
    { value: '1m', ms: 60_000 },
    { value: '10m', ms: 600_000 },
    { value: '1h', ms: 3_600_000 },
    { value: '24h', ms: 86_400_000 },
  ];
  // The budgets of the sample, as the server holds them (decision 9).
  const MESSAGES = 50_000;
  const MIB = 64;
  const SECONDS = 5;

  let win = $state<KeysWindow>('10m');
  let offsets = $state<number | undefined>(undefined);
  let brokers = $state(0);
  let lastAt = $state('');
  let running = $state(false);
  let stopping = $state(false);
  let elapsed = $state(0);
  let failure = $state('');
  let runId = '';
  let every: ReturnType<typeof setInterval> | undefined;

  // The cost follows the window: the server counts the offsets of the window from the collection (no call to the cluster).
  $effect(() => {
    const span = WINDOWS.find((w) => w.value === win)?.ms ?? 600_000;
    const ctrl = new AbortController();
    offsets = undefined;
    api
      .messagesEstimate(cluster, name, { mode: 'date', partition: only ?? 'all', from: Date.now() - span, limit: 1 }, ctrl.signal)
      .then((e) => {
        // The page cap of the reading does not apply here: what the window holds at the rate of the topic, bounded by what the partitions hold.
        offsets = e.refusal || e.rate === undefined ? undefined : Math.min(e.held, Math.ceil((e.rate * span) / 1000));
        brokers = e.brokers;
      })
      .catch(() => undefined);
    return () => ctrl.abort();
  });

  onMount(() => {
    const ctrl = new AbortController();
    api
      .messagesAnalysis(cluster, name, ctrl.signal)
      .then((a) => {
        if (a.keys?.at) lastAt = a.keys.at;
      })
      .catch(() => undefined);
    return () => {
      ctrl.abort();
      clearInterval(every);
    };
  });

  async function run() {
    if (running) return;
    running = true;
    stopping = false;
    failure = '';
    elapsed = 0;
    runId = `keys${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    const id = runId;
    every = setInterval(() => {
      api
        .messagesProgress(cluster, name, id)
        .then((p) => (elapsed = p.elapsed_ms))
        .catch(() => undefined);
    }, 500);
    try {
      result = await api.messagesKeys(cluster, name, win, id, only ?? undefined);
      lastAt = new Date().toISOString();
    } catch (e) {
      result = null;
      failure = e instanceof ApiError && e.code === 'keys_running' ? 'msgkeys.busy' : e instanceof ApiError && e.code === 'masking_changed' ? 'msgkeys.masking' : e instanceof ApiError && e.code === 'masking_unavailable' ? 'msgkeys.closed' : e instanceof ApiError && e.status === 403 ? 'msgkeys.forbidden' : 'msgkeys.error';
    } finally {
      clearInterval(every);
      running = false;
    }
  }
  function stop() {
    if (!running || stopping) return;
    stopping = true;
    api.messagesStop(cluster, name, runId).catch(() => (stopping = false));
  }
</script>

<details class="keys" {open} data-testid="keys-ask">
  <summary><CurveIcon name="balance" size={22} testid="keys-picto" /> <b>{t('msgkeys.title')}</b></summary>
  <div class="hd">
    <span class="muted small">{t('msgkeys.since')}</span>
    <span class="blocks" role="group" aria-label={t('msgkeys.since')}>
      {#each WINDOWS as w (w.value)}
        <button type="button" aria-pressed={win === w.value} disabled={running} onclick={() => (win = w.value)} data-testid={`keys-window-${w.value}`}>{t(`msgkeys.w.${w.value}` as Key)}</button>
      {/each}
    </span>
    {#if offered !== undefined}
      <span class="blocks" role="group" aria-label={t('msgkeys.partitions')} data-testid="keys-partition-blocks">
        <button type="button" aria-pressed={only === null} disabled={running} onclick={() => (only = null)} data-testid="keys-partition-all">{t('msgkeys.allPartitions')}</button>
        <button type="button" aria-pressed={only !== null} disabled={running} onclick={() => (only = offered)} data-testid="keys-partition-one">{t('msgkeys.partition', { p: offered })}</button>
      </span>
    {/if}
    <span class="spacer"></span>
    {#if running}
      <button type="button" class="act" onclick={stop} disabled={stopping} data-testid="keys-stop">{t('msgkeys.stop')}</button>
    {:else}
      <button type="button" class="act strong" onclick={run} data-testid="keys-run">{t('msgkeys.run')}</button>
    {/if}
  </div>
  <p class="muted small" data-testid="keys-cost">
    {t(offsets === undefined ? 'msgkeys.costUnknown' : 'msgkeys.cost', { offsets: num(offsets ?? 0), brokers: num(brokers), messages: num(MESSAGES), mib: num(MIB), s: num(SECONDS) })}
    <span data-testid="keys-last">{lastAt ? t('msgkeys.last', { date: dateTime(Date.parse(lastAt)) }) : t('msgkeys.lastNone')}</span>
  </p>
  {#if running}
    <p class="run" role="status" data-testid="keys-running">{t('messages.run.time', { s: duration(elapsed), budget: duration(SECONDS * 1000) })}</p>
  {/if}
  {#if failure}<p class="muted small" role="alert" data-testid="keys-failure">{t(failure as Key)}</p>{/if}
  {#if result?.stopped}<p class="muted small" data-testid="keys-stopped">{t('msgkeys.stopped')}</p>{/if}
  {#if result}<p class="small" data-testid="keys-counted">{t('msgkeys.counted', { n: num(result.messages), k: num(result.without_key) })}</p>{/if}
</details>

<style>
  .keys {    display: grid;    gap: var(--s1);    margin: var(--s2) 0;    padding: var(--s2) var(--s3);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--surface);  }
  summary {    display: flex;    align-items: center;    gap: var(--s1);    cursor: pointer;  }
  .keys[open] summary {    margin-bottom: var(--s1);  }
  .keys p {    margin: 0;  }
  .hd {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s2);  }
  .blocks {    display: inline-flex;    gap: var(--s1);  }
  .blocks button[aria-pressed='true'] {    border-color: var(--accent);    background: color-mix(in srgb, var(--accent) 12%, var(--surface));    font-weight: 600;  }
  .strong {    border-color: var(--accent);    color: var(--accent);    font-weight: 600;  }
  .run {    font-variant-numeric: tabular-nums;    font-size: var(--t1);  }
  .small {    font-size: var(--t1);  }
</style>
