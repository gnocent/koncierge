# Réassignations

Là où l'on déplace des réplicas : quand ce sera fini, et ce qui retient.

## Ce que l'écran montre

Pendant un travail, le verdict (en route, retenu, en pause, plus rien n'avance, annulation), la fin estimée et les chiffres de la
copie. **En cours** ou **Passés** choisit les travaux, puis trois formes :

- **Dessin** : les brokers qui donnent, le travail, les brokers qui reçoivent, avec ce qui est copié et ce qui reste.
- **Temps** : la copie dans le temps, avec la fin estimée.
- **Tableau** : une ligne par partition.

Un travail fini dit sa durée réelle face à celle estimée au lancement. Un déplacement lancé hors de Koncierge et un plafond resté
posé sont signalés. Sans rien en cours, l'écran dit « Aucune partition ne se déplace. » Il se lit au présent.

## Ce que tu peux faire

La barre d'actions offre **Rééquilibrer…**, **Vider un broker…**, **Déplacer…**, **Réplication…** et **Élire les leaders…**.
Sur un cluster ouvert aux actions, un déplacement se prépare en trois étapes : ce qui part, d'où, puis vers où.

Un rééquilibrage égalise les critères que tu actives et ordonnes, chacun avec sa tolérance : disque, réplicas, débit produit,
débit lu, leaders. Deux plafonds (CPU et réseau de l'hôte) tiennent les copies à l'écart d'un broker chargé, quand les métriques
d'hôte sont disponibles.

L'aperçu dit, par broker, ce qui arrive et ce qui part, les octets à copier et un temps minimum. Rien n'est écrit avant la
confirmation ; vider un broker et rééquilibrer demandent de retaper le nom. Un travail en cours peut être mis en pause, repris ou
annulé, et un travail terminé peut être annulé (son aperçu est relu sur l'état présent).

Règles que Koncierge tient : les réplicas restent aussi répartis entre racks et hôtes que Kafka les placerait, et un plan qui
pousserait un disque au-delà de 90 % est refusé. Un plan gardé pour exécution ou approbation est retrouvé par son empreinte
pendant 24 h. Le plan plus large qui dit ce que gagnerait une tolérance plus souple est calculé une fois par demande pendant
2 min. Un plan coupé par le budget de calcul dit « budget de calcul atteint ». Le débit d'un travail ne se change qu'en cours ou
en pause.

## Raccourcis

Un broker ou une machine du dessin se détaille à droite, puis ouvre sa page. Un déplacement en pause est un problème sur
l'accueil du cluster.

## Voir aussi

- [Racks et brokers](overview.md)
- [Comparer deux dates](compare.md)
- [Opérations en cours](../operations/operations.md)
