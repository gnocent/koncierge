# Rejeux

Cette page répond à : où en est la copie d'une plage d'un topic vers un autre, et que perd-elle ?

## Ce que l'écran montre

Les rejeux **En cours**, **En pause** et **Passés**. En haut, où en est le rejeu : part copiée, fin estimée, offsets perdus. Le
dessin montre ce qui est relu, partition par partition, le rejeu, et le topic où c'est réécrit ; les passés sont placés sur
leur date. La vue **Tableau** les liste.

Les offsets perdus sont ceux que la rétention de la source a effacés avant qu'ils soient relus. Des doublons sont possibles
sur la cible après le redémarrage d'un rejeu en cours ; l'aperçu nomme les consumer groups qui liront à nouveau les messages.

## Ce que tu peux faire

- **Rejouer un topic…** : choisir la plage et les filtres, lire l'aperçu, confirmer en tapant le nom de la cible. Un seul
  rejeu à la fois.
- Mettre en pause, reprendre ou annuler (ce qui a été écrit reste).

Les rejeux demandent un cluster ouvert aux actions, et peuvent demander un second opérateur ([Approbations](approvals.md)). Un
rejeu vers un autre cluster demande aussi `actions.produce: true` sur le cluster cible (sinon `produce_actions_disabled`). Une
source masquée ne peut aller que vers une cible couverte par les mêmes règles de [masquage](../../3-configure/masking.md).

## Raccourcis

La colonne de droite ouvre le topic relu, le topic réécrit et les droits.

## Voir aussi

- [Messages](../data/messages.md)
- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Masquage](../../3-configure/masking.md)
