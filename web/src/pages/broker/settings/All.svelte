<script lang="ts">
  // « All »: the settings by domain, never in one flat list. The domains on the left with a square per setting, those of the one chosen on the
  // right; a word typed looks in all of them. The origins are blocks to tick.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import type { BrokerSetting, SettingDomain } from '../../../lib/api/home';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { domainsOf, lookOf, matches, originOf, type Origin } from './all';
  import Found from './Found.svelte';
  import { changeOf } from './rail';
  import { hereText, PICTOS, sayValue } from './say';
  import Mid from './Mid.svelte';

  let {
    settings,
    rows,
    domain,
    word,
    unticked = $bindable(),
    id,
    compared,
    others,
    unsure,
  }: {
    settings: BrokerSetting[];
    /** The lines shown, those of the export. */
    rows: BrokerSetting[];
    domain: SettingDomain | undefined;
    word: string;
    unticked: Origin[];
    id: number;
    /** The brokers were compared. */
    compared: boolean;
    /** By key, the other brokers that are not with the majority. */
    others: Map<string, number[]>;
    unsure: string[];
  } = $props();

  const ORIGINS: Origin[] = ['file', 'broker', 'cluster', 'default', 'unsaid'];
  const boxes = $derived(domainsOf(settings, { word, unticked }));
  // The count of a block is what the word touches, ticked or not.
  const origins = $derived(
    ORIGINS.filter((o) => settings.some((x) => originOf(x.source) === o)).map((o) => ({
      id: o,
      on: !unticked.includes(o),
      count: settings.filter((x) => originOf(x.source) === o && matches(x, { word, unticked: [] })).length,
    })),
  );
  const looks = $derived(new Set(settings.map(lookOf)));
  const toggle = (o: Origin) => (unticked = unticked.includes(o) ? unticked.filter((x) => x !== o) : [...unticked, o]);
  const origin = (x: BrokerSetting) => t(`bset.origin.${originOf(x.source)}`);
  const change = (x: BrokerSetting) => t(x.hot === undefined ? 'bset.change.unsaid' : x.hot ? 'bset.change.hot' : 'bset.change.restart');
  const bubble = (x: BrokerSetting) =>
    `${x.key} = ${x.state === 'masked' ? t('bset.maskedBy') : (x.value ?? '')}, ${origin(x)}${x.default !== undefined && x.default !== x.value ? `, ${t('bset.all.byDefault', { value: sayValue(x.key, x.default) })}` : ''}`;
</script>

