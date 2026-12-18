# Rejeux

Cette page répond à : quels rejeux d'une plage de topic sont en cours, en pause ou finis, et l'un d'eux a-t-il perdu des données ?

## Ce que l'écran montre

Les rejeux lancés depuis un topic, avec des indicateurs : partitions terminées, offsets perdus. Vues : **Flux** (topics
sources, rejeux, topics cibles), **Avance** (par partition, pour un rejeu) et **Table**. Filtres : état, lancé par, cible.

## Comment lire

- La ligne d'état dit « Aucun rejeu en difficulté », ou compte les rejeux en pause sur erreur et les offsets perdus.
- Les offsets perdus sont ceux que la rétention de la source a pris avant qu'ils soient lus.
- Une source silencieuse veut dire que ce que tu vois date de la dernière lecture.
- Ouvre la fiche d'un rejeu pour lire la raison d'une pause. Des doublons sont possibles sur la cible après le redémarrage
  d'un job en cours ; l'aperçu nomme les groupes qui liront à nouveau les messages.

## Ce que tu peux faire

- « Rejouer un topic… » : choisir la plage et les filtres, lire l'aperçu, confirmer en tapant le nom de la cible.
- Mettre en pause, reprendre ou annuler un job (ce qui a été écrit reste).
- Sauter vers la source, les messages de la cible, le journal ou les consommateurs.

Les rejeux demandent un cluster ouvert aux actions, et peuvent demander un second opérateur ([Approbations](approvals.md)). Un rejeu vers un autre cluster demande aussi `actions.produce: true` sur le cluster cible (sinon `produce_actions_disabled`). Une source masquée ne peut aller que vers une cible couverte par les mêmes règles de [masquage](../../3-configure/masking.md).

## Voir aussi

- [Messages](../data/messages.md)
- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Masquage](../../3-configure/masking.md)
