<script lang="ts">
  import { idRanges } from './facts';
  // The broker in the column: the one clicked, else the next one to stop. Its version and since when, its stops, what it holds (read
  // from the map), the ways to its screens; then, during a climb, what holds the next one back and who comes after.
  import DrawPictoBox from '../../components/CurveIcon.svelte';
  import Around from '../../components/frame/Around.svelte';
  import Ways from '../../components/frame/Ways.svelte';
  import Icon from '../../components/Icon.svelte';
  import WayLines from '../../components/moves/WayLines.svelte';
  import { cutMiddle } from '../../lib/alerts';
  import { num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { BrokerLine, ClimbFacts } from './facts';

  let {
    cluster,
    at,
    line,
    leader,
    holds,
    climb,
    order,
    now,
    base,
    keep,
    past = false,
    onclose,
  }: {
    cluster: string;
    at: number | undefined;
    line: BrokerLine;
    /** The leader of the quorum. */
    leader: number | undefined;
    /** What the map says it holds; absent while not read, and for a broker the map does not have. */
    holds: { replicas: number; leaders: number } | undefined;
    climb: ClimbFacts | null;
    /** The units left in the order proposed by the server. */
    order: string[];
    now: number;
    /** The view is at a past date: `now` is that date. */
    past?: boolean;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** Given when the broker was chosen: the next one shown by default has nothing to close. */
    onclose?: (() => void) | undefined;
  } = $props();

  const id = $derived(line.broker);
  const isNext = $derived(!!climb?.next?.brokers.includes(id));
  const when = (at: number) => timeOfDay(at);
  const version = $derived(line.state === 'version' ? line.version : t(line.state === 'down' ? 'versionsScreen.down' : 'versionsScreen.noVersion'));
  const late = $derived(climb?.wait ? climb.late : undefined);
  const after = $derived(climb?.wait || order.length < 2 ? [] : order.slice(1));
  // A crowd of brokers is said by its ranges.
  const listed = $derived(after.length > 8 && after.every((x) => /^\d+$/.test(x)) ? idRanges(after.map(Number)) : after.length > 1 ? t('versionsScreen.detail.list', { some: after.slice(0, -1).join(', '), last: after.at(-1)! }) : (after[0] ?? ''));
  const lastLeads = $derived(climb && leader !== undefined && after.at(-1) === String(leader));
</script>

{#if late}
  <section class="late" data-testid="versions-late">
    <h2><span class="bad">✗</span> {t('versionsScreen.broker', { id: late.broker })}</h2>
    <dl>
      <dt>{t('versionsScreen.detail.late')}</dt>
      <dd class="bad">{tn('versionsScreen.climb.copies', late.late)}</dd>
    </dl>
    <Ways ways={[{ href: keep(`${base}/b/${late.broker}`) }]} />
  </section>
{/if}

<section class="sheet" aria-label={t('versionsScreen.broker', { id })} data-testid="version-sheet" data-broker={id}>
  <header>
    <h2><DrawPictoBox name="broker" size={18} /> {t('versionsScreen.broker', { id })}</h2>
    {#if onclose}<button type="button" class="close" aria-label={t('versionsScreen.detail.close')} onclick={onclose} data-testid="version-sheet-close"><Icon name="cross" size={16} /></button>{/if}
  </header>
  <dl>
    <dt>{t('versionsScreen.col.version')}</dt>
    <dd data-testid="version-sheet-version" data-version={line.version}>{version}</dd>
    <dt>{t('versionsScreen.col.since')}</dt>
    <dd data-testid="version-sheet-since">{line.since === null ? t('versionsScreen.detail.unknown') : when(line.since)}</dd>
    <dt>{t('versionsScreen.col.machine')}</dt>
    <dd class="long" title={line.host} data-testid="version-sheet-where">{cutMiddle(line.host, 26)}</dd>
    <dt>{t('versionsScreen.col.rack')}</dt>
    <dd class="long" title={line.rack}>{line.rack || '—'}</dd>
    {#if holds}
      <dt>{t('versionsScreen.detail.partitions')}</dt>
      <dd data-testid="version-sheet-partitions">{num(holds.replicas)}</dd>
      <dt>{t('versionsScreen.detail.leaders')}</dt>
      <dd data-testid="version-sheet-leaders">{num(holds.leaders)}</dd>
    {/if}
  </dl>
  <ul class="stops" data-testid="version-sheet-stops">
    {#each line.stops as s, i (i)}
      <li>
        {s.early ? t('versionsScreen.detail.stopEarly', { to: s.to || past ? when(s.to || now) : t('versionsScreen.climb.now') })
          : s.to ? t('versionsScreen.climb.stopped', { from: when(s.from), to: when(s.to) })
          : t('versionsScreen.climb.stoppedSince', { from: when(s.from) })}
      </li>
    {:else}
      <li class="muted">{t('versionsScreen.detail.noStop')}</li>
    {/each}
  </ul>
  <Ways
    ways={[
      { href: keep(`${base}/b/${id}`, { tab: 'restarts' }), more: isNext && !climb?.wait ? t('versionsScreen.detail.leadersFirst') : undefined, testid: 'version-sheet-restarts' },
      { href: keep(`${base}/b/${id}`, { tab: 'config' }), testid: 'version-sheet-config' },
    ]}
  />
</section>

{#if climb?.off.length}
  <section data-testid="versions-off">
    <h2>{t('versionsScreen.detail.off')}</h2>
    <WayLines ways={climb.off.map((o) => ({ href: keep(`${base}/b/${o.broker}`), name: t('versionsScreen.broker', { id: o.broker }), count: o.version }))} />
  </section>
{/if}

{#if listed}
  <section data-testid="versions-after">
    <h2>{t('versionsScreen.detail.after')}</h2>
    <p>{listed}.{lastLeads ? ` ${t('versionsScreen.detail.leaderLast')}` : ''}</p>
  </section>
{/if}

<Around {cluster} target={{ kind: 'broker', ids: [id] }} {keep} {at} testids={{ selfTestid: 'version-sheet-open' }} />

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    margin-bottom: var(--s3);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  p,
  ul,
  dl {
    margin: 0;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s2);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  .long {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .stops {
    list-style: none;
    padding: 0;
    font-size: var(--t1);
    max-height: 8rem;
    overflow-y: auto;
  }
  .bad {
    color: var(--bad-ink);
  }
  .close {
    display: inline-flex;
    padding: var(--s1);
    border: 0;
    border-radius: var(--r1);
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
</style>
