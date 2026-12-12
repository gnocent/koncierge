<script lang="ts">
  // v34 C5.15, CO-10: the configuration of a connector, readable: the settings by family, a long value cut in its middle and whole in its bubble, a
  // secret masked. Presentation only: `connectorConfigGroups` shaped what it shows.
  import { middleCut } from '../../lib/connect';
  import type { ConfigGroup } from '../../lib/connectorConfigGroups';
  import { t, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { groups }: { groups: ConfigGroup[] } = $props();
  const CUT = 64;
</script>

<div class="lisible" data-testid="connector-config-readable">
  {#each groups as g (g.family)}
    <section class="famille" aria-label={t(`connector.cfg.${g.family}` as Key)} data-testid="connector-config-group" data-group={g.family}>
      <h4>{t(`connector.cfg.${g.family}` as Key)}</h4>
      <dl>
        {#each g.entries as e (e.key)}
          <dt class="mono" data-testid="connector-config-key">{e.key}</dt>
          <dd class="mono" class:masked={e.secret} class:reference={e.reference} data-key={e.key} data-testid="connector-config-readable-value">
            {#if e.shown.length > CUT}<span use:tip={e.shown}>{middleCut(e.shown, CUT)}</span>{:else}{e.shown}{/if}
          </dd>
        {/each}
      </dl>
    </section>
  {/each}
</div>

<style>
  .lisible {
    display: grid;
    gap: var(--s4);
    min-width: 0;
  }
  h4 {
    margin: 0 0 var(--s2);
  }
  dl {
    display: grid;
    grid-template-columns: minmax(10rem, 40%) minmax(0, 1fr);
    gap: var(--s1) var(--s4);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  dd.masked,
  dd.reference {
    color: var(--muted);
  }
</style>
