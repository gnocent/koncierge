// UI catalogues of the domain "groupMembers" (the Members tab of a consumer group; keys prefixed `gmembers.`). See web/src/lib/i18n.ts, which assembles them.
// French is the reference; the English catalogue is typed on its keys, so a missing translation does not compile.

export const fr = {
  'gmembers.verdict.noMember': 'Aucun membre : personne ne lit ces partitions.',
  'gmembers.verdict.blocking': '{from} n’a pas encore rendu une partition que {to} attend.',
  'gmembers.verdict.noneKeeps.one': 'Le seul membre qui tient des partitions est en retard.',
  'gmembers.verdict.noneKeeps.other': 'Aucun membre ne suit : les {n} qui tiennent des partitions sont en retard.',
  'gmembers.verdict.someLate.one': '{n} membre sur {total} est en retard.',
  'gmembers.verdict.someLate.other': '{n} membres sur {total} sont en retard.',
  'gmembers.verdict.unbalanced.one': '{member} a {percent} % de travail de plus que sa part, sans retard.',
  'gmembers.verdict.unbalanced.other': '{n} membres ont plus que leur part de travail, jusqu’à {percent} % de plus, sans retard.',
  'gmembers.verdict.uneven': 'Le travail est inégalement partagé entre les membres, sans retard.',
  'gmembers.verdict.ok': 'Aucun membre n’est en retard et le partage est équilibré.',
  'gmembers.verdict.notMeasured': 'Le retard des membres n’est pas connu.',
};
export const en: Record<keyof typeof fr, string> = {
  'gmembers.verdict.noMember': 'No member: nobody reads these partitions.',
  'gmembers.verdict.blocking': '{from} has not yet given back a partition that {to} is waiting for.',
  'gmembers.verdict.noneKeeps.one': 'The only member that holds partitions is late.',
  'gmembers.verdict.noneKeeps.other': 'No member keeps up: the {n} that hold partitions are late.',
  'gmembers.verdict.someLate.one': '{n} member of {total} is late.',
  'gmembers.verdict.someLate.other': '{n} members of {total} are late.',
  'gmembers.verdict.unbalanced.one': '{member} has {percent}% more work than its share, with no lag.',
  'gmembers.verdict.unbalanced.other': '{n} members have more than their share of the work, up to {percent}% more, with no lag.',
  'gmembers.verdict.uneven': 'The work is unevenly shared between the members, with no lag.',
  'gmembers.verdict.ok': 'No member is late and the work is evenly shared.',
  'gmembers.verdict.notMeasured': 'The lag of the members is not known.',
};
