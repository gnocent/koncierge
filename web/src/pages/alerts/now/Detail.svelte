<script lang="ts">
  // The alert chosen in the drawing: its whole name, what is measured, its sending, the gesture to take it and the ways out.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import Around from '../../../components/frame/Around.svelte';
  import { targetOf } from '../../../lib/around';
  import { pauseReason, replayReason } from '../../../lib/actions';
  import { objectPath } from '../../../lib/objectPath';
  import { session } from '../../../lib/session.svelte';
  import { measureSaid, metricSaid } from '../../../lib/alertMeasure';
  import { channelLabel, cutMiddle, statusOf } from '../../../lib/alerts';
  import type { ChannelSetting, FollowedAlert, Issue } from '../../../lib/api';
  import { duration, num, quoted } from '../../../lib/format';
  import { when } from '../../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../../lib/i18n';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { ruleUnitValue, signedPercent } from '../../../lib/rules';
  import { conditions } from './conds';
  import { sentSaid } from '../sent';
  import type { Take } from '../take.svelte';
  import { PICTOS } from './pictos';
  import type { WriteWords } from '../../../lib/writes/said';
  import { isWriteAlert, writeAlertRows, type WriteFacts } from '../../../lib/writes/alertSaid';
  import { objectOfAlert } from '../../../lib/alertKinds';
  import { atTime, objectSaid, timeSaid } from './top';

  let {
    alert: a,
    cluster,
    now,
    channels,
    issue,
    facts,
    take,
    busy,
    writeBlocked,
    canTake,
    onopen,
    closed = false,
  }: {
    alert: FollowedAlert;
    cluster: string;
    now: number;
    channels: ChannelSetting[];
    /** The live problem of a rule with added conditions: what each condition reads on each object. */
    issue?: Issue;
    /** What makes the writes wait, for an alert of the writes. */
    facts?: WriteFacts;
    take: Take;
    busy: boolean;
    writeBlocked: boolean;
    canTake: boolean;
    /** The word is about to be typed: the alert is opened by its address. */
    onopen: (episode: number) => void;
    /** Over: read by its address, without the gesture nor the next sending. */
    closed?: boolean;
  } = $props();

  const words = { t, tn };
  const base = $derived(`/c/${enc(cluster)}`);
  const ep = $derived(a.episode);
  const about = $derived(objectOfAlert(a));
  const kind = $derived(tk(`alerts.kind.${a.kind}`, {}, a.kind));
  const subject = $derived(!a.subject ? '' : a.kind === 'move_paused' ? pauseReason(a.subject) : a.kind === 'replay_paused' ? replayReason(a.subject) : a.subject);
  const said = $derived(measureSaid(a, tn(`anow.objects.${about?.kind ?? 'cluster'}` as Parameters<typeof tn>[0], a.total), now, words));
  const sent = $derived(sentSaid(a, channels, now, words));
  // A broker is served by its number alone.
  const names = $derived((a.items ?? []).slice(0, 3).map((n) => (about?.kind === 'broker' && /^\d+$/.test(n) ? t('anow.name.broker', { name: n }) : n)));
  const wa = $derived(isWriteAlert(a));
  const wrows = $derived(wa ? writeAlertRows(a, facts, words as unknown as WriteWords) : { head: [], tail: [] });
  const phase = $derived(a.gone ? 'ending' : a.link && !a.link.ended && a.link.held.length ? 'held' : a.notified ? 'notified' : 'waiting');

  type Row = { label: string; value: string; tone?: 'warn' | 'bad'; testid?: string; whole?: boolean };
  const rows = $derived.by(() => {
    const l: Row[] = [
      { label: t('anow.det.alert'), value: wa ? t(`wr.alert.name.${a.subject}` as Key) : `${kind}${a.subject ? ` · ${subject}` : ''}`, testid: 'alert-title', whole: true },
      ...(wa && wrows.head.length ? wrows.head : [{ label: t('anow.det.measure'), value: said.measured ? said.text : t('anow.unmeasured'), whole: true }]),
      { label: t('anow.det.severity'), value: t(`events.severity.${a.severity}` as Key), tone: a.severity === 'severe' ? 'bad' : 'warn' },
    ];
    // A lone object that the title names is not said a second time.
    if (names.length && !(a.total === 1 && names[0] === objectSaid(a, words) && cutMiddle(names[0]) === names[0])) l.push({ label: t('anow.det.objects'), value: `${names.map((n) => cutMiddle(n)).join(', ')}${a.total > names.length ? ` +${num(a.total - names.length)}` : ''}`, testid: 'alert-objects', whole: true, ...(names.some((n) => cutMiddle(n) !== n) ? { title: names.join(', ') } : {}) });
    // The writes say since when they are slow: the screens say the same.
    const began = wa && a.subject === 'slow_writes' && facts?.since ? facts.since : a.problem_since;
    const older = began && began < a.since ? ` · ${t('anow.det.problemSince', { at: when(began / 1000, now / 1000) })}` : '';
    // Not lasted long enough to be an alert: seen, not opened yet.
    l.push({ label: t(ep ? 'anow.det.opened' : 'anow.det.seen'), value: `${atTime(a.since, now)} (${duration((closed ? (a.gone ?? now) : now) - a.since)})${older}`, testid: 'alert-opened', whole: !!older });
    l.push(...wrows.tail);
    if (a.link) {
      const root = `${tk(`alerts.kind.${a.link.root_kind}`, {}, a.link.root_kind)}${a.link.root_subject ? ` · ${cutMiddle(a.link.root_subject, 30)}` : ''}`;
      const text = a.link.ended ? (a.link.root_ended ? t('al.link.was.at', { root, at: timeSaid(a.link.root_ended, now) }) : t('al.link.was', { root })) : t('al.link.mark', { root });
      const held = !a.link.ended && a.link.held.length ? ` · ${t('al.link.held', { channels: a.link.held.map(channelLabel).join(', ') })}` : '';
      l.push({ label: t('anow.det.link'), value: text + held, testid: 'alert-link-mark', whole: true });
    } else if (a.follows) l.push({ label: t('anow.det.link'), value: t(`anow.det.link.${a.follows.how}` as Key) });
    if (closed && a.gone) l.push({ label: t('al.step.closed'), value: atTime(a.gone, now) });
    if (!closed) l.push({ label: t('anow.det.sent'), value: sent.text, tone: sent.tone === 'fail' ? 'bad' : undefined, whole: true });
    if (!closed && sent.next) l.push({ label: t('anow.det.next'), value: `${atTime(sent.next.at, now)}, ${sent.next.channel}`, testid: 'alert-next' });
    if (a.silenced) l.push({ label: t('anow.det.silence'), value: a.silence ? atTime(a.silence.until, now) : t('al.card.silenced'), testid: 'alert-silenced' });
    if (ep?.taken) l.push({ label: t('anow.det.who'), value: `${ep.taken.by}, ${atTime(ep.taken.at, now)}${ep.taken.note ? ` · ${quoted(ep.taken.note)}` : ''}`, whole: true });
    if (ep) l.push({ label: t('anow.det.ref'), value: ep.ref, testid: 'alert-ref' });
    return l;
  });

  // The rule of the alert, as the screen of the rules opens it; a crossed threshold is yours or one of the shipped ones.
  const thresholdShipped = $derived(a.kind === 'rule_crossed' && !!tk(`rules.thr.${a.subject}.title`, {}, ''));
  const own = $derived(a.kind === 'rule_crossed' && a.subject && !thresholdShipped ? a.subject : '');
  const ruleAt = $derived(own ? `rule:${own}` : a.kind !== 'rule_crossed' ? `shipped:${a.kind}` : thresholdShipped ? `shipped:${a.subject}` : undefined);
  const page = $derived(about?.name ? objectPath(base, about.kind, about.name) : undefined);
  // The box of the links of its object, where it has one.
  const boxed = $derived.by(() => {
    const target = (about?.n ?? 1) > 1 ? undefined : targetOf(about?.kind ?? '', about?.name);
    // An alert of the writes leads to the choice Write of Health; that of the copies, to the Replicas as well.
    return target?.kind === 'broker' && wa ? { ...target, write: { copies: facts?.step === 'copies' } } : target;
  });

  const links = $derived([
    ...(a.link ? [{ href: href(`${base}/alerts`, { a: a.link.root_episode }), more: t('xway.root'), testid: 'alert-link-root' }] : a.follows ? [{ href: href(`${base}/alerts`, { a: a.follows.episode }), more: t('xway.cause') }] : []),
    // The page of the object when it has one; a broker is named by its address, not by its number alone.
    ...(boxed ? [] : [page ? { href: href(page), name: about!.kind === 'broker' ? undefined : about!.name, testid: 'alert-focus' } : { href: href(base, { focus: a.id }), more: about?.name, testid: 'alert-focus' }]),
    ...(ruleAt ? [{ href: href(`${base}/alerts`, { view: 'rules', lu: ruleAt }), name: t('gsettings.d.rule'), more: t('ways.ofAlerts'), icon: 'bell' as const, testid: 'alert-rule' }] : []),
    { href: href(`${base}/events`, { at: a.since + 30 * 60_000, win: '1h' }), more: t('xway.moment'), title: t('al.events.tip'), testid: 'alerts-events-link' },
    ...(a.expected ? [{ href: href(`${base}/operations`, { op: a.expected.operation }), name: t('operation.mark.alert', { kind: a.expected.kind ? t(`operation.kind.${a.expected.kind}` as Key).toLowerCase() : t('operation.mark.alert.generic', { id: a.expected.operation }) }), testid: 'alert-expected' }] : []),
  ]);

  const claiming = $derived(!!ep && take.claiming === ep.id);
  const actions = $derived([
    ...(ep && canTake && !a.gone && !claiming ? [{ text: take.label(a), primary: !ep.taken, shut: writeBlocked ? t('al.write.off') : undefined, testid: 'alert-take', onclick: () => (take.open(ep.id), onopen(ep.id)) }] : []),
    // Only a rule of yours has an editor, and only a super administrator writes it.
    ...(own && !closed && !a.gone && session.info?.super ? [{ text: t('xway.editRule'), onclick: () => router.go(href(`${base}/alerts`, { view: 'rules', edit: own })) }] : []),
  ]);

  // What each condition of a rule reads on the objects named: the main one, then those added.
  const readings = $derived.by(() => {
    const r = issue?.rule;
    if (!r?.and?.length) return [];
    const live = new Map((issue?.items ?? []).map((o) => [o.name, o]));
    return names.flatMap((n) => {
      const o = live.get(n);
      if (!o || o.reading === undefined) return [];
      return [{ name: n, conds: conditions(r, o) }];
    });
  });
