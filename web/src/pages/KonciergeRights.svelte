<script lang="ts">
  // The rights of Koncierge: what the account that Koncierge uses may do on each cluster, function by function, as the brokers say it (the
  // operations authorized, asked once an hour and on demand). It tests no gesture and reads no ACL: what it cannot establish is "unknown",
  // never "missing". The page is for the super administrators (the diagnostic bundle that it opens holds the configuration); to anyone else
  // the address says "not found", as the server does.
  import RightsFunction from '../components/RightsFunction.svelte';
  import DiagnosticDialog from '../components/DiagnosticDialog.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { api, ApiError, type ClusterRights, type KonciergeRights } from '../lib/api';
  import { copyText } from '../lib/clipboard';
  import { dateTime, duration, timeOfDay } from '../lib/format';
  import { needLabel } from '../lib/rights';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { t, tk } from '../lib/i18n';

  // Past this many clusters, a filter finds the one wanted (the blocks stay blocks, not a list that drops down).
  const WIDE = 8;
  const REFRESH_MS = 10_000;
  const isSuper = $derived(!!session.info?.super);

  let data = $state<KonciergeRights | null>(null);
  let failure = $state('');
  let rechecking = $state(false);
  let recheckFailure = $state('');
  let diagnostic = $state(false);
  let filter = $state('');
  let now = $state(Date.now());
  let copiedAll = $state(false);

  async function load(signal?: AbortSignal) {
    try {
      data = await api.konciergeRights(signal);
      failure = '';
    } catch (e) {
      if (!signal?.aborted) failure = (e as Error).message;
    }
  }

  $effect(() => {
    // Not for anyone but a super administrator: no reading, no poll (the server says "not found" anyway).
    if (!isSuper) return;
    const ctrl = new AbortController();
    void load(ctrl.signal);
    // The first reading of a server that has just started comes within seconds; then it changes every hour or on a click.
    const poll = setInterval(() => {
      now = Date.now();
      void load(ctrl.signal);
    }, REFRESH_MS);
    const tick = setInterval(() => (now = Date.now()), 1000);
    return () => {
      ctrl.abort();
      clearInterval(poll);
      clearInterval(tick);
    };
  });

  const clusters = $derived(data?.clusters ?? []);
  const shown = $derived(filter.trim() ? clusters.filter((c) => (c.name + ' ' + c.id).toLowerCase().includes(filter.trim().toLowerCase())) : clusters);
  // The cluster that is read: the one in the address, or the first that lacks something, or the first.
  const worst = (c: ClusterRights) => (c.counts.closed ? 0 : c.counts.degraded ? 1 : 2);
  const current = $derived.by(() => {
    const id = router.query.get('cluster');
    return clusters.find((c) => c.id === id) ?? [...clusters].sort((a, b) => worst(a) - worst(b))[0];
  });
  const pick = (id: string) => router.set({ cluster: id });

  // The first row: the five counts of the cluster read, each a link to its first function of that state (to the counts when it has none).
  const NIVEAU = { complete: 'ok', degraded: 'warn', closed: 'bad' } as const;
  const band = $derived.by<Indicateur[]>(() => {
    if (!current) return [];
    const page = href('/koncierge/rights');
    return (['complete', 'degraded', 'closed', 'unknown', 'shut'] as const).map((k): Indicateur => {
      const n = current.counts[k];
      const first = current.functions.find((f) => f.state === k);
      return { id: k, valeur: String(n), libelle: tk(`kr.count.${k}`), niveau: k === 'complete' || n ? NIVEAU[k as keyof typeof NIVEAU] : undefined, href: `${page}#${first ? `rights-fn-${first.id}` : 'rights-counts'}`, testid: `rights-count-${k}` };
    });
  });
  // A link of the row scrolls to its function without leaving the page; the router would only follow the address.
  const jump = (e: MouseEvent) => {
    const to = (e.target as Element).closest('a')?.getAttribute('href')?.split('#')[1];
    if (!to) return;
    e.preventDefault();
    document.querySelector(`[data-testid="${to}"]`)?.scrollIntoView({ block: 'start' });
  };

  const groups = $derived(
    current
      ? (['read', 'write', 'service'] as const).map((g) => ({ g, fns: current.functions.filter((f) => f.group === g) })).filter((x) => x.fns.length)
      : [],
  );
  // The functions that lack a right (a gesture shut on purpose is not one), each said in a sentence.
  const lacking = $derived(current ? current.functions.filter((f) => f.state === 'degraded' || f.state === 'closed') : []);
  const waitS = $derived(current?.refresh_at && current.refresh_at > now ? Math.ceil((current.refresh_at - now) / 1000) : 0);

  // The reason a recheck did not go through, in the language of the screen: the 429 has two causes, told apart by the code of the answer. A request
  // that the browser abandoned (the tab is closing) says nothing.
  function recheckWords(e: unknown): string {
    if (e instanceof DOMException && e.name === 'AbortError') return '';
    if (e instanceof ApiError && e.status === 429) return t(e.code === 'busy' ? 'kr.recheck.busy' : 'kr.recheck.throttled');
    return t('kr.recheck.failed', { msg: (e as Error).message });
  }
  // The last failure of the reading, worded by its kind; the cause itself (from the brokers' client) follows only when the kind does not say it.
  const errorWords = (c: ClusterRights) =>
    c.err_kind === 'timeout' ? t('kr.read.error.timeout') : c.err_kind === 'partial' ? t('kr.read.error.partial', { err: c.err ?? '' }) : t('kr.read.error', { err: c.err ?? '' });

  async function recheck() {
    if (!current || rechecking || waitS) return;
    rechecking = true;
    recheckFailure = '';
    try {
      const fresh = await api.konciergeRightsRefresh(current.id);
      if (data) data = { ...data, clusters: data.clusters.map((c) => fresh.clusters.find((x) => x.id === c.id) ?? c) };
    } catch (e) {
      recheckFailure = recheckWords(e);
    } finally {
      rechecking = false;
    }
  }
  async function copyAll() {
    if (current && (await copyText(current.copy.join('\n')))) {
      copiedAll = true;
      setTimeout(() => (copiedAll = false), 2000);
    }
  }
