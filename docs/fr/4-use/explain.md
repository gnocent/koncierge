# Comprendre un écran

Trois aides pour qui découvre Koncierge, et aucune ne change quoi que ce soit au cluster.

**Expliquer un écran.** Le bouton **Expliquer**, à côté du titre, assombrit l'écran et éclaire une zone à la fois. Une bulle dit
ce que c'est, ce qu'il faut y regarder, et parfois quoi faire ensuite. **Suivant**, **Précédent** ou les flèches du clavier passent
d'une zone à l'autre ; un clic sur une zone sombre l'explique directement ; `Échap` ferme. Une zone que l'écran ne dessine pas à cet
instant est sautée.

Les écrans expliqués : le parc des clusters, les racks et brokers, un broker, les écarts, les topics, les familles, un topic et sa
description, les messages, le flux de bout en bout et par topic, les consumer groups, un consumer group, sa description et son retard,
Connect, les alertes, les événements. Ailleurs, le bouton n'apparaît pas.

**La visite guidée.** À la première connexion, une carte la propose : six étapes, une minute, sur vos propres données. Elle montre les
menus, la colonne de droite, ce que fait un clic et comment changer de date. **Plus tard** la range : elle reste dans le menu du compte,
sous **Visite guidée**.

**L'assistant, s'il est réglé.** Demandez-lui « explique-moi cet écran » ou touchez **Demander à l'assistant** dans une bulle. Il lit
les chiffres du moment, ouvre l'écran, puis éclaire chaque zone en disant ce qu'il y a trouvé. Un petit modèle local suffit : la place
des zones et leur sens viennent de Koncierge, le modèle n'apporte que les phrases. Voir [l'assistant](assistant.md).

Les explications peuvent aussi être [lues à voix haute](read-aloud.md).

## Par MCP

`explain_screen` rend les zones d'un écran, avec ce qu'elles veulent dire. `open_screen` prend `steps`, six au plus : une zone, une
phrase. L'adresse rendue ouvre l'écran avec la bonne vue ; dans le panneau de l'assistant, les étapes s'éclairent une à une.

## Voir aussi

- [Comment les écrans sont organisés](README.md)
- [L'assistant](assistant.md)
- [Lecture à voix haute](read-aloud.md)
