<script lang="ts">
  // The classes of the list of the connectors, in the drawer of the line « Filtrer »: the seven most frequent as bars one clicks, then "others"
  // as a count. The list answers them, so that the counts are those of the other filters at the moment; the address keeps the class.
  import type { ConnectList } from '../../lib/api';
  import { classBars, shortClass } from '../../lib/connect';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let {
    list,
    klass,
    onchange,
  }: {
    list: ConnectList | null;
    klass: string;
    onchange: (q: { class?: string | null }) => void;
  } = $props();

  const bars = $derived(list ? classBars(list.classes, list.other_classes ?? 0) : []);
</script>

<div class="filters" data-testid="connect-filters">
  {#if bars.length}
    <div class="choice" data-testid="connect-class">
      <span class="label">{t('connect.filter.class')}</span>
      <div class="cbars">
        {#each bars as b (b.class || '·others')}
          {#if b.other}
            <span class="cbar other" data-testid="connect-class-others" title={t('connect.class.othersHelp', { n: num(b.n) })}>
              <span class="nm">{t('connect.class.others')}</span><span class="br" style="width:{b.pct}%"></span><span class="n">{num(b.n)}</span>
            </span>
          {:else}
            <button type="button" class="cbar" class:on={klass === b.class} aria-pressed={klass === b.class} title={`${b.class} : ${num(b.n)}`} data-testid="connect-class-bar" data-class={b.class}
              onclick={() => onchange({ class: klass === b.class ? null : b.class })}>
              <span class="nm">{shortClass(b.class)}</span><span class="br" style="width:{b.pct}%"></span><span class="n">{num(b.n)}</span>
            </button>
          {/if}
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .filters {
    display: grid;
    gap: var(--s2);
  }
  .label {
    font-size: var(--t1);
    color: var(--muted);
  }
  .choice {
    display: grid;
    gap: var(--s1);
  }
  .cbars {
    display: grid;
    grid-template-columns: 1fr;
    gap: var(--s1) var(--s3);
  }
  .cbar {
    display: grid;
    grid-template-columns: minmax(0, 9.5rem) 1fr 1.6rem;
    gap: var(--s1);
    align-items: center;
    padding: 0 var(--s1);
    border: 1px solid transparent;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    font-size: var(--t1);
    text-align: left;
    cursor: pointer;
  }
  .cbar.other {
    cursor: default;
  }
  .cbar:hover:not(.other) {
    border-color: var(--border);
  }
  .cbar.on {
    background: var(--pick-bg);
    border-color: var(--pick-border);
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .br {
    height: 8px;
    border-radius: var(--r1);
    background: var(--series-1);
    opacity: 0.7;
  }
  .n {
    text-align: right;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
</style>
