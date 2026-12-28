// How a family catches up. The server judges the consumer groups that run: while one is stopped on unread messages, « keeps pace »,
// « up to date » or « ≈ 3 min » under their count would say that they are being read.
import { catchWord } from '../../lib/catchup';
import type { SaidFamily } from './says';

const READ = ['keeping_pace', 'up_to_date', 'eta'];
export const familyCatch = (f: SaidFamily): string => (READ.includes(f.catchup?.state ?? '') && f.readers?.some((r) => r.stopped) ? '' : catchWord(f.catchup));
