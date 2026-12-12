<script lang="ts" module>
  import type { ConfigAnswer, ConfigEntry } from '../lib/api';
  /** What the reading of the panel knows, for a page that draws the settings by itself. */
  export interface PanelState {
    state: 'waiting' | 'failed' | 'ready';
    items: ConfigEntry[];
    message: string;
    /** When the last reading that worked ended. */
    readAt: number | undefined;
    retry: () => void;
    reason: ConfigAnswer['reason'];
    staleAt: number | undefined;
    onedit: ((e: ConfigEntry) => void) | undefined;
  }
</script>

<script lang="ts">
  import { session } from '../lib/session.svelte';
  // The configuration of an object: the whole of it in live, and at a past date
  // what the stored readings know, which it says.
  import { untrack, type Snippet } from 'svelte';
  import { t } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { dateTime } from '../lib/format';
  import { href } from '../lib/router.svelte';
  import ConfigList from './ConfigList.svelte';

  let {
    at,
    load,
    dated,
    datedSource,
    set,
    nothingSet,
    onedit,
    object,
    onanswer,
    body,
  }: {
    at: number | undefined;
    load: (signal: AbortSignal) => Promise<ConfigAnswer>;
    /** What the reading at the date knows. */
    dated: Record<string, string> | null | undefined;
    datedSource: string;
    set: (source: string) => boolean;
    nothingSet: string;
    onedit?: (e: ConfigEntry) => void;
    /** What the configuration is of, for the words of the banners. */
    object: 'topic' | 'broker';
    /** Tells the page what the cluster answered (the editor is unavailable when it did not answer). */
    onanswer?: (a: ConfigAnswer | null) => void;
    /** Replaces the list: the page draws the settings itself, from the state of this one reading (the banners stay). */
    body?: Snippet<[PanelState]>;
  } = $props();

  const past = $derived(at !== undefined);
  let live = $state.raw<ConfigAnswer | null>(null);
  let readAt = $state<number | undefined>(undefined);
  // Read once, and again after a write.
  const poll = new Poll();
  const failure = $derived(poll.status === 'failed' ? poll.message : '');

  $effect(() => {
    if (past) return;
    untrack(() =>
      poll.start(async (signal) => {
        const r = await load(signal);
        if (!signal.aborted) {
          live = r;
          readAt = Date.now();
        }
      }, false),
    );
    return () => poll.stop();
  });
  $effect(() => {
    const a = past ? null : live;
    untrack(() => onanswer?.(a));
  });
  /** The cluster did not answer (or refused): what is shown is what the collection knew. */
  const reason = $derived(past ? undefined : live?.reason);

  const known = $derived(
    Object.entries(dated ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]): ConfigEntry => ({ key, value, source: datedSource })),
  );
  const items = $derived(past ? known : (live?.items ?? null));
  const retry = () => {
    poll.reset();
    poll.reload();
  };
  const ctx = $derived<PanelState>({
    state: failure && !past ? 'failed' : items ? 'ready' : 'waiting',
    items: items ?? [],
    message: failure,
    readAt,
    retry,
    reason,
    staleAt: reason ? live?.stale_at : undefined,
    onedit: reason ? undefined : onedit,
  });
</script>

{#snippet banners()}
  {#if reason === 'denied'}
    <div class="banner warn" role="status" data-testid="config-denied" data-right={live?.right ?? ''}>
      <b>{t(`config.denied.${object}`)}</b>
      <p>{t('config.denied.right', { right: live?.right ?? 'DescribeConfigs' })} {live?.stale_at ? t('config.denied.known', { date: dateTime(live.stale_at) }) : t('config.denied.nothing')}</p>
      {#if session.info?.super}<a class="link" href={href('/koncierge/rights')} data-testid="config-denied-rights">{t('kr.nav.rights')}</a>{/if}
    </div>
  {:else if reason === 'unreachable'}
    <div class="banner warn" role="status" data-testid="config-stale">
      <b>{t('config.stale.title')}</b>
      <p>{live?.stale_at ? t(`config.stale.${object}`, { date: dateTime(live.stale_at) }) : t('config.stale.nothing')}</p>
    </div>
  {/if}
{/snippet}

{#if past}<p class="note" data-testid="config-past">{t('config.past')}</p>{/if}
{#if body}
  {#if ctx.state === 'ready'}{@render banners()}{/if}
  {@render body(ctx)}
{:else if failure && !past}
  <p class="banner warn">{t('common.error', { msg: failure })}</p>
{:else if items}
  {@render banners()}
  {#if !reason || items.length}
    <ConfigList {items} {set} {nothingSet} onedit={reason ? undefined : onedit} staleAt={reason ? live?.stale_at : undefined} />
  {/if}
{:else}
  <p class="muted loading">{t('common.loading')}</p>
{/if}

<style>
  .banner p {
    margin: var(--s1) 0 var(--s1);
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