</script>

<div data-testid="alert-head" data-id={a.id} data-state={phase} data-status={ep ? statusOf(a) : 'young'}>
  {#snippet box()}<Around {cluster} target={boxed!} keep={href} at={undefined} testids={{ selfTestid: 'alert-focus' }} extra={wa && about?.name ? [{ href: href(`/c/${enc(cluster)}`, { by: 'write', lu: `broker:${about.name}` }), testid: 'alert-write-map' }] : []} />{/snippet}
  <ObjectDetail icon={PICTOS[about?.kind ?? 'cluster']} title={objectSaid(a, words)} sub={closed ? t('al.closed.title') : undefined} {rows} {links} {actions} around={boxed ? box : undefined}>
    {#snippet below()}
      {#if writeBlocked}<p class="banner warn" data-testid="alert-sheet-write-blocked">{t('al.write.banner')}</p>{/if}
      {#each readings as o (o.name)}
        <p class="conds" data-testid="alert-conditions" data-object={o.name}>
          {#each o.conds as c, i}<span data-testid="alert-condition" data-held={c.held}>{i ? ' · ' : ''}{metricSaid(c.metric, c.reading, c.unit, words)} <span class="muted">({#if c.relative}{c.change === undefined ? t('anow.unmeasured') : signedPercent(c.change)}, {c.op} {signedPercent(c.value)}{:else}{c.op} {ruleUnitValue(c.unit, c.value)}{/if})</span></span>{/each}
        </p>
      {/each}
      {#if ep && claiming}
        <form class="claimform" onsubmit={(e) => (e.preventDefault(), take.one(a))} data-testid="alert-claim">
          <label>{t('al.take.word')}<!-- svelte-ignore a11y_autofocus --><input bind:value={take.word} maxlength="200" autofocus data-testid="alert-claim-word" /></label>
          <button type="submit" class="go2" disabled={busy} data-testid="alert-claim-go">{t('al.take.go')}</button>
          <button type="button" onclick={() => (take.claiming = null)} data-testid="alert-claim-cancel">{t('al.take.cancel')}</button>
          <p class="muted">{t('al.take.help')}</p>
          {#if take.failure}<p class="banner warn">{take.failure}</p>{/if}
        </form>
      {/if}
      {#if ep && take.note?.ep === ep.id}<p class="banner warn" data-testid="alert-take-fallback">{take.note.text}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  .conds {
    overflow-wrap: anywhere;
  }
  .claimform {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: flex-end;
    margin: var(--s2) 0;
  }
  .claimform label {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    flex: 1 1 100%;
    font-size: var(--t1);
    color: var(--muted);
  }
  .claimform p {
    flex-basis: 100%;
    margin: 0;
    font-size: var(--t1);
  }
</style>
