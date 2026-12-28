// The « Que faire ? » of the thresholds and of the teams, from what their drawing has read (`seen`).
import type { Piste } from './advice';

export type Seen =
  | { section: 'alerts'; key: string; cluster: string; what: string; limit: string; others: number; apart?: boolean }
  | { section: 'teams'; mute: string[] };

export const limitsAdvice: Piste = (o, say) => {
  const seen = (o as { seen?: Seen }).seen;
  if (!seen) return null;
  let texte: string;
  if (seen.section === 'teams') {
    const { mute } = seen;
    if (!mute.length) return null;
    texte =
      mute.length === 1
        ? say('settingsLimits.advice.mute.one', { name: mute[0] })
        : say('settingsLimits.advice.mute', { names: `${mute.slice(0, -1).join(', ')} ${say('settingsLimits.and')} ${mute.at(-1)}` });
  } else {
    const params = { what: seen.what, cluster: seen.cluster, limit: seen.limit };
    const disk = seen.key === 'disk_full' || seen.key === 'disk_saturation';
    texte = say(seen.key === 'disk_full' ? 'settingsLimits.advice.disk' : seen.key === 'disk_saturation' ? 'settingsLimits.advice.saturation' : 'settingsLimits.advice.past', params);
    const others = seen.apart ? 'settingsLimits.advice.others.own' : 'settingsLimits.advice.others';
    if (seen.others) texte += ` ${say(`${others}.${seen.others === 1 ? 'one' : 'other'}`, { n: seen.others })}`;
    // Raising the objective makes no room: only said where it could be believed to.
    if (disk) texte += ` ${say('settingsLimits.advice.raise')}`;
  }
  return { niveau: 'ok', nom: say('settingsFrame.verdict.applied'), conseils: [{ texte, testid: 'settings-advice' }] };
};
