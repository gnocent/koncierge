// Every explanation of the folder: adding a screen adds a file here and touches no shared one.
import type { Explication } from './registre';

const files = import.meta.glob<Explication>('./*.json', { eager: true, import: 'default' });

export const explications: Explication[] = Object.values(files);
