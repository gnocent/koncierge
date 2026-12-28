# Ménage

Cette page répond à : qu'est-ce qui ne sert plus, et qu'est-ce qui le retient ?

## Ce que l'écran montre

En haut, le verdict (ce qui peut partir, rien à supprimer, ou trop tôt pour le dire), ce qui est retenu, ce qui sert encore et
depuis combien de jours Koncierge observe. Tu choisis le délai sans signe de vie : 7, 30 ou 90 jours.

- **Dessin** : chaque objet devant trois portes (**Plus lu**, **Plus écrit**, **Rien n'en dépend**), avec ce qui le retient.
- **Temps** : chaque objet depuis son dernier signe de vie.
- **Tableau** : une ligne par objet.

Sont jugés les topics, les consumer groups et les ACL de topics disparus.

![L'écran Ménage](../../../assets/cleanup-fr.png)

## Ce que tu peux faire

Cocher des objets : la colonne **Sélection** les liste. **Préparer la suppression…** dépose une demande par objet, et rien n'est
supprimé avant qu'un approbateur valide ([Approbations](approvals.md)). Ce que l'écran montre est un indice à vérifier auprès
du responsable, pas une certitude.

## La même lecture par l'API

La lecture vient de la collecte seule : rien n'est demandé au cluster. Elle s'obtient aussi par
`GET /api/v1/clusters/{id}/cleanup?idle_days=30` ou par l'outil MCP `cleanup_candidates` ([outils MCP](../../reference/mcp-tools.md)).

## Les raisons

Seuls les topics des utilisateurs sont jugés, jamais les topics internes. Un topic n'est candidat que s'il passe trois portes :
aucun lecteur en vie, aucune écriture dans le délai, rien qui en dépende.

- `never_written` : aucun message n'a jamais été écrit, et le topic est connu depuis `idle_days` jours ou plus. Exemple : un topic créé pour un projet qui n'a jamais démarré.
- `empty` : des messages ont été écrits, aucun n'est conservé, et la dernière écriture a `idle_days` jours ou plus. Exemple : un topic que sa rétention a entièrement vidé.
- `idle` : la dernière écriture a `idle_days` jours ou plus, avec des messages encore conservés. Exemple : un batch de nuit arrêté il y a un trimestre.
- `no_reader` : écrit dans le délai, mais lu par aucun consumer group. Ce n'est pas un candidat : il est retenu (`held`), puisqu'il est
  encore écrit. Exemple : un topic qu'une équipe a cessé de consommer la semaine dernière.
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

- Un lecteur qui lit sans consumer group (assignation manuelle, MirrorMaker sans groupe, outil ponctuel) est invisible. « Aucun lecteur » est donc un indice, pas une preuve : confirmez-le auprès du propriétaire avant toute suppression.
- L'historique observé borne ce qui peut être affirmé. `context.observed_days` dit depuis combien de temps Koncierge observe ; quand c'est plus court que `idle_days`, un topic ou un groupe jamais vu actif est écarté, et un candidat sans date indique `since_at_least_days`.
- Un batch, une archive ou un topic gardé pour un rejeu peuvent être calmes à bon droit. Un candidat est une question pour son propriétaire, pas un ordre.

## Voir aussi

- [Rejeux](replays.md)
- [Alertes](alerts.md)
- [Outils MCP](../../reference/mcp-tools.md)
