// The items of the list a section holds as text (its clusters, its teams), each with the line it starts at. Read line by line: the text
// may not parse, as it is being written.

export interface Part {
  name: string;
  line: number;
}

/** Each item by its `name`, its `id` when it has none. */
export function parts(text: string): Part[] {
  const out: Part[] = [];
  const field = (key: string, line: string) => {
    const m = new RegExp(`(?:^\\s*(?:- )?|[{,]\\s*)${key}:\\s*(?:"([^"]*)"|'([^']*)'|([^,}#]+))`).exec(line);
    return (m?.[1] ?? m?.[2] ?? m?.[3])?.trim();
  };
  let indent: number | null = null;
  let open: { line: number; name?: string; id?: string } | null = null;
  const close = () => {
    const name = open?.name || open?.id;
    if (open && name) out.push({ name, line: open.line });
    open = null;
  };
  text.split('\n').forEach((line, i) => {
    const dash = /^(\s*)- /.exec(line);
    // The first dash says where the list stands: a dash further in belongs to the item.
    if (dash && (indent === null || dash[1].length === indent)) {
      indent = dash[1].length;
      close();
      open = { line: i + 1 };
    }
    if (!open || indent === null) return;
    // The key of the item itself, not one of a list or a map inside it.
    if (dash?.[1].length === indent || line.search(/\S/) === indent + 2) {
      open.name ??= field('name', line);
      open.id ??= field('id', line);
    }
  });
  close();
  return out;
}

/** The place of the item that holds a line; -1 before the first. */
export const holder = (list: Part[], line: number) => list.reduce((at, p, i) => (p.line <= line ? i : at), -1);
