<script lang="ts">
  // The column at the right of the Flow tab: one topic of the connector, or one of the other consumer groups that read them.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { bytes } from '../../../lib/format';
  import { count, kilo } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc } from '../../../lib/router.svelte';
  import { allJudged, amount, blocked, isLate, topicsOf, unsent } from './facts';
  import { ageSaid, atLeast, delayWord, lossDate } from './say';
  import { speed } from './Parts.svelte';
  import { delaySaid, rowsOf, worstOf } from './table';

  let { connector: c, chosen, base, reads, alerthref }: {
    connector: Connector;
    chosen: { topic: string } | { group: string } | { rest: string[] };
    base: string;
    /** One may read the messages of this cluster. */
    reads: boolean;
    alerthref?: string;
  } = $props();

  const words = { t, tn };
  /** Seconds: what the dates are reckoned from. */
  const read = $derived(c.at / 1000);
  const rest = $derived('rest' in chosen ? chosen.rest : undefined);
  const sink = $derived(c.type === 'sink');
  const topics = $derived(topicsOf(c));
  const at = $derived('topic' in chosen ? topics.find((x) => x.flow.topic === chosen.topic) : undefined);
  const row = $derived(at && rowsOf(c).find((r) => r.topic === at.flow.topic && (!sink || r.own)));
  const group = $derived('group' in chosen ? chosen.group : undefined);
  /** The topics the chosen group reads, with its reading of each. */
  const on = $derived(topics.flatMap((x) => x.others.filter((r) => r.group === group).map((r) => ({ topic: x.flow.topic, ...r }))));
  const failed = $derived(c.state === 'FAILED' || c.tasks.some((x) => x.state === 'FAILED'));

  type Line = { label: string; value: string; tone?: 'bad'; testid?: string };
  const unread = () => t('cflow.loss.unread');
  const line = (label: string, value: string | null, bad = false, testid?: string): Line => ({ label, value: value ?? unread(), ...(bad ? { tone: 'bad' as const } : {}), ...(testid ? { testid } : {}) });
  function others(): Line {
    const label = t('cflow.chosen.others');
    const total = at!.flow.readers_total === undefined ? undefined : at!.flow.readers_total - (at!.own ? 1 : 0);
    if (total === undefined) return line(label, null);
    const f = at!.flow;
    if (!total) return line(label, f.readers_partial ? null : t('cflow.chosen.none'));
    const late = at!.others.filter(isLate).length;
    if (late) return line(label, atLeast(t('cflow.draw.lateCount', { n: count(late) }), unsent(f), words), true);
    return line(label, !unsent(f) && at!.others.every((r) => r.health) ? t('cflow.draw.upToDate') : t('cflow.fig.notAllJudged'));
  }

  const rows = $derived.by((): Line[] => {
    if (group !== undefined) {
      const worst = worstOf(rowsOf(c).filter((r) => !r.own && r.group === group));
      const lags = on.map((r) => r.lag);
      const speeds = amount(on.map((r) => r.rate));
      // Some list may miss this group: what is counted over the topics is then a lower bound.
      const missing = !!c.readers_cut || (c.flows ?? []).some(unsent);
      return [
        line(t('cflow.col.source.oldest'), worst.late ? (worst.oldest === null ? t('cflow.loss.ageUnknown') : ageSaid(worst, words)) : allJudged(c) ? t('cflow.draw.upToDate') : t('cflow.fig.notAllJudged'), worst.late),
        line(t('cflow.col.read'), speeds.v === null || (speeds.partial && !speeds.v) ? null : speed(speeds.v, speeds.partial)),
        line(t('cflow.col.unread'), lags.every((v) => v !== undefined) ? count(lags.reduce((n: number, v) => n + v!, 0)) : null, worst.late),
        line(t('cflow.chosen.members'), on.length ? count(Math.max(...on.map((r) => r.members))) : null),
        line(t('cflow.chosen.topics'), on.length === 1 && !missing ? on[0].topic : atLeast(tn('cflow.fig.topics', on.length, { n: count(on.length) }), missing, words)),
      ];
    }
    if (!at || !row) return [];
    const f = at.flow, bad = delaySaid(row, f.retention_ms) === 'late';
    if (!sink) {
      return [
        line(t('cflow.col.source.produced'), speed(row.produced), false, 'connector-node-rate'),
        line(t('cflow.chosen.kept'), f.kept === undefined ? null : kilo(f.kept)),
        line(t('cflow.col.reader'), f.no_reader ? t('cflow.chosen.none') : f.readers_total === undefined || (f.readers_partial && !f.readers_total) ? null : atLeast(count(f.readers_total), f.readers_partial, words)),
        ...(f.readers?.length ? [line(t('cflow.col.source.oldest'), delayWord(row, words, f.retention_ms), bad)] : []),
      ];
    }
    const loss = row.loss;
    return [
      line(t('cflow.chosen.produced'), speed(row.produced)),
      line(t('cflow.chosen.readByIt'), blocked(row) ? t('cflow.loss.nothing') : speed(row.read), bad, 'connector-node-rate'),
      line(t('cflow.col.unread'), row.unread === null ? null : count(row.unread), bad, 'connector-node-lag'),
      ...(row.unread && f.mean_size !== undefined ? [line(t('cflow.chosen.room'), `≈ ${bytes(row.unread * f.mean_size)}`)] : []),
      line(t('cflow.col.oldest'), delayWord(row, words, f.retention_ms), bad),
      ...(loss?.lost ? [line(t('cflow.col.loss'), t('cflow.chosen.already'), true)] : loss?.ms !== undefined ? [line(t('cflow.col.loss'), loss.open ? lossDate(loss, read, words) : t('cflow.chosen.fromDate', { date: lossDate(loss, read, words) }), bad || loss.ms < 86_400_000)] : []),
      ...(loss?.bytes_too ? [line(t('cflow.chosen.bySize'), t('cflow.chosen.sooner'))] : []),
      others(),
    ];
  });

  const links = $derived.by(() => {
    if (rest) return rest.map((topic) => ({ name: topic, href: keep(`${base}/t/${enc(topic)}`), testid: 'connector-node-topic' }));
    if (group !== undefined) return [{ href: keep(`${base}/g/${enc(group)}`), testid: 'connector-node-group' }];
    const topic = at?.flow.topic;
    if (topic === undefined) return [];
    return [
      { href: keep(`${base}/t/${enc(topic)}`), testid: 'connector-node-topic' },
      ...(reads ? [{ href: keep(`${base}/messages`, { topic }), testid: 'connector-node-messages' }] : []),
      ...(alerthref ? [{ href: alerthref, testid: 'connector-side-alert' }] : []),
    ];
  });
  // While it fails, the topic it waits on is said as such, its name under it.
  const waits = $derived(failed && sink && !!row?.unread);
</script>

<div data-testid="connector-node-sheet" data-node={rest ? '+rest' : group === undefined ? at?.flow.topic : `group:${group}`}>
  {#if rest}
    <ObjectDetail icon="messages" title={tn('cflow.draw.rest', rest.length, { n: count(rest.length) })} titleTestid="connector-node-title" rows={[]} {links} />
  {:else if group !== undefined}
    <ObjectDetail icon="people" title={group} titleTestid="connector-node-title" {rows} {links} />
  {:else if at}
    <ObjectDetail icon="messages" title={waits ? t('cflow.chosen.waits') : at.flow.topic} sub={waits ? at.flow.topic : undefined} titleTestid="connector-node-title" {rows} {links} />
  {/if}
</div>
