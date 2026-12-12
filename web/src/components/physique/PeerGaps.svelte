<script lang="ts">
  // The gap of a broker to its peers (lot P3b, BR-16): one bar per setting key where it differs from the others, from the answer of the route of the gaps
  // (the collection's reading, never the cluster). The page reads and gives `answer`; `failed` says why there is none.
  import type { ConfigGap, ConfigGaps, PeerValue } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { answer, id, failed = '' }: { answer: ConfigGaps | null; id: number; failed?: string } = $props();

  const mine = $derived((answer?.gaps ?? []).filter((g) => g.differ.some((d) => d.broker === id)));
  const label = (v: { value: string; absent?: boolean }): string => (v.absent ? t('phys.gap.absent') : v.value === '' ? t('phys.gap.empty') : v.value);
  const same = (a: PeerValue, b: PeerValue): boolean => !!a.absent === !!b.absent && (!!a.absent || a.value === b.value);
  type Row = { key: string; tie: boolean; own: string; ownN: number; major: string; majorN: number; share: number; majorShare: number; aria: string };
  const rows = $derived.by<Row[]>(() => {
    const total = answer?.brokers ?? 0;
    return mine.map((g: ConfigGap) => {
      const self = g.differ.find((d) => d.broker === id)!;
      const ownN = g.differ.filter((d) => same(d, self)).length;
      const own = label(self);
      const major = label({ value: g.majority ?? '', absent: g.majority_absent });
      // Off the majority the others hold the majority value; on a tie there is none to count.
      const majorN = g.tie ? 0 : total - g.differ.length;
      const aria = g.tie
        ? t('phys.gap.rowTie', { key: g.key, mine: own, mineN: tn('phys.gap.share', ownN) })
        : t('phys.gap.row', { key: g.key, mine: own, mineN: tn('phys.gap.share', ownN), major, majorN: tn('phys.gap.share', majorN) });
      return { key: g.key, tie: !!g.tie, own, ownN, major, majorN, share: total ? ownN / total : 0, majorShare: total ? majorN / total : 0, aria };
    });
  });
</script>

<section class="gaps" data-testid="peer-gaps" aria-label={t('phys.settings.view.gaps')}>
  {#if failed && !answer}
    <p class="note" data-testid="peer-gaps-failed">{t('phys.gap.failed', { msg: failed })}</p>
  {:else if !answer}
    <p class="note" data-testid="peer-gaps-waiting">{t('phys.gap.waiting')}</p>
  {:else if answer.brokers === 0}
    <p class="note" data-testid="peer-gaps-unread">{t('phys.gap.none')}</p>
  {:else if !answer.compared?.includes(id)}
    <p class="note" data-testid="peer-gaps-self-unread">{t('phys.gap.selfUnread')}</p>
  {:else if answer.brokers === 1}
    <p class="note" data-testid="peer-gaps-single">{t('phys.gap.single')}</p>
  {:else if answer.tracked === 0}
    <p class="note" data-testid="peer-gaps-untracked">{t('phys.gap.untracked')}</p>
  {:else}
    <h3 data-testid="peer-gaps-title">{tn('phys.gap.title', answer.tracked)}</h3>
    {#if rows.length === 0}
      <p class="same" data-testid="peer-gaps-same">{t('phys.gap.same', { n: num(answer.brokers - 1) })}</p>
    {:else}
      <ul>
        {#each rows as r (r.key)}
          <li data-testid="peer-gap-{r.key}" data-tie={r.tie} aria-label={r.aria}>
            <span class="key" title={r.key}>{r.key}</span>
            <span class="bars" aria-hidden="true">
              <span class="bar mine" style:width="{Math.max(r.share * 100, 4)}%"></span>
              {#if !r.tie}<span class="bar major" style:width="{Math.max(r.majorShare * 100, 4)}%"></span>{/if}
            </span>
            <span class="vals">
              <span class="val" title="{t('phys.gap.mine')} : {r.own}"><b>{t('phys.gap.mine')}</b> <code>{r.own}</code> <i>{tn('phys.gap.share', r.ownN)}</i></span>
              {#if r.tie}
                <span class="val tie" data-testid="peer-gap-tie-{r.key}">{t('phys.gap.tie', { n: num(answer.brokers) })}</span>
              {:else}
                <span class="val" title="{t('phys.gap.majority')} : {r.major}"><b>{t('phys.gap.majority')}</b> <code>{r.major}</code> <i>{tn('phys.gap.share', r.majorN)}</i></span>
              {/if}
            </span>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .gaps {
    min-width: 0;
  }
  h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .note,
  .same {
    margin: 0;
    font-size: var(--t2);
    color: var(--muted);
  }
  ul {
    display: grid;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: minmax(8rem, 16rem) minmax(6rem, 1fr) minmax(0, 2fr);
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
  }
  .key {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono, monospace);
  }
  .bars {
    display: grid;
    gap: var(--s1);
  }
  .bar {
    display: block;
    height: var(--s2);
    border-radius: var(--r1);
  }
  .bar.mine {
    background: var(--accent);
  }
  .bar.major {
    background: var(--border-strong);
  }
  .vals {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .val {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    min-width: 0;
  }
  .val code {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .val i {
    flex: none;
    font-style: normal;
    color: var(--muted);
  }
  .val.tie {
    color: var(--muted);
  }
  @media (max-width: 700px) {
    li {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
