<script lang="ts">
  // The right side: what to do, then what is read (a function, a right or the cluster) with its command to copy, and the reading itself.
  import Named from '../../components/frame/Named.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { ClusterRights, FunctionRights, RightNeed, RightView } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { dateTime, duration, timeOfDay } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { closesOthers, functionPicto, needLabel } from '../../lib/rights';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { onWords, readKey } from './shape';

  let {
    c,
    fn,
    right,
    todo,
    now,
    rechecking,
    failure,
    onrecheck,
    onread,
  }: {
    c: ClusterRights;
    /** What is read: the function, else the right, else the cluster. */
    fn?: FunctionRights;
    right?: RightView;
    todo: string;
    now: number;
    rechecking: boolean;
    failure: string;
    onrecheck: () => void;
    onread: (key: string) => void;
  } = $props();

  let copied = $state('');
  async function copy(id: string, lines: readonly string[]) {
    if (await copyText(lines.join('\n'))) {
      copied = id;
      setTimeout(() => (copied = ''), 2000);
    }
  }
  const waitS = $derived(c.refresh_at && c.refresh_at > now ? Math.ceil((c.refresh_at - now) / 1000) : 0);

  const suffix = (n: RightNeed) => (n.state === 'granted' ? '' : n.state === 'partial' && n.of ? ` ${n.have ?? 0}/${n.of}` : ` ${t(`kr.need.${n.state}` as 'kr.need.missing')}`);
  const bubble = (n: RightNeed) =>
    [
      `${onWords(n, t)} : ${t(`kr.need.${n.state}` as 'kr.need.granted')}`,
      n.state === 'partial' && n.of ? t('kr.need.partial.of', { have: n.have ?? 0, of: n.of }) : '',
      n.evidence ? tk(`kr.need.evidence.${n.evidence}`) : '',
      n.state === 'unknown' ? t('kr.need.unknown.why') : '',
    ]
      .filter(Boolean)
      .join('\n');
  const needs = (f: FunctionRights, ...states: string[]) => f.needs.filter((n) => states.includes(n.state)).map(needLabel).join(', ');
  // Only what a right of Kafka is missing for: a refusal of a REST service has no right to name.
  const lacking = $derived(c.functions.filter((f) => (f.state === 'degraded' || f.state === 'closed') && needs(f, 'missing', 'partial')));
  const hurts = $derived(right ? c.functions.filter((f) => right.functions.includes(f.id)) : []);
  const MARK = { granted: '✓', complete: '✓', missing: '✗', closed: '✗', partial: '–', degraded: '–', unknown: '?', shut: '–', off: '–' };
  const said = (r: RightView) =>
    r.state === 'partial'
      ? t('kr.need.partial.of', { have: r.have ?? 0, of: r.of ?? 0 })
      : r.evidence === 'refused'
        ? t('kr.need.evidence.refused')
        : t(`krb.said.${r.state}` as 'krb.said.granted');

  // The last failure of the reading, worded by its kind; the cause itself follows only when the kind does not say it.
  const errorWords = $derived(c.err_kind === 'timeout' ? t('kr.read.error.timeout') : c.err_kind === 'partial' ? t('kr.read.error.partial', { err: c.err ?? '' }) : t('kr.read.error', { err: c.err ?? '' }));
  const readAt = $derived(c.read_at ? t('kr.read.at', { time: dateTime(c.read_at, true), age: duration(Math.max(0, now - c.read_at)) }) : t('kr.read.never'));
  const next = $derived(c.next_at && c.readable ? (c.next_at > now ? t('kr.read.next', { time: timeOfDay(c.next_at, true) }) : t('kr.read.soon')) : '');
</script>

