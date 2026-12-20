# Ménage

Cette page répond à : quels topics et consumer groups ne servent plus, et jusqu'où peut-on se fier à cette lecture ?

## Ce que la lecture rend

La lecture liste les topics et les consumer groups qui ne servent probablement plus, le plus gros disque d'abord, avec les totaux
par raison (nombre, partitions, octets). Elle vient de la collecte seule : rien n'est demandé au cluster. On la demande par
`GET /api/v1/clusters/{id}/cleanup?idle_days=30` ou par l'outil MCP `cleanup_candidates` ([outils MCP](../../reference/mcp-tools.md)).

## L'écran

![L'écran Ménage : une carte des topics à la taille de leur disque, ceux qui ne servent plus hachurés et cochés, et la sélection avec ce qu'elle rendrait](../../../assets/cleanup-fr.png)

On l'ouvre par Exploitation › Ménage. Quatre tuiles donnent la taille récupérable, les topics, les partitions et les consumer groups qui ne servent probablement plus.
On choisit le délai sans signe de vie : 7, 30 ou 90 jours. Trois vues montrent les mêmes candidats :

- La carte : une tuile par topic, à la taille de son disque, les groupes dans leur propre rubrique.
- La frise : une barre par candidat, de son dernier signe de vie jusqu'au relevé, face au repère du délai. Les topics d'abord, les groupes dans une rubrique en dessous.
- Le tableau : une ligne par candidat, triable, avec un lien vers la fiche de l'objet.

Chaque candidat porte sa raison, décrite plus bas. Trois cas sont dits clairement :

- « Rien à nettoyer » : aucun candidat à ce délai. C'est une bonne nouvelle, pas une erreur.
- « Historique trop court » : Koncierge observe depuis moins que le délai, donc il ne juge rien qu'il ne sache dater. Prenez un délai plus court ou attendez.
- « Non jugés » : les groupes, quand un coordinateur n'a pas répondu. Aucun groupe n'est déclaré inactif sur un relevé incomplet.

## Préparer la suppression

On coche des objets sur la carte, la frise ou le tableau : la colonne Sélection les liste avec leur taille. « Préparer la suppression » dépose une demande d'approbation par objet coché.
Rien n'est supprimé avant qu'un approbateur valide ([Approbations](approvals.md)). Sur un cluster qui n'exige pas d'approbation, l'écran refuse et renvoie à la fiche de l'objet.
Ce que l'écran montre est un indice à vérifier auprès du responsable, pas une certitude.

## Les raisons

Seuls les topics des utilisateurs sont jugés, jamais les topics internes.

- `never_written` : aucun message n'a jamais été écrit, et le topic est connu depuis `idle_days` jours ou plus. Exemple : un topic créé pour un projet qui n'a jamais démarré.
- `empty` : des messages ont été écrits, aucun n'est conservé, et la dernière écriture a `idle_days` jours ou plus. Exemple : un topic que sa rétention a entièrement vidé.
- `idle` : la dernière écriture a `idle_days` jours ou plus, avec des messages encore conservés. Exemple : un batch de nuit arrêté il y a un trimestre.
- `no_reader` : écrit dans le délai, mais lu par aucun consumer group. Exemple : un topic qu'une équipe a cessé de consommer la semaine dernière.
- `no_members` : un consumer group sans membre, et ni membre ni commit depuis `idle_days` jours ou plus. Un groupe qui a des membres n'est jamais listé, quel que soit son retard.

`idle_days` vaut 30 par défaut, de 1 à 365. Un candidat donne sa raison, la date de son dernier signe, ses partitions et sa taille.

## Ce qui n'est jamais proposé

- Un topic dont la dernière écriture est inconnue : elle n'est pas devinée.
- Un topic compacté, ou dont la configuration n'a pas pu être lue : ses dernières valeurs restent pour toujours, donc sa dernière écriture ne dit rien de son usage.
- Aucun groupe quand le relevé des groupes est incomplet (un coordinateur n'a pas répondu), ni un groupe non décrit.
- Un topic trop récent pour être dit jamais écrit : créé il y a moins de `idle_days` jours, il n'a pas eu le temps d'être écrit.
- Un topic dont la taille est partielle : il est listé, sa taille marquée inconnue, et laissé hors des totaux d'octets.
- Rien n'est jugé à l'heure courante : le jugement se fait à l'heure du dernier relevé (`context.collected_at`), pas à celle de l'appel.

## Les limites

- Un lecteur qui lit sans consumer group (assignation manuelle, MirrorMaker sans groupe, outil ponctuel) est invisible. `no_reader` est donc un indice, pas une preuve : confirmez-le auprès du propriétaire avant toute suppression.
- L'historique observé borne ce qui peut être affirmé. `context.observed_days` dit depuis combien de temps Koncierge observe ; quand c'est plus court que `idle_days`, un topic ou un groupe jamais vu actif est écarté, et un candidat sans date indique `since_at_least_days`.
- Un batch, une archive ou un topic gardé pour un rejeu peuvent être calmes à bon droit. Un candidat est une question pour son propriétaire, pas un ordre.

## Voir aussi

- [Rejeux](replays.md)
- [Alertes](alerts.md)
- [Outils MCP](../../reference/mcp-tools.md)
