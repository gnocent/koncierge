<script lang="ts">
  // The view « Par worker » of the list of Connect: one column per worker of each Connect cluster, read from the collection (never from Connect itself).
  // It does not follow the filters of the list: it shows every connector a worker holds (the first 20, then a count).
  import { untrack } from 'svelte';
  import { api, type ConnectHealthCluster } from '../../lib/api';
  import { connectWorkers } from '../../lib/connectWorkers';
  import { tone } from '../../lib/connect';
  import { num, pct } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';

  let { cluster, connects, href }: { cluster: string; connects: string[]; href: (connect: string, name: string) => string } = $props();

  let data = $state.raw<ConnectHealthCluster[] | null>(null);
  const poll = new Poll();
  const failure = $derived(!data && poll.status === 'failed' ? poll.message : '');
  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        const all = await api.connectHealth(c, signal);
        if (signal.aborted) return;
        data = all.clusters;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  const stateWord = (s: string) => tk(`connect.state.${s}`, {}, s);
  const groups = $derived(connects.map((name) => ({ name, health: data?.find((x) => x.name === name) ?? null })));
</script>

<div class="workers" data-testid="connect-workers">
  <p class="muted small" data-testid="connect-workers-scope">{t('connect.workers.scope')}</p>
  {#if failure}
    <p data-testid="connect-workers-error"><strong>{t('common.error', { msg: failure })}</strong></p>
  {:else if !data}
    <p class="muted" data-testid="connect-workers-reading">{t('connect.workers.reading')}</p>
  {:else}
    {#each groups as g (g.name)}
      {@const cols = g.health ? connectWorkers(g.health.workers) : []}
      <section class="group" data-testid="connect-workers-cluster" data-connect={g.name}>
        <h3 class="mono">{g.name}</h3>
        {#if !g.health || !g.health.reachable || g.health.state === 'never_read'}
          <p class="muted" data-testid="connect-workers-silent">{t('connect.workers.silent', { name: g.name })}</p>
        {:else if cols.length === 0}
          <p class="muted" data-testid="connect-workers-none">{t('connect.workers.noWorker', { name: g.name })}</p>
        {:else}
          <div class="cols">
            {#each cols as c (c.id)}
              <article class="col" data-testid="connect-worker" data-worker={c.id}>
                <h4 class="mono" title={c.id}>{c.id}</h4>
                {#if c.tasks === 0}
                  <p class="muted small" data-testid="connect-worker-idle">{t('connect.workers.idle')}</p>
                {:else}
                  <span class="bar" role="img" aria-label={c.segments.map((s) => `${num(s.count)} ${stateWord(s.state).toLowerCase()}`).join(', ')} data-testid="connect-worker-tasks">
                    {#each c.segments as s (s.state)}<i class="seg {tone(s.state)}" style="width:{(100 * s.count) / c.tasks}%"></i>{/each}
                  </span>
                  <span class="small muted" data-testid="connect-worker-counts">{c.segments.map((s) => `${num(s.count)} ${stateWord(s.state).toLowerCase()}`).join(' · ')}</span>
                {/if}
                <span class="share" role="img" aria-label={t('connect.workers.share', { pct: pct(100 * c.share) })}><i style="width:{100 * c.share}%"></i></span>
                <span class="small" data-testid="connect-worker-share">{t('connect.workers.share', { pct: pct(100 * c.share) })}</span>
                <span class="small muted" data-testid="connect-worker-gap">{c.gap === 0 ? t('connect.workers.busiest') : t('connect.workers.gap', { n: tn('connect.workers.tasksN', c.gap) })}</span>
                {#if c.held.length}
                  <ul class="held">
                    {#each c.held as h (h.name)}
                      <li><a class="mono" href={href(g.name, h.name)} data-testid="connect-worker-connector" data-connector={h.name}>{h.name}</a></li>
                    {/each}
                  </ul>
                {/if}
                {#if c.more > 0}<span class="small muted" data-testid="connect-worker-more">{tn('connect.workers.more', c.more)}</span>{/if}
              </article>
            {/each}
          </div>
        {/if}
      </section>
    {/each}
  {/if}
</div>

<style>
  .workers {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  .group h3 {
    font-size: var(--t3);
    margin: 0 0 var(--s2);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
    gap: var(--s3);
  }
  .col {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
  }
  .col h4 {
    margin: 0;
    font-size: var(--t2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .bar,
  .share {
    display: flex;
    height: var(--s2);
    border-radius: var(--r1);
  }
  .share {
    background: var(--border);
  }
  .share i {
    display: block;
    background: var(--accent);
    border-radius: var(--r1);
  }
  .seg {
    display: block;
    min-width: var(--s1);
    border-radius: var(--r1);
    background: var(--border-strong);
  }
  .seg + .seg {
    border-left: 1px solid var(--surface);
  }
  .seg.ok {
    background: var(--ok);
  }
  .seg.bad {
    background: var(--bad);
  }
  .seg.warn {
    background: var(--warn);
  }
  .seg.idle {
    background: var(--series-4);
  }
  .held {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .held a {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t1);
    color: var(--text);
  }
  .small {
    font-size: var(--t1);
  }
  .muted {
    color: var(--muted);
  }
</style>
