<script lang="ts">
  // A gesture that Kafka refused wholly (cancel, removal of throttles, election of leaders), told the same in the request and in the journal: the number and the
  // kind of what failed, the sentence of the code, the objects, and the original text folded.
  import { t, tn } from '../lib/i18n';
  import { groupHead, groupPhrase, originalOf, originalTitle, type RefusalGroup } from '../lib/refusals';

  let { gesture, groups, testid, tone = 'bad' }: { gesture: 'cancel' | 'unthrottle' | 'elect'; groups: RefusalGroup[]; testid: string; tone?: 'bad' | 'plain' } = $props();
  const names = (g: RefusalGroup) => g.objects.join(', ') + (g.n > g.objects.length ? ` ${tn('refusal.more', g.n - g.objects.length)}` : '');
</script>

{#each groups as g (`${g.code}${g.text}`)}
  <p class={tone} data-testid={testid} data-code={g.code}><b>{groupHead(gesture, g)}</b> {groupPhrase(gesture, g.code)}{#if g.objects.length} {names(g)}{/if}</p>
  {#if g.text}<details class="orig"><summary>{originalTitle(g.code)}</summary><pre>{originalOf(g)}</pre></details>{/if}
{/each}

<style>
  p {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  p.bad {
    color: var(--bad-ink);
  }
  .orig {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
