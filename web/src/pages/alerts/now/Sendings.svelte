<script lang="ts">
  // The strip of the sendings under the alerts: one mark and one sentence for each channel, what did not leave said in red.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitLines, fitMiddle, textWidth } from '../../../lib/fitText';
  import { t, tn } from '../../../lib/i18n';
  import { sendings } from '../sent';
  import type { ChannelSetting } from '../../../lib/api/alerts';

  let { channels, now, y, width, font }: { channels: ChannelSetting[]; now: number; y: number; width: number; font: string } = $props();

  const said = $derived(sendings(channels, now, { t, tn }));
  const placed = $derived.by(() => {
    let x = 130;
    const end = width - 28;
    const wide = (text: string) => textWidth(text, `600 ${font}`);
    const list = said.channels.map((c) => {
      const at = x;
      const name = c.name ? wide(c.name) + 8 : 0;
      const room = Math.max(0, end - at - 18 - name);
      const text = fitLines(c.text, room, font, 1);
      x = at + 18 + name + (text ? textWidth(text, font) + 24 : 16);
      return { ...c, x: at, tx: at + 18 + name, shown: text };
    });
    return { list, quiet: said.quiet ? { x, text: fitMiddle(said.quiet, Math.max(0, end - x), font) } : undefined };
  });
  const cy = $derived(y + 20);
</script>

<g class="sendings" data-testid="alerts-sendings">
  <rect class="zone" x="14" {y} width={width - 28} height="40" rx="12" />
  <DrawPicto name="mail" x={24} y={cy - 9} size={18} />
  <text class="b" x="50" y={cy + 4.5}>{t('anow.send.title')}</text>
  {#each placed.list as c (c.channel)}
    <g data-channel={c.channel} data-tone={c.tone}>
      <title>{c.name} {c.text}</title>
      {#if c.tone === 'ok'}<path class="tick" d="M{c.x} {cy}l4 4 8-9" />{:else}<rect class={c.tone} x={c.x + 2} y={cy - 4} width="8" height="8" rx="1" />{/if}
      {#if c.name}<text class="b" x={c.x + 18} y={cy + 4.5}>{c.name}</text>{/if}
      <text class={c.tone} x={c.tx} y={cy + 4.5}>{c.shown}</text>
    </g>
  {/each}
  {#if placed.quiet}<text class="m" x={placed.quiet.x} y={cy + 4.5}>{placed.quiet.text}</text>{/if}
</g>

<style>
  .zone {
    fill: color-mix(in srgb, var(--muted) 8%, var(--surface));
  }
  text {
    font-size: var(--t1);
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  text.fail {
    fill: var(--bad-ink);
  }
  text.wait {
    fill: var(--warn-ink);
  }
  rect.fail {
    fill: var(--bad);
  }
  rect.wait {
    fill: var(--warn);
  }
  .tick {
    fill: none;
    stroke: var(--ok);
    stroke-width: 2.4;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
