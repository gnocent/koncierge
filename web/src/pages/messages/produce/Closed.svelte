<script lang="ts">
  // Producing that is closed: the three things it takes and which one fails, who to ask, and what would be reached if it were open. The
  // request ready to send and the trial clusters where it can be done instead stand beside.
  import { untrack, type Snippet } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import { api } from '../../../lib/api';
  import type { ClusterMap } from '../../../lib/api/home';
  import type { TopicLog } from '../../../lib/api/messages';
  import type { TopicDetail } from '../../../lib/api/topics';
  import { clusters } from '../../../lib/clusters.svelte';
  import { loose } from '../../../lib/boldNames';
  import { copyText } from '../../../lib/clipboard';
  import { rate } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { enc, href } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import Say from '../Say.svelte';
  import Topics from '../Topics.svelte';
  import { openElsewhere } from './closed';
  import { groupsOf, LOG_MOST, placesOf } from './frame';
  import { closedTop } from './top';
  import Way from './Way.svelte';

  let { cluster, why, name, recent, onchoose, onadvice, ondetail, aside = $bindable() }: {
    cluster: string;
    why: 'role' | 'setting';
    name: string;
    recent: string[];
    onchoose: (name: string) => void;
    onadvice?: (text: string) => void;
    ondetail?: (detail: TopicDetail) => void;
    aside?: Snippet;
  } = $props();

  const info = $derived(clusters.byId(cluster));
  const label = $derived(info?.name ?? cluster);
  const operates = $derived(clusters.operates(cluster));
  const role = $derived(t(`role.${clusters.roleOn(cluster) ?? 'reader'}`));

  let detail = $state.raw<TopicDetail | null>(null);
  let map = $state.raw<ClusterMap | null>(null);
  let log = $state.raw<TopicLog | null>(null);
  $effect(() => {
    const [c, n] = [cluster, name];
    detail = map = null;
    if (!n) return;
    const ctrl = new AbortController();
    api.topic(c, n, undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && ((detail = r), ondetail?.(r))).catch(() => {});
    api.map(c, undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && (map = r)).catch(() => {});
    return () => ctrl.abort();
  });
  const asked = $derived((detail?.partitions ?? []).slice(0, LOG_MOST).map((p) => p.id).join(','));
  $effect(() => {
    const [c, n, ids] = [cluster, name, asked];
    log = null;
    if (!n || !ids) return;
    const ctrl = new AbortController();
    api.topicLogOf(c, n, ids.split(',').map(Number), undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && (log = r)).catch(() => {});
    return () => ctrl.abort();
  });
  const partitions = $derived(placesOf(detail, map));
  const groups = $derived(groupsOf(log));
  const missing = $derived(!!log?.groups_incomplete);
  const capped = $derived((detail?.partitions?.length ?? 0) > LOG_MOST ? LOG_MOST : 0);

  const figures = $derived(
    closedTop({ why, partitions: detail ? partitions.length : null, readers: groups?.length ?? null, readersMissing: missing, readersCapped: capped, rate: detail?.summary.rate, words: { t, tn } }),
  );
  const checks = $derived<{ id: string; ok: boolean; icon: Picto; title: string; sub: string }[]>([
    { id: 'role', ok: operates, icon: 'stamp', title: t('mprod.closed.role', { role }), sub: operates ? t('mprod.closed.on', { cluster: label }) : t('mprod.closed.needs') },
    { id: 'actions', ok: !!info?.actions, icon: 'controller', title: t(info?.actions ? 'mprod.closed.actions' : 'mprod.closed.actionsShut'), sub: t('mprod.closed.on', { cluster: label }) },
    { id: 'produce', ok: !!info?.actions_produce, icon: 'gesture', title: t(info?.actions_produce ? 'mprod.closed.produce' : 'mprod.state.closed'), sub: info?.actions_produce ? t('mprod.closed.on', { cluster: label }) : t('mprod.closed.shut') },
  ]);
  // Opening is the start-up file; a role is asked of the team of the topic, else of who administers.
  const who = $derived(
    why === 'setting'
      ? { title: t('mprod.closed.who'), sub: t('mprod.closed.whoSub') }
      : detail?.summary.team
        ? { title: t('mprod.closed.team', { team: detail.summary.team }), sub: t('mprod.closed.teamSub') }
        : { title: t('mprod.closed.admin'), sub: t('mprod.closed.adminSub') },
  );
  const request = $derived(t(operates ? 'msgs.produce.requestOpen' : 'msgs.produce.request', { cluster: label, topic: name || '…' }));
  const others = $derived(openElsewhere(clusters.list, cluster, (id) => clusters.operates(id)));
  let copied = $state<boolean | null>(null);
  $effect(() => {
    const [c, w, more] = [label, why, others.length > 0];
    untrack(() => onadvice?.(t(`mprod.advice.closed.${w}${more ? 'Else' : ''}`, { cluster: c })));
  });
  $effect(() => {
    aside = side;
    return () => (aside = undefined);
  });

  let open = $state('');
  const pieces = $derived([
    { id: 'messages', lead: t('mprod.say.produce'), icon: 'messages' as const, title: tn('mprod.say.messages', 1), sub: '' },
    { id: 'topic', lead: t('mprod.say.into'), icon: 'cylinder' as const, title: name || t('mprod.say.aTopic'), sub: !name ? t('mprod.say.toPick') : detail?.summary.rate === undefined ? '' : `${rate(detail.summary.rate)} msg/s`, cut: 'name' as const },
  ]);
  function choose(n: string) {
    open = '';
    onchoose(n);
  }
