<script lang="ts">
  import { t, type Key } from '../../lib/i18n';

  // The key of the colours of the types, under a drawing that uses them (v33, C4a, figures 1 and 3).
  const TYPES = [['text', '--ty-s'], ['number', '--ty-n'], ['boolean', '--ty-b'], ['object', '--ty-o'], ['list', '--ty-a'], ['null', '--ty-0'], ['masked', '--ty-m']] as const;
</script>

<ul class="legend" aria-label={t('msgcmp.legend')} data-testid="type-legend">
  {#each TYPES as [g, v] (g)}<li data-genre={g}><i style="background:var({v})"></i>{t(`msgcmp.type.${g}` as Key)}</li>{/each}
</ul>

<style>
  .legend {    list-style: none;    margin: var(--s1) 0;    padding: 0;    display: flex;    flex-wrap: wrap;    gap: var(--s1) var(--s3);    font-size: var(--t1);    color: var(--muted);  }
  .legend li {    display: inline-flex;    align-items: center;    gap: var(--s1);  }
  .legend i {    width: 0.8rem;    height: 0.8rem;    border-radius: 50%;    display: inline-block;  }
</style>
