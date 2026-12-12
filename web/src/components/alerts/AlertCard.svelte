<script lang="ts">
  // One alert going on, as a line of the frieze: its severity, what it is about, since when, its address-less reference and the
  // buttons. The alerts linked to a root, with the claim form, are in its sheet too. The steps, the channels, the reminder, the address, the photo and the slope per object are in its sheet (AlertFacts).
  // The data-testid, data-id and data-state are those that the specs have always read, and the text "type · subject" is kept.
  import { channelLabel, cutMiddle, statusOf } from '../../lib/alerts';
  import { pauseReason, replayReason } from '../../lib/actions';
  import type { FollowedAlert, Issue } from '../../lib/api';
  import { dateTime, duration, num, timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import { ruleUnitValue } from '../../lib/rules';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import type { Snippet } from 'svelte';

  let {
    alert: a,
    cluster,
    now,
    issue,
    actions,
  }: {
    alert: FollowedAlert;
    cluster: string;
    now: number;
    /** The live problem of a rule with added conditions: what each condition reads on each object. */
    issue?: Issue;
    /** The buttons at the right of the title. */
    actions?: Snippet;
  } = $props();

  const heldWith = $derived(a.link && !a.link.ended ? a.link : undefined);
  const phase = $derived(a.gone ? 'ending' : heldWith?.held.length ? 'held' : a.notified ? 'notified' : 'waiting');
  const ep = $derived(a.episode);
  const status = $derived(statusOf(a));
  const title = $derived(
    `${tk(`alerts.kind.${a.kind}`, {}, a.kind)}${a.subject ? ` · ${a.kind === 'move_paused' ? pauseReason(a.subject) : a.kind === 'replay_paused' ? replayReason(a.subject) : a.subject}` : ''}`,
  );
  const holds = (op: string, v: number, limit: number) => (op === '<' ? v < limit : op === '<=' ? v <= limit : op === '>' ? v > limit : v >= limit);
  const names = $derived((a.items ?? []).slice(0, 3));
  // What each condition reads on the objects named: the main one, then those added, each in the unit of its metric.
  const readings = $derived.by(() => {
    const r = issue?.rule;
    if (!r?.and?.length) return [];
    const live = new Map((issue?.items ?? []).map((o) => [o.name, o]));
    return names.flatMap((n) => {
      const o = live.get(n);
      if (!o || o.reading === undefined) return [];
      const conds = [{ metric: r.metric, op: r.op, value: r.value, unit: r.unit, reading: o.reading }, ...(r.and ?? []).map((c, i) => ({ ...c, reading: o.added?.[i] }))];
      return [{ name: n, conds }];
    });
  });
</script>

<article class="al {a.severity}" class:joined={a.diagnosis || a.comment} data-testid="alert" data-linked={a.linked?.length || undefined} data-id={a.id} data-state={phase} data-status={ep ? status : 'young'}>
  <div class="top">
    <div class="id">
      <div class="t">
        <span class="severity {a.severity}">{t(`events.severity.${a.severity}` as Key)}</span>
        <b class="what" data-testid="alert-title">{title}</b>
        {#if ep}<span class="ref mono muted" data-testid="alert-ref">{ep.ref}</span>{/if}
        {#if a.silenced}<span class="badge" use:tip={t('al.card.silenced.tip')} data-testid="alert-silenced">{t('al.card.silenced')}</span>{/if}
        {#if a.expected}<a class="badge" href={`/c/${enc(cluster)}/operations?op=${a.expected.operation}`} use:tip={t('operation.mark.alert.title')} data-testid="alert-expected">{t('operation.mark.alert', { kind: a.expected.kind ? t(`operation.kind.${a.expected.kind}` as Key).toLowerCase() : t('operation.mark.alert.generic', { id: a.expected.operation }) })}</a>{/if}
        {#if a.link}
          {@const rootName = `${tk(`alerts.kind.${a.link.root_kind}`, {}, a.link.root_kind)}${a.link.root_subject ? ` · ${cutMiddle(a.link.root_subject, 30)}` : ''}`}
          <span class="badge linkmark" data-testid="alert-link-mark" data-ended={a.link.ended} data-held={a.link.held.length > 0}>
            {a.link.ended ? (a.link.root_ended ? t('al.link.was.at', { root: rootName, at: timeOfDay(a.link.root_ended) }) : t('al.link.was', { root: rootName })) : t('al.link.mark', { root: rootName })}{#if !a.link.ended && a.link.held.length} · {t('al.link.held', { channels: a.link.held.map(channelLabel).join(', ') })}{/if}
            <a data-go class="act" href={`/c/${enc(cluster)}/alerts?a=${a.link.root_episode}`} title={t('al.link.root')} aria-label={t('al.link.root')} data-testid="alert-link-root">↗</a>
          </span>
        {/if}
      </div>
      <div class="o">
        <span class="objects mono" data-testid="alert-objects">
          {#each names as n, i}{i ? ', ' : ''}<span title={n}>{cutMiddle(n)}</span>{/each}{a.total > names.length ? ` +${num(a.total - names.length)}` : ''}
        </span>
        <a data-go class="act" href={`/c/${enc(cluster)}?focus=${enc(a.id)}`} title={t('al.card.object')} aria-label={t('al.card.object')} data-testid="alert-focus">↗</a>
      </div>
      {#each readings as o (o.name)}
        <span class="conds small" data-testid="alert-conditions" data-object={o.name}>
          {#each o.conds as c, i}<span data-testid="alert-condition" data-held={c.reading !== undefined && holds(c.op, c.reading, c.value)}>{i ? ' · ' : ''}{c.metric} {c.reading === undefined ? t('al.card.cond.none') : ruleUnitValue(c.unit, c.reading)} <span class="muted">({c.op} {ruleUnitValue(c.unit, c.value)})</span></span>{/each}
        </span>
      {/each}
      <span class="muted small" data-testid="alert-opened">{t('al.card.opened', { at: dateTime(a.since), ago: duration(now - a.since) })}{#if ep?.closed} · {t('al.closed.at', { at: dateTime(ep.closed) })}{/if}</span>
    </div>
    <div class="acts">
      {#if actions}{@render actions()}{/if}
    </div>
  </div>

</article>

<style>
  .conds {
    display: block;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .al {
    --sevc: var(--series-4, #6b7fd7);
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    margin: 0 0 var(--s2);
    padding: var(--s2) var(--s3) var(--s2);
    background: var(--panel);
    border: 1px solid var(--border);
    border-left: 4px solid var(--sevc);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
  }
  .al.severe {
    --sevc: var(--bad);
  }
  .al.warn {
    --sevc: var(--warn);
  }
  .top {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s3);
    align-items: flex-start;
  }
  .id {
    flex: 1 1 17rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .t {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2);
    font-size: var(--t3);
  }
  .o {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .objects {
    overflow-wrap: anywhere;
    font-size: var(--t1);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    align-items: center;
    justify-content: flex-end;
  }
  .small {
    font-size: var(--t1);
  }
</style>