<div class="all">
  <div class="side">
    <div class="find">
      <input type="search" data-testid="broker-settings-search" placeholder={t('bset.all.search')} aria-label={t('bset.all.search')} value={word} oninput={(e) => router.set({ q: e.currentTarget.value || null })} />
    </div>
    <ul class="domains">
      {#each boxes as b (b.domain)}
        <li>
          <button class:on={!word && b.domain === domain} class:dim={!!word && !b.hits} aria-pressed={!word && b.domain === domain} data-testid="broker-settings-domain-{b.domain}" onclick={() => router.set({ dom: b.domain, q: null })}>
            <CurveIcon name={PICTOS[b.domain]} size={24} testid="broker-settings-domain-icon" />
            <span class="name">{t(`bset.dom.${b.domain}`)}</span>
            <span class="count">{word ? t('bset.all.of', { n: num(b.hits), total: num(b.total) }) : num(b.total)}</span>
            <span class="squares" class:many={b.total > 48} aria-hidden="true">
              {#each b.squares as s (s.key)}<i class={s.look} class:out={!s.hit} title={s.key}></i>{/each}
            </span>
          </button>
        </li>
      {/each}
    </ul>
  </div>
  <div class="main">
    <div class="ticks">
      {#each origins as o (o.id)}
        <button aria-pressed={o.on} data-testid="broker-settings-origin-{o.id}" onclick={() => toggle(o.id)}>{o.on ? '✓ ' : ''}{t(`bset.origin.${o.id}`)} <b>{num(o.count)}</b></button>
      {/each}
    </div>
    {#if !rows.length}
      <p class="none" data-testid="broker-settings-none">{t('bset.all.none')}</p>
    {:else if word}
      <Found {rows} {word} {id} {compared} {unsure} {others} />
    {:else}
      <ul class="list" data-testid="broker-settings-list">
        {#each rows as x (x.key)}
          {@const look = lookOf(x)}
          <li title={bubble(x)} data-testid="broker-setting-{x.key}" data-state={x.state}>
            <i class={look} aria-hidden="true"></i>
            <button class="key" class:posed={look !== 'plain'} aria-pressed={router.query.get('lu') === x.key} onclick={() => router.set({ lu: x.key })}><Mid text={x.key} weight={look !== 'plain' ? 600 : 400} /></button>
            {#if x.state === 'masked'}<CurveIcon name="lock" size={14} testid="broker-setting-lock" />{/if}
            <span class="value {look}"><Mid text={hereText(x)} weight={look !== 'plain' ? 600 : 400} /></span>
            <span class="how">{origin(x)}, {changeOf(x) === 'waiting' ? t('bset.change.waiting') : change(x)}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</div>
<p class="signs">
  {#if looks.has('odd')}<span><i class="odd"></i> {t('bset.all.odd')}</span>{/if}
  {#if looks.has('set')}<span><i class="set"></i> {t(compared && !others.size ? 'bset.all.set' : 'bset.all.posed')}</span>{/if}
  {#if looks.has('plain')}<span><i class="plain"></i> {t('bset.sign.usual')}</span>{/if}
  {#if looks.has('veiled')}<span><i class="veiled"></i> {t('bset.maskedBy')}</span>{/if}
</p>

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .all {
    display: grid;
    grid-template-columns: minmax(0, 17rem) minmax(0, 1fr);
    gap: var(--s4);
    container-type: inline-size;
  }
  .side,
  .main {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  input {
    width: 100%;
    box-sizing: border-box;
  }
  .domains {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .domains button {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s1) var(--s2);
    width: 100%;
    padding: var(--s2) var(--s3);
    text-align: left;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    box-shadow: none;
  }
  .domains button > :global(:first-child) {
    grid-row: span 2;
  }
  .domains button.on {
    border: 2px solid var(--accent);
  }
  .domains button.dim {
    opacity: 0.5;
  }
  .name {
    font-weight: 600;
    font-size: var(--t2);
  }
  .count {
    font-size: var(--t2);
    color: var(--muted);
  }
  .squares {
    grid-column: 2 / -1;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  i {
    display: inline-block;
    flex: none;
    width: 10px;
    height: 10px;
    box-sizing: border-box;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .squares i {
    width: 7px;
    height: 7px;
    border-radius: 0;
  }
  .squares.many i {
    width: 4px;
    height: 4px;
  }
  i.odd {
    border-color: var(--warn);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--warn) 55%, var(--surface)));
  }
  i.set {
    border-color: var(--muted);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--muted) 45%, var(--surface)));
  }
  i.veiled {
    border-color: var(--muted);
    background: repeating-linear-gradient(45deg, var(--surface) 0 2px, var(--border-strong) 2px 3px);
  }
  i.out {
    opacity: 0.25;
  }
  .ticks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .ticks button {
    font-size: var(--t2);
  }
  .ticks button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
  }
  .list {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(22rem, 100%), 1fr));
    align-content: start;
    column-gap: var(--s4);
    max-height: 34rem;
    overflow-y: auto;
  }
  .list li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--s2);
    min-width: 0;
    padding: var(--s2) 0;
    border-bottom: 1px solid var(--border);
    font-size: var(--t2);
  }
  .key {
    flex: 1 1 0;
    min-width: 0;
    color: var(--muted);
  }
  button.key {
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    text-align: left;
    font-family: inherit;
    font-size: var(--t2);
  }
  .key[aria-pressed='true'] {
    text-decoration: underline;
    text-decoration-color: var(--accent);
    text-decoration-thickness: 2px;
  }
  .key.posed {
    color: var(--text);
    font-weight: 600;
  }
  .value {
    max-width: 45%;
    min-width: 0;
    color: var(--muted);
  }
  .value.set,
  .value.veiled {
    color: var(--text);
    font-weight: 600;
  }
  .value.odd {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .how {
    flex: 0 0 100%;
    padding-left: var(--s4);
    font-size: var(--t1);
    color: var(--muted);
  }
  .none,
  .signs {
    font-size: var(--t2);
    color: var(--muted);
  }
  .signs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s4);
    margin: var(--s3) 0 0;
  }
  @container (max-width: 640px) {
    .side,
    .main {
      grid-column: 1 / -1;
    }
    .domains {
      flex-direction: row;
      flex-wrap: wrap;
    }
    .domains li {
      flex: 1 1 9rem;
    }
    /* Two boxes on a line: the count goes under the name, never onto it. */
    .domains button {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .name,
    .count {
      grid-column: 2;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .domains button > :global(:first-child) {
      grid-row: span 3;
    }
  }
</style>