</script>

{#snippet side()}
  {#each others as c (c.id)}
    <p><a href={href(`/c/${enc(c.id)}/messages`, { topic: name || undefined, mode: 'produce' })} data-testid={`messages-produce-on-${c.id}`}>{t('msgs.produce.on', { cluster: c.name })}</a></p>
  {/each}
  <p><button type="button" class="btn" use:tip={request} onclick={async () => (copied = await copyText(loose(request)))} data-testid="messages-produce-request-copy">{t('msgs.produce.copy')}</button></p>
  {#if copied !== null}<p role="status">{t(copied ? 'msgs.produce.copied' : 'msgs.produce.notCopied')}</p>{/if}
  <!-- A clipboard that refuses leaves the request to be selected by hand. -->
  {#if copied === false}<p>{request}</p>{/if}
{/snippet}

<Say {pieces} cost={['', '']} go={t('mprod.act.preview')} off why={t('mprod.state.closed')} testid="action-preview-button" bind:open ongo={() => {}}>
  {#snippet panel(id)}
    {#if id === 'topic'}
      <Topics {cluster} {recent} chosen={name} panel onchoose={choose} />
    {:else}
      <p>{t('mprod.state.closed')}</p>
    {/if}
  {/snippet}
</Say>

{#if name}
  <Indicators items={figures.items} verdict={figures.verdict} testid="produce-top" />
{/if}

<Card testid="messages-produce" plein>
  <div class="closed">
    <div class="need">
      <p class="reason" data-testid="messages-produce-closed">
        {operates ? t('msgs.produce.closed', { cluster: label }) : t('msgs.produce.role', { cluster: label, role })}
      </p>
      <p class="three">{t('mprod.closed.three')}</p>
      <ul>
        {#each checks as c (c.id)}
          <li class:no={!c.ok} data-testid={`messages-produce-check-${c.id}`} data-ok={c.ok}>
            <CurveIcon name={c.icon} size={28} />
            <span><b>{c.title}</b><small>{c.sub}</small></span>
            <i aria-hidden="true">{c.ok ? '✓' : '✗'}</i>
          </li>
        {/each}
      </ul>
      <p class="ask"><span aria-hidden="true">↓</span> {t('mprod.closed.ask')}</p>
      <div class="who" data-testid="messages-produce-who"><CurveIcon name="people" size={28} /><span><b>{who.title}</b><small>{who.sub}</small></span></div>
    </div>
    {#if name}
      <div class="path"><div class="fill"><Way {partitions} from={[]} {groups} {missing} {capped} /></div></div>
    {:else}
      <div class="path" data-testid="messages-pick"><Topics {cluster} {recent} onchoose={choose} /></div>
    {/if}
  </div>
</Card>

<style>
  .closed {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s4);
    height: 100%;
    min-height: 0;
    padding: var(--s3);
    overflow: auto;
  }
  .need {
    flex: 1 1 18rem;
    max-width: 26rem;
  }
  .path {
    flex: 3 1 24rem;
    min-width: 0;
    min-height: 22rem;
    position: relative;
  }
  /* The way takes the height it is given: it never makes the card grow. */
  .fill {
    position: absolute;
    inset: 0;
    overflow-y: auto;
  }
  p {
    margin: 0 0 var(--s2);
  }
  .reason,
  .three,
  small {
    font-size: var(--t1);
    color: var(--muted);
  }
  ul {
    display: grid;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li,
  .who {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  li span,
  .who span {
    flex: 1;
    min-width: 0;
  }
  b,
  small {
    display: block;
  }
  li i {
    color: var(--ok-ink);
    font-style: normal;
    font-weight: 600;
  }
  li.no {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  li.no i,
  li.no small {
    color: var(--bad-ink);
  }
  .ask {
    margin: var(--s2) var(--s4);
    font-weight: 600;
  }
  .ask span {
    color: var(--bad-ink);
  }
</style>
