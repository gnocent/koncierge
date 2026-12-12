<script lang="ts">
  // « Pendant la fenêtre, à proximité » : what happened near an operation or a job that ended, in two lists (grouped with it, not part
  // of it), with a bar for each count. Never « à cause de » : the nearness in time says nothing of a cause. A state that is not
  // « done » is said in words: waiting, not worked out, history unreadable, collection stopped.
  import type { Around, AroundLine } from '../../lib/api';
  import { num, timeOfDay } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';

  let {
    around,
    eventsHref,
    groupHref,
    brokerHref,
    jobHref,
    operator = true,
    of = 'operation',
  }: {
    around: Around;
    /** The page of the events of the window, on a type when one is given. */
    eventsHref: (kind?: string) => string;
    /** The page of a group, of a broker. */
    groupHref?: (name: string) => string;
    brokerHref?: (id: number) => string;
    /** The reassignments of Koncierge made in the window: one line each, opened in Reassignments. */
    jobHref?: (id: number) => string;
    /** Names drawn from the journal of audit are for the operators of the cluster: a reader is shown none, whatever came. */
    operator?: boolean;
    /** What the window belongs to: names the group « grouped in … ». */
    of?: 'operation' | 'job' | 'seen';
  } = $props();

  const grouped = $derived(around.grouped ?? []);
  const apart = $derived([...(around.head ?? []), ...(around.rest ?? [])]);
  const gaps = $derived(around.gaps ?? []);
  const jobs = $derived(around.jobs ?? []);
  const nothing = $derived(!grouped.length && !apart.length && !jobs.length && !gaps.length && !around.missing);
  const biggest = $derived(Math.max(1, ...grouped.map((l) => l.count), ...apart.map((l) => l.count)));
  const KEYS = ['restarted', 'left_not_back', 'joined_alone', 'log_dirs'];
  const label = (k: string) => {
    const base = k.startsWith('outside_') ? k.slice(8) : k;
    const own = KEYS.includes(base) ? t(`operation.around.key.${base}` as never) : tk(`event.${base}`, {}, base);
    return base === k ? own : t('operation.around.outsideScope', { what: own });
  };
  const text = (l: AroundLine) => {
    // Names once each. `by` (the journal of audit, an operator only) are those who acted through Koncierge; `actors` are what the
    // events say, open to a reader, and are not said again when `by` already holds them.
    const by = operator ? [...new Set(l.by ?? [])] : [];
    const actors = [...new Set(l.actors ?? [])].filter((a) => !by.includes(a));
    const who = [
      by.length ? t('operation.around.by.koncierge', { who: by.join(', ') }) : '',
      actors.length ? t('operation.around.by', { who: actors.join(', ') }) : '',
      l.outside ? t('operation.around.outside', { n: num(l.outside) }) : '',
      l.unknown ? t('operation.around.unknown', { n: num(l.unknown) }) : '',
    ].filter(Boolean);
    return `${t('operation.around.line', { label: label(l.key), n: num(l.count) })}${who.length ? ` · ${who.join(' · ')}` : ''}`;
  };
  // The event type that a line stands for, so that each line leads to the events of the window on its own kind.
  const TYPES: Record<string, string> = { restarted: 'broker_restarted', log_dirs: 'broker_log_dirs_changed', left_not_back: 'broker_left', joined_alone: 'broker_joined' };
  const kindOf = (k: string) => TYPES[k] ?? (k.startsWith('outside_') ? k.slice(8) : k);
</script>

{#snippet line(l: AroundLine)}
  {#if l.key === 'group_rebalanced'}
    {t('operation.around.rebalanced', { groups: num(l.groups ?? 0), times: num(l.count), names: '' })}
    {#each l.names ?? [] as n (n)}{#if groupHref}<a href={groupHref(n)} data-testid="operation-around-group" aria-label={t('operation.around.group', { name: n })}>{n} ↗</a>{:else}{n}{/if}{' '}{/each}
  {:else}
    {text(l)}
  {/if}
  {#if brokerHref}{#each l.brokers ?? [] as b (b)}<a href={brokerHref(b)} data-testid="operation-around-broker" aria-label={t('operation.around.broker', { id: b })}>b{b} ↗</a>{' '}{/each}{/if}
  {#if eventsHref}<a href={eventsHref(kindOf(l.key))} data-testid="operation-around-events" aria-label={t('operation.around.events')}>↗</a>{/if}
{/snippet}

<div class="around" data-testid="operation-around" data-state={around.state}>
  <h3>{t('operation.around.title')}</h3>
  {#if around.state === 'pending'}
    <p class="muted" data-testid="operation-around-pending">{around.due_at ? t('operation.around.pending', { at: timeOfDay(around.due_at) }) : t('operation.around.pending.soon')}</p>
  {:else if around.state === 'not_computed'}
    <p class="muted" data-testid="operation-around-notcomputed">{t('operation.around.notcomputed')}</p>
  {:else}
    {#if nothing}<p class="muted" data-testid="operation-around-nothing">{t('operation.around.nothing')}</p>{/if}
    <div class="held">
      {#if grouped.length}
        <div data-testid="operation-around-grouped">
          <b>{t(`operation.around.grouped.${of}` as never)}</b>
          <ul>
            {#each grouped as l (l.key)}
              <li data-key={l.key}><span class="bar" style:width={`${Math.max(2, (l.count / biggest) * 100)}%`}></span>{@render line(l)}</li>
            {/each}
          </ul>
        </div>
      {/if}
      {#if apart.length || jobs.length}
        <div data-testid="operation-around-apart">
          <b>{t('operation.around.apart')}</b>
          <ul>
            {#each jobs as id (id)}
              <li data-job={id}>{t('operation.around.job', { id })} {#if jobHref}<a href={jobHref(id)} data-testid="operation-around-job" aria-label={t('operation.around.job.open')}>↗</a>{/if}</li>
            {/each}
            {#each apart as l (l.key)}
              <li data-key={l.key}><span class="bar" style:width={`${Math.max(2, (l.count / biggest) * 100)}%`}></span>{@render line(l)}</li>
            {/each}
          </ul>
          {#if around.rest_more}<p class="small" data-testid="operation-around-more">{t('operation.around.more', { n: num(around.rest_more) })} <a href={eventsHref()} data-testid="operation-around-events-all">↗ {t('operation.around.events')}</a></p>{/if}
        </div>
      {/if}
    </div>
    {#each gaps as g (`${g.type}-${g.from}-${g.to}`)}
      <p class="warn small" data-testid="operation-around-gap">{t(g.type === 'capture_failed' ? 'operation.around.gap.capture_failed' : 'operation.around.gap', { from: timeOfDay(g.from), to: timeOfDay(g.to) })}</p>
    {/each}
    {#if around.missing}<p class="warn small" data-testid="operation-around-missing">{t('operation.around.missing')}</p>{/if}
  {/if}
</div>

<style>
  .around h3 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t2);
  }
  .held {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(18rem, 100%), 1fr));
    gap: var(--s2) var(--s4);
  }
  ul {
    margin: var(--s1) 0 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    position: relative;
    overflow-wrap: anywhere;
    padding: var(--s1);
  }
  .bar {
    position: absolute;
    inset: 0 auto 0 0;
    z-index: -1;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--series-1) 14%, transparent);
  }
  .around {
    isolation: isolate;
  }
  .warn {
    color: var(--warn-ink);
    margin: var(--s1) 0 0;
  }
</style>
