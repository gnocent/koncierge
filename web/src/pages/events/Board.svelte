<script lang="ts">
  // The drawing of the Events screen: the frieze of lanes, its events open, and under it the levels, each a filter with its count.
  import type { Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import EventsTall from './EventsTall.svelte';
  import Glyph from '../../components/lanes/Glyph.svelte';
  import Lanes from '../../components/lanes/Lanes.svelte';
  import Link from '../../components/lanes/Link.svelte';
  import type { LanesData } from '../../components/lanes/types';
  import type { LanesRead } from '../../lib/api/chronicle';
  import { t } from '../../lib/i18n';
  import type { Sev } from './address';
  import { signsOf } from './data';
  import { pillsOf } from './pills';

  let {
    data,
    answer,
    counts,
    holes = {},
    sev,
    onsev,
    chosen,
    onpick,
    onfocus,
    zoom,
    onvoid,
    tools,
  }: {
    data: LanesData;
    /** What the open lane tells beyond the frieze: its kinds and what the cause did. */
    answer: LanesRead;
    counts: Partial<Record<Sev, number>>;
    /** Holes of the collection by level: they are shown, not counted. */
    holes?: Partial<Record<Sev, number>>;
    sev: Sev[];
    onsev: (sev: Sev) => void;
    chosen?: string;
    onpick: (id: string | null) => void;
    onfocus: (at: number) => void;
    /** The mark that a second click narrows to, and a click in the empty. */
    zoom?: { id: string; name: string };
    onvoid: (e: Event) => void;
    /** The filters and the search, at the head of the card. */
    tools: Snippet;
  } = $props();

  const TONES = { severe: 'bad', warn: 'warn', info: 'info', expected: 'expected' } as const;
  const pills = $derived(pillsOf(counts, sev, holes).map((p) => ({ ...p, signe: level[p.id] })));
  const level = { severe, warn, info, expected };
  const SIGNS = { established: { signe: established, texte: 'apast.sign.established' }, time: { signe: time, texte: 'apast.sign.time' }, gesture: { signe: gesture, texte: 'evb.sign.gesture' } } as const;
  const legend = $derived(signsOf(data, answer.moment).map((s) => ({ signe: SIGNS[s].signe, texte: t(SIGNS[s].texte) })));
</script>

{#snippet sign(tone: (typeof TONES)[Sev] | 'person')}<svg width="14" height="14" aria-hidden="true"><Glyph {tone} x={7} y={7} r={5} /></svg>{/snippet}
{#snippet severe()}{@render sign(TONES.severe)}{/snippet}
{#snippet warn()}{@render sign(TONES.warn)}{/snippet}
{#snippet info()}{@render sign(TONES.info)}{/snippet}
{#snippet expected()}{@render sign(TONES.expected)}{/snippet}
{#snippet gesture()}{@render sign('person')}{/snippet}
{#snippet established()}<svg width="26" height="14"><Link from={{ x: 2, y: 13 }} to={{ x: 23, y: 4 }} tie="established" n={4} /></svg>{/snippet}
{#snippet time()}<svg width="26" height="14"><Link from={{ x: 2, y: 13 }} to={{ x: 23, y: 4 }} tie="time" /></svg>{/snippet}

<Card testid="events-card" plein filtres={pills} legende={legend} onfiltre={(id) => onsev(id as Sev)} outils={tools}>
  <DrawDefs />
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div style="display: contents" onclick={onvoid}>
    <Lanes {data} open="events" {chosen} {onpick} {onfocus} {zoom}>
      {#snippet tall(ctx)}
        <EventsTall {ctx} {answer} />
      {/snippet}
    </Lanes>
  </div>
</Card>
