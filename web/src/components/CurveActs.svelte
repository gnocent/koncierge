<script lang="ts">
  // What a person may do from a point of a curve (v33, lot D4a, step 36): see what stood close to it, and annotate it. The point stays marked
  // and the page does not move. Another lot adds its buttons here and nowhere else on a curve.
  import type { ChronicleKind } from '../lib/api';
  import JustBeforeCounts from './JustBeforeCounts.svelte';
  import { t } from '../lib/i18n';
  import ObjectActs from './ObjectActs.svelte';
  import { reloadMarks } from '../lib/marksRead.svelte';
  import PhotoButton from './compose/PhotoButton.svelte';
  import { curvePhoto, pngBase64, type CurveTake } from '../lib/photoObjects';

  let { cluster, kind, name, sub = '', at, take, onclose }: { /** The curve draws its photo (title, facts, PNG) when the button is used: nothing is drawn before. */ take?: () => Promise<{ title: string; lines: string[]; png: Blob }>; cluster: string; kind: ChronicleKind; name: string; /** The topic of a curve of a group on a topic (the crossing). */ sub?: string; /** The point, ms. */ at: number; onclose?: () => void } = $props();

  async function photo() {
    const c = await take!();
    const taken: CurveTake = { title: c.title, lines: c.lines, image: await pngBase64(c.png) };
    return curvePhoto(taken, cluster, kind, name, at, sub);
  }
</script>

<div class="acts" data-testid="curve-acts" data-at={at}>
  <JustBeforeCounts {cluster} {kind} {name} before={at} see="before.see">
    {#snippet more()}{#if take}<PhotoButton {photo} title={name} object={{ cluster, name: sub ? `${name} / ${sub}` : name }} testid="curve-photo" />{/if}<ObjectActs {cluster} object={{ kind, name }} {at} label="before.annotate" onposted={reloadMarks} />{/snippet}
  </JustBeforeCounts>
  {#if onclose}<button class="close" onclick={onclose} data-testid="curve-acts-close">{t('rail.close')}</button>{/if}
</div>

<style>
  .acts {
    padding-top: 0.2rem;
  }
</style>
