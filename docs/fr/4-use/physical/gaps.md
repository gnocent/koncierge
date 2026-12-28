# Écarts

Quel broker se distingue de ses pairs.

## Ce qu'ils montrent

Le verdict et les chiffres en haut, puis une ligne par broker, rangée par rack, en **Dessin** ou en **Tableau**, par
**Broker** ou par **Rack** : réplicas, leaders, disque, écrit, lu, processeur, mémoire et réglages. La bande pâle est la
place des voisins (la médiane) ; le trait fin est la moyenne. Un broker qui porte deux fois plus, ou deux fois moins, sort
du lot. À partir de 25 brokers, ceux que rien ne distingue partagent une ligne par rack. Les données s'exportent en CSV ou en
JSON.

Un broker vide ou à la moitié des autres est nommé à part. Une mesure qui manque est dite « pas mesurée » et retire le vert.
La colonne de droite dit quoi faire (rien à une date passée) et détaille le broker choisi.

## Comment lire

Un broker loin des autres n'est pas une panne en soi : un broker ajouté la semaine dernière est censé être plus léger. Un écart
qui grandit, ou un réglage qui diffère sur un seul broker, voilà ce qu'il faut regarder.

## Ce que vous pouvez faire

Ouvrir le broker en écart, puis les réassignations pour égaliser la charge ([reassignments.md](reassignments.md)). Rien ici
n'écrit dans Kafka.

## Raccourcis

Un broker (↗) ouvre sa page, et le volet Réglages montre sa configuration face à ses pairs.

## Voir aussi

- [Versions](versions.md)
- [Réassignations](reassignments.md)
- [Rack, machine et broker](zoom.md)