{#snippet mark(state: keyof typeof MARK)}<span class="mark {state}" aria-hidden="true">{MARK[state]}</span>{/snippet}
{#snippet command(lines: readonly string[])}
  {#if closesOthers(lines.join('\n'))}<p class="warn small" data-testid="rights-closes-note">{t('wizard.rights.closes')}</p>{/if}
  {#each lines as line (line)}<code>{line}</code>{/each}
{/snippet}
{#snippet copier(id: string, lines: readonly string[], words: string)}
  <button type="button" class="act" onclick={() => copy(id, lines)}>{copied === id ? t('kr.copied') : words}</button>
{/snippet}

<div class="side" data-testid={`rights-current-${c.id}`}>
  <section>
    <h3>{t('frame.todo')}</h3>
    <p><Named text={todo} names={[c.account]} /></p>
  </section>

  <section class="what">
    {#if fn}
      <div data-testid="rights-detail-fn">
        <h4>
          {#if functionPicto[fn.id]}<CurveIcon name={functionPicto[fn.id]} size={18} testid={`rights-picto-${fn.id}`} />{/if}
          <span>{tk(`kr.fn.${fn.id}`)}</span>
        </h4>
        <p><b class="state {fn.state}" data-testid={`rights-state-${fn.id}`}>{tk(`kr.state.${fn.state}`)}</b> <span class="muted">· {tk(`kr.group.${fn.group}`)}</span></p>
        {#if fn.needs.length}
          <ul>
            {#each fn.needs as n, i (i)}
              <li data-testid={`rights-need-${fn.id}-${n.operation}-${n.resource}`} data-state={n.state} use:tip={bubble(n)}>
                {@render mark(n.state)}
                <button type="button" class="act" onclick={() => onread(readKey(n))}>{needLabel(n)}</button>{suffix(n)}
              </li>
            {/each}
          </ul>
        {:else}
          <p class="muted">{fn.group === 'service' ? t('kr.service.note') : t('kr.none')}</p>
        {/if}
        {#if fn.state === 'shut'}
          <p class="muted" data-testid={`rights-shut-${fn.id}`}>{t('kr.gestures.closed')}</p>
        {:else if (fn.state === 'degraded' || fn.state === 'closed') && needs(fn, 'missing', 'partial')}
          <p data-testid={`rights-lack-${fn.id}`}>{t(`kr.card.lacks.${fn.state}` as 'kr.card.lacks.closed', { needs: needs(fn, 'missing', 'partial') })}</p>
        {:else if fn.state === 'unknown' && needs(fn, 'unknown')}
          <p class="muted" data-testid={`rights-lack-${fn.id}`}>{t('kr.card.lacks.unknown', { needs: needs(fn, 'unknown') })}</p>
        {/if}
        <p class="muted" data-testid={`rights-effect-${fn.id}`}>{tk(`kr.eff.${fn.id}`)}</p>
        {#if fn.copy?.length}
          <div data-testid={`rights-acl-${fn.id}`}>
            {@render command(fn.copy)}
            <p class="muted small">{t('kr.acl.help')}</p>
            {@render copier(fn.id, fn.copy, t('krb.copy'))}
          </div>
        {/if}
      </div>
    {:else if right}
      {@const key = readKey(right)}
      <div data-testid="rights-detail-right">
        <h4>{@render mark(right.state)}<span>{onWords(right, t)}</span></h4>
        <p>{said(right)}</p>
        <ul>
          {#each hurts as f (f.id)}
            <li class="hurt">
              {@render mark(f.state)}
              <span>
                <button type="button" class="act" class:bad={f.state === 'closed'} onclick={() => onread(f.id)}>{tk(`kr.fn.${f.id}`)}</button>
                {#if f.state !== 'complete'}<small>{tk(`kr.state.${f.state}`)}</small>{/if}
              </span>
            </li>
          {/each}
        </ul>
        {#if right.copy?.length}
          {@render command(right.copy)}
          <p class="muted small">{t('kr.acl.help')}</p>
          {@render copier(key, right.copy, t('krb.copy'))}
        {/if}
      </div>
    {:else}
      <div data-testid="rights-detail-cluster">
        <ObjectDetail
          icon="cluster"
          title={c.name}
          rows={[
            { label: t('krb.cluster.account'), value: c.account ?? t('krb.account.unknown') },
            { label: 'Super.user', value: t(c.super_user === undefined ? 'krb.cluster.unsaid' : c.super_user ? 'krb.cluster.yes' : 'krb.cluster.no') },
            { label: t('krb.cluster.gestures'), value: t(c.actions ? 'krb.cluster.open' : 'krb.cluster.shut') },
          ]}
          links={[{ href: `/c/${enc(c.id)}` }]}
        />
        {#if c.missing.length}
          <div data-testid="rights-missing">
            <p><b>{t('kr.missing.title', { cluster: c.name })}</b></p>
            {#each lacking as f (f.id)}
              <p data-testid={`rights-missing-${f.id}`}>{t('kr.missing.fn', { fn: tk(`kr.fn.${f.id}`), state: tk(`kr.missing.state.${f.state}`), needs: needs(f, 'missing', 'partial') })}</p>
            {/each}
            {@render command(c.copy)}
            <p class="muted small">{t('kr.acl.help')}</p>
            <button type="button" class="act" onclick={() => copy('all', c.copy)} data-testid="rights-copy-all">{copied === 'all' ? t('kr.copied') : t('krb.copyAll')}</button>
          </div>
        {/if}
        {#if c.readable && c.read_at}
          <p class="muted small" data-testid="rights-sample">
            {c.groups_total === 0 ? t('kr.sample.none') : c.groups_asked < c.groups_total ? t('kr.sample', { asked: c.groups_asked, total: c.groups_total }) : t('kr.sample.all', { total: c.groups_total })}
            · {t('kr.topics', { n: c.topics })}
          </p>
        {/if}
      </div>
    {/if}
  </section>

  <section>
    <p class="muted small" data-testid="rights-read-at">
      {#if c.readable}{readAt}{next ? ` · ${next}` : ''}{:else}<span class="why" data-testid="rights-cannot" use:tip={t('kr.read.cannot')}>{readAt}</span>{/if}
    </p>
    {#if c.readable && c.err}
      <p class="bad small" data-testid="rights-error">{errorWords}</p>
    {/if}
    {#if failure}<p class="bad small" data-testid="rights-recheck-failure">{failure}</p>{/if}
    <span data-testid="rights-log-note" use:tip={`${t('kr.recheck.help')}\n${t('kr.note.log')}`}>
      <button type="button" class="act" onclick={onrecheck} disabled={rechecking || waitS > 0} data-testid="rights-recheck">{waitS ? t('kr.recheck.wait', { s: waitS }) : t('kr.recheck')}</button>
    </span>
    {#if fn || right}
      <button type="button" class="act" onclick={() => onread('cluster')} data-testid="rights-read-cluster">{c.name}</button>
    {/if}
  </section>
</div>

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s4);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  section + section {
    padding-top: var(--s4);
    border-top: 1px solid var(--border);
  }
  h3,
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  p {
    margin: 0 0 var(--s2);
  }
  ul {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  .hurt {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
  }
  small {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
  }
  .mark {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    border: 1.5px solid currentColor;
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 700;
    color: var(--muted);
  }
  .mark.granted,
  .mark.complete,
  .state.complete {
    color: var(--ok-ink);
  }
  .warn,
  .mark.partial,
  .mark.degraded,
  .state.degraded {
    color: var(--warn-ink);
  }
  .mark.missing,
  .mark.closed,
  .state.closed {
    color: var(--bad-ink);
  }
  code {
    display: block;
    margin: 0 0 var(--s2);
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
    white-space: pre-wrap;
  }
  section > .act {
    display: block;
    margin-top: var(--s2);
  }
  .act.bad {
    color: var(--bad-ink);
  }
  .why {
    text-decoration: underline dotted;
  }
  .small {
    font-size: var(--t1);
  }
</style>
