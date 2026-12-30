<script lang="ts">
  import Ways from '../../components/frame/Ways.svelte';
  import { countsOf, unsent, type cut } from './read.ts';
  // The right-hand column under the advice: the recipient picked and what can be done for it, then its mails as they went, their text on demand.
  import { api, type MessageRecipient, type MessageSent } from '../../lib/api';
  import type { ChannelTrial } from '../../lib/api/alerts';
  import { messageTitle, reasonOf, type Failure } from './failure.ts';
  import type { Line } from './read.ts';
  import { clusters } from '../../lib/clusters.svelte';
  import { timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { channelName, clustersOf, outcomeOf } from './sent.ts';
  import { session } from '../../lib/session.svelte';

  interface Props {
    line?: Line;
    name: string;
    span: string;
    failure?: Failure;
    picked: MessageSent[];
    recipients: MessageRecipient[];
    /** The draft a mail came from, 0 when it is gone. */
    draftOf: (mail: number) => number;
    short?: (col: Parameters<typeof cut>[2]) => boolean;
  }
  let { line, name, span, failure, picked, recipients, draftOf, short = () => false }: Props = $props();
  const counts = $derived(line && countsOf(line, short));
  /** The messages given up (approval, event) of the recipient or genre, the last first. */
  const lostOf = $derived(line ? line.items.flatMap((i) => (i.message ? [i.message] : [])).sort((a, b) => b.at - a.at) : []);

  let texts = $state<number[]>([]);
  $effect(() => {
    void picked;
    texts = [];
  });
  const say = (k: string, v?: Record<string, string>) => t(k as Key, v);
  const to = (ch: string) => channelName(ch, recipients, say);

  // The channels are one setting for all the clusters: any cluster operated opens them.
  const operated = $derived(clusters.list.find((c) => clusters.operates(c.id))?.id);
  const broken = $derived(line?.channel && line.tone === 'bad' && !line.channel.gone ? line.channel : undefined);
  let trial = $state<{ channel: string; res?: ChannelTrial; error?: string }>();
  async function tryOut(channel: string) {
    trial = { channel };
    try {
      trial = { channel, res: await api.channelTest(channel) };
    } catch (e) {
      trial = { channel, error: e instanceof Error ? e.message : String(e) };
    }
  }
  const trying = $derived(!!trial && !trial.res && !trial.error);
</script>

{#if line}
  <h3>{name}</h3>
  <dl data-testid="mails-line">
    {#if line.channel}<dt>{t(`mlb.kind.${line.channel.kind}`)}</dt><dd>{line.channel.gone ? t('mlb.row.gone') : line.channel.addresses ? tn('mlb.row.addresses', line.channel.addresses) : ''}</dd>{/if}
    {#if failure?.since}<dt>{t('mlb.detail.since')}</dt><dd class="bad">{timeOfDay(failure.since)}</dd>{/if}
    {#if line.waiting}<dt>{t('mlb.detail.waiting')}</dt><dd class="bad">{counts!.waiting.text}</dd>{/if}
    {#if line.lost}<dt>{t('mlb.detail.lost')}</dt><dd class="bad" data-testid="mails-lost">{counts!.lost.text}</dd>{/if}
    {#if line.refused}<dt>{t('mlb.key.refused')}</dt><dd class="bad">{counts!.refused.text}</dd>{/if}
    {#if !unsent(line)}<dt>{span}</dt><dd>{tn('mlb.row.sent', line.sent, { n: counts!.sent.text })}</dd>{/if}
    {#if line.held}<dt></dt><dd>{tn('mlb.row.held', line.held, { n: counts!.held.text })}</dd>{/if}
    {#if line.channel?.last}<dt></dt><dd>{t('mlb.row.last', { at: timeOfDay(line.channel.last) })}</dd>{/if}
  </dl>
  <div class="acts">
    {#if broken}
      <button type="button" class="act" disabled={!operated || trying} title={operated ? undefined : t('mlb.act.test.closed')} data-testid="mails-test" onclick={() => tryOut(broken.id)}>{t('mlb.act.test')}</button>
    {/if}
  </div>
  <Ways
    ways={[
      ...(broken && session.info?.super && operated ? [{ href: href(`/c/${encodeURIComponent(operated)}/alerts`, { view: 'channels' }) }] : []),
      ...(failure?.alert ? [{ href: href(`/c/${encodeURIComponent(failure.alert.cluster)}/alerts`, { a: String(failure.alert.id) }) }] : []),
    ]}
  />
  {#if trial && trial.channel === line.key}
    <p class="small" role="status" data-testid="mails-test-result">
      {#if trial.error}{trial.error}{:else if !trial.res}{t('common.loading')}{:else if trial.res.ok}{t('mlb.act.test.ok')}{:else}{t('mlb.act.test.failed')} {t(`al.reason.${trial.res.reason ?? 'other'}`)}{/if}
    </p>
  {/if}
{/if}

{#each lostOf as m, k (k)}
  {@const title = messageTitle(m, say)}
  <div class="one" data-testid="lost-message" data-state="failed" role="group" aria-label={title}>
    <b class="title">{title}</b>
    {#if m.kind === 'approval' && m.approval}
      <div class="small muted">{timeOfDay(m.at)}, {m.cluster}</div>
      <div class="small" data-testid="lost-nothing">{t('mlb.lost.nothing', { cause: t(`al.reason.${reasonOf(m.error)}`) })}</div>
      <a class="open" data-testid="lost-link" href={href(`/c/${encodeURIComponent(m.cluster)}/approvals`, m.approval.id ? { approval: String(m.approval.id) } : {})}>{t('mlb.lost.open')} ↗</a>
    {:else}
      <div class="small muted">{timeOfDay(m.at)}</div>
      <div class="small bad">{t(`al.reason.${reasonOf(m.error)}`)}</div>
      <div class="small">{t('mlb.fail.givenUp')}</div>
      <Ways ways={[{ href: `/c/${encodeURIComponent(m.cluster)}/${m.kind === 'approval' ? 'approvals' : 'events'}`, testid: 'lost-link' }]} />
    {/if}
  </div>
{/each}

{#each picked as m (m.id)}
  <div class="one" data-testid="sent-line" data-state={m.state} role="group" aria-label={m.subject}>
    <b data-testid="sent-subject">{m.subject}</b>
    <div class="small muted" data-testid="sent-info">{t('compose.sent.line', { when: timeOfDay(m.at), author: m.author, to: m.channels.map(to).join(', ') || '—', addresses: tn('compose.sent.addresses', m.recipients.length, { n: m.recipients.length }), photos: tn('compose.sheet.photos', m.pieces.length, { n: m.pieces.length }) })}</div>
    <div class="small" data-testid="sent-outcome">{outcomeOf(m, say)}</div>
    {#if texts.includes(m.id)}<pre data-testid="sent-text">{m.text}</pre>{/if}
    <div class="acts">
      {#if m.state === 'failed' && draftOf(m.id)}<a class="act" data-testid="mails-resend" href={href('/courriers', { draft: String(draftOf(m.id)) })}>{t('mlb.act.resend')}</a>{/if}
      <button type="button" class="act" aria-expanded={texts.includes(m.id)} data-testid="sent-text-btn" onclick={() => (texts = texts.includes(m.id) ? texts.filter((x) => x !== m.id) : [...texts, m.id])}>{t('compose.sent.text')}</button>
    </div>
    <Ways
      ways={[
        ...m.about.map((a) => ({ href: `/c/${encodeURIComponent(a.cluster)}/alerts?a=${a.episode}`, more: m.about.length > 1 ? `${a.cluster} n° ${a.episode}` : undefined, testid: 'sent-alert-link' })),
        ...clustersOf(m).map((o) => ({ href: o.link, name: o.label, testid: 'sent-object-link' })),
      ]}
    />
  </div>
{/each}

<style>
  h3 { margin: 0 0 var(--s2); font-size: var(--t3); overflow-wrap: anywhere; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: var(--s1) var(--s3); margin: 0 0 var(--s3); font-size: var(--t2); }
  dt { color: var(--muted); }
  dd { margin: 0; text-align: right; overflow-wrap: anywhere; }
  .bad { color: var(--bad); font-weight: 600; }
  .acts { display: flex; flex-wrap: wrap; gap: var(--s2); margin-bottom: var(--s2); }
  .acts:empty { display: none; }
  .act { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .one { padding: var(--s2) var(--s3); margin-top: var(--s2); border: 1px solid var(--border); border-left: 4px solid var(--ok); border-radius: var(--r1); background: var(--panel); overflow-wrap: anywhere; }
  .title { display: block; overflow-wrap: anywhere; }
  .open { display: inline-block; margin-top: var(--s1); font-size: var(--t2); color: var(--accent); }
  .one[data-state='failed'] { border-left-color: var(--bad); }
  .one[data-state='unknown'], .one[data-state='sending'] { border-left-color: var(--warn); }
  pre { white-space: pre-wrap; margin: var(--s2) 0; font-size: var(--t1); }
  .one .acts { margin: var(--s2) 0 0; }
</style>
