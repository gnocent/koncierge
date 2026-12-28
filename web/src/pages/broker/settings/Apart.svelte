<script lang="ts">
  // « Apart »: one card per setting that sets the broker apart, its values side by side with the brokers that hold each, what it
  // changes, and whether a restart is needed.
  import Cut from './Cut.svelte';
  import Mid from './Mid.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import type { BrokerSetting } from '../../../lib/api/home';
  import { num, shortDate } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { changeOf, explained, stopsOf, type Stop } from './rail';
  import { PICTOS, sayValue } from './say';

  let { rows, id, brokers, chosen }: { rows: BrokerSetting[]; id: number; /** The setting of the column on the right. */ chosen: string | undefined; /** How many brokers were compared. */ brokers: number } = $props();

  // In a crowd a square is a broker, its number in the bubble.
  const crowd = $derived(brokers > 24);

  const count = (s: Stop) => (!s.brokers.length ? '' : !s.mine ? num(s.brokers.length) : s.brokers.length === 1 ? t('bset.apart.alone') : t('bset.apart.andMore', { n: num(s.brokers.length - 1) }));
</script>

<ul class="apart">
  {#each rows as x (x.key)}
    {@const change = changeOf(x)}
    {@const sentence = explained(x.key)}
    <li class:chosen={x.key === chosen} data-testid="broker-setting-apart-{x.key}" data-state={x.state}>
      <div class="name">
        <CurveIcon name={PICTOS[x.domain]} size={24} testid="broker-setting-domain" />
        <span>
          <button class="pick" onclick={() => router.set({ lu: x.key })}><Cut name={x.key} /></button>
          <span class="muted">{sentence ? t(`bset.effect.${sentence}`) : t(`bset.dom.${x.domain}`)}</span>
        </span>
      </div>
      <ol class="rail">
        {#each stopsOf(x, id) as s (s.value)}
          <li class:mine={s.mine} class:empty={!s.brokers.length}>
            <span class="value" title={s.value ?? ''}><Mid text={sayValue(x.key, s.value)} weight={600} />{#if s.isDefault}<i>{t('bset.apart.default')}</i>{/if}</span>
            <span class="dot" aria-hidden="true"></span>
            <span class="who" class:crowd>
              {#each s.brokers as b (b)}
                <span class="chip" class:self={b === id} title={t('bset.apart.holds', { id: b, key: x.key, value: sayValue(x.key, s.value) })}>{crowd ? '' : b}</span>
              {/each}
              {#if crowd}<span class="count">{count(s)}</span>{/if}
            </span>
          </li>
        {/each}
      </ol>
      <div class="change" class:waiting={change === 'waiting'} use:tip={change === 'waiting' ? t('bset.apart.deduced') : ''}>
        <CurveIcon name={change === 'hot' ? 'gesture' : 'stopwatch'} size={16} testid="broker-setting-change" />
        <span>
          <b>{t(`bset.change.${change}`)}</b>
          {#if change !== 'waiting'}<span class="muted">{t(`bset.change.${change}.how`)}</span>
          {:else if x.waits_since !== undefined}<span class="muted">{t('bset.change.since', { date: shortDate(x.waits_since) })}</span>{/if}
        </span>
      </div>
    </li>
  {/each}
</ul>

<style>
  ul,
  ol {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .apart {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    container-type: inline-size;
  }
  .apart > li {
    display: grid;
    grid-template-columns: minmax(0, 17rem) minmax(0, 1fr) minmax(0, 12rem);
    align-items: center;
    gap: var(--s3);
    padding: var(--s3) var(--s3) var(--s3) var(--s4);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: inset 4px 0 0 var(--warn);
  }
  .apart > li.chosen {
    border-color: var(--accent);
  }
  .name,
  .change {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .name > span,
  .change > span {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
    font-size: var(--t2);
  }
  .pick {
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    text-align: left;
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 600;
    color: inherit;
    overflow-wrap: anywhere;
  }
  .change {
    padding-left: var(--s3);
    border-left: 1px solid var(--border);
  }
  .change.waiting b {
    color: var(--warn-ink);
  }
  .rail {
    display: flex;
    align-items: flex-start;
    min-width: 0;
  }
  .rail li {
    flex: 1 1 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding-right: var(--s3);
  }
  .value {
    font-size: var(--t2);
    font-weight: 600;
    display: flex;
    align-items: baseline;
    min-width: 0;
    white-space: nowrap;
  }
  .value i {
    flex: none;
    margin-left: var(--s1);
    font-style: normal;
    font-weight: 400;
    color: var(--muted);
  }
  .mine .value {
    color: var(--warn-ink);
  }
  .empty .value {
    color: var(--muted);
    font-weight: 400;
  }
  /* The rail runs from stop to stop through the dots. */
  .dot {
    position: relative;
    width: 12px;
    height: 12px;
    box-sizing: border-box;
    border: 2px solid var(--muted);
    border-radius: 50%;
    background: var(--surface);
  }
  .rail li:not(:last-child) .dot::after {
    content: '';
    position: absolute;
    top: 3px;
    left: 10px;
    width: 100vw;
    height: 1.5px;
    background: var(--border-strong);
  }
  .rail {
    overflow: hidden;
  }
  .mine .dot {
    border-color: var(--warn);
    background: linear-gradient(var(--surface), var(--warn));
  }
  .empty .dot {
    border-style: dashed;
    border-color: var(--border-strong);
  }
  .who {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    position: relative;
  }
  .chip {
    min-width: 22px;
    padding: 0 var(--s1);
    box-sizing: border-box;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--t1);
    text-align: center;
  }
  .chip.self {
    border: 2px solid var(--warn);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--warn) 35%, var(--surface)));
    color: var(--text);
    font-weight: 600;
  }
  .crowd .chip {
    min-width: 0;
    width: 7px;
    height: 7px;
    padding: 0;
    border-radius: var(--r1);
  }
  .count {
    font-size: var(--t1);
    color: var(--muted);
  }
  @container (max-width: 640px) {
    .apart > li {
      grid-template-columns: minmax(0, 1fr);
    }
    .change {
      padding-left: 0;
      border-left: 0;
    }
  }
</style>