</script>

{#snippet titre()}{#if isSuper}<h1>{t('kr.page.title')}</h1>{/if}{/snippet}
{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'health', titre: t('kr.page.nav.health'), href: href('/koncierge/health'), testid: 'rights-to-health' },
      { id: 'rights', titre: t('kr.nav.rights'), href: href('/koncierge/rights'), testid: 'koncierge-tab-rights' },
    ]}
    courant="rights"
  />
{/snippet}
{#snippet bar()}
  <ActionBar items={[{ id: 'diagnostic', libelle: t('kh.diag.button'), onclick: () => (diagnostic = true), testid: 'diagnostic-open' }]} />
{/snippet}
<Screen id="droits" volets={isSuper ? panes : undefined} actions={isSuper ? bar : undefined}>
{#if !isSuper}
  <p class="muted">{t('notfound')}</p>
{:else}
  <div class="page" data-testid="rights-page">
    {#if diagnostic}<DiagnosticDialog onclose={() => (diagnostic = false)} />{/if}
    <p class="sub muted">{t('kr.page.sub')}</p>
    <p class="note" data-testid="rights-log-note">{t('kr.note.log')}</p>

    {#if failure}
      <p class="bad">{t('common.error', { msg: failure })}</p>
    {:else if !data}
      <p class="muted">{t('kr.page.loading')}</p>
    {:else if !clusters.length}
      <p class="muted">{t('kr.page.empty')}</p>
    {:else}
      <section class="blocks" aria-label={t('kr.clusters')}>
        {#if clusters.length > WIDE}
          <input type="search" class="filter" placeholder={t('kr.filter')} aria-label={t('kr.filter')} bind:value={filter} data-testid="rights-filter" />
        {/if}
        <div class="bl">
          {#each shown as c (c.id)}
            <button type="button" class="blk" class:sel={current?.id === c.id} aria-pressed={current?.id === c.id} onclick={() => pick(c.id)} data-testid={`rights-cluster-${c.id}`}>
              <b>{c.name}</b>
              <span class="muted small">
                {c.counts.closed || c.counts.degraded ? t('kr.cluster.counts', { closed: c.counts.closed, degraded: c.counts.degraded }) : t('kr.cluster.fine')}
              </span>
            </button>
          {/each}
        </div>
      </section>

      {#if current}
        <section class="panel who" data-testid={`rights-current-${current.id}`}>
          <div class="line">
            <b>{current.name}</b>
            <span class="muted small" data-testid="rights-read-at">
              {current.read_at ? t('kr.read.at', { time: dateTime(current.read_at, true), age: duration(Math.max(0, now - current.read_at)) }) : t('kr.read.never')}
              {#if current.next_at && current.readable}· {current.next_at > now ? t('kr.read.next', { time: timeOfDay(current.next_at, true) }) : t('kr.read.soon')}{/if}
            </span>
            <span class="spacer"></span>
            <button type="button" onclick={recheck} disabled={rechecking || waitS > 0} title={t('kr.recheck.help')} data-testid="rights-recheck">
              {waitS ? t('kr.recheck.wait', { s: waitS }) : t('kr.recheck')}
            </button>
          </div>
          {#if recheckFailure}<p class="bad small" data-testid="rights-recheck-failure">{recheckFailure}</p>{/if}
          {#if !current.readable}
            <p class="muted small" data-testid="rights-cannot">{t('kr.read.cannot')}</p>
          {:else if current.err}
            <p class="bad small" data-testid="rights-error">{errorWords(current)}</p>
          {/if}
          {#if current.readable}
            <p class="muted small" data-testid="rights-sample">
              {current.groups_total === 0
                ? t('kr.sample.none')
                : current.groups_asked < current.groups_total
                  ? t('kr.sample', { asked: current.groups_asked, total: current.groups_total })
                  : t('kr.sample.all', { total: current.groups_total })}
              · {t('kr.topics', { n: current.topics })}
            </p>
          {/if}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="band" onclick={jump}><Indicators items={band} testid="rights-counts" /></div>
        </section>

        {#if current.missing.length}
          <section class="panel warnx" data-testid="rights-missing">
            <h2>{t('kr.missing.title', { cluster: current.name })}</h2>
            <ul class="miss">
              {#each lacking as f (f.id)}
                <li data-testid={`rights-missing-${f.id}`}>
                  {t('kr.missing.fn', {
                    fn: tk(`kr.fn.${f.id}`),
                    state: tk(`kr.missing.state.${f.state}`),
                    needs: f.needs.filter((n) => n.state === 'missing' || n.state === 'partial').map(needLabel).join(', '),
                  })}
                </li>
              {/each}
            </ul>
            <p class="muted small">{t('kr.acl.title')} — {t('kr.acl.help')}</p>
            {#each current.copy as line (line)}
              <div class="acl"><code>{line}</code></div>
            {/each}
            <button type="button" onclick={copyAll} data-testid="rights-copy-all">{copiedAll ? t('kr.copied') : t('kr.copy')}</button>
          </section>
        {/if}

        {#each groups as grp (grp.g)}
          <h2 class="fgroup">{tk(`kr.group.${grp.g}`)}</h2>
          <div class="fcards">
            {#each grp.fns as fn (fn.id)}
              <RightsFunction {fn} />
            {/each}
          </div>
        {/each}
      {/if}
    {/if}
  </div>
{/if}
</Screen>

<style>
  h1 {
    margin: 0;
    font-size: var(--t4);
  }
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .spacer {
    flex: 1;
  }
  .sub {
    max-width: 56rem;
    font-size: var(--t1);
    margin: 0 0 var(--s2);
  }
  .note {
    max-width: 56rem;
    font-size: var(--t1);
    margin: 0 0 var(--s3);
    padding: var(--s2) var(--s3);
    border-radius: var(--r1);
    background: var(--note);
    border: 1px solid var(--note-border);
    color: var(--note-ink);
  }
  .small {
    font-size: var(--t1);
  }
  .blocks {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .filter {
    max-width: 18rem;
  }
  .bl {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .blk {
    display: grid;
    justify-items: start;
    gap: 0;
    padding: var(--s1) var(--s3);
    border-radius: var(--r1);
    max-width: 16rem;
    text-align: left;
  }
  .blk b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 100%;
  }
  .blk.sel {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .who {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s2);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .band {
    margin-top: var(--s1);
  }
  .warnx {
    display: grid;
    gap: var(--s1);
    border-left: 5px solid var(--warn);
    margin-bottom: var(--s2);
  }
  .miss {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .acl {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--well);
    border: 1px solid var(--tile-border);
    font-family: var(--mono);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .acl code {
    white-space: pre-wrap;
  }
  .warnx button {
    justify-self: start;
  }
  .fgroup {
    margin: var(--s4) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .fcards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr));
    gap: var(--s3);
    align-items: start;
  }
</style>
