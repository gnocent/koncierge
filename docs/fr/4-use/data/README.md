# Données

Le menu qui montre ce que Kafka stocke : familles de topics, topics, messages et schémas.

Utilisez-le quand la question est « quoi » : ce qui existe, quelle taille, quelle vitesse, qui écrit, ce que contient un message.

| Écran | Il répond à | Page |
|---|---|---|
| Familles | Comment les topics sont-ils groupés, et quel groupe pèse, grossit ou prend du retard ? | [families.md](families.md) |
| Topics | Quels topics existent, de quelle taille, quelle activité, lesquels ne sont pas lus ? | [topics.md](topics.md) |
| Un topic | Que contient ce topic, qui le lit, comment est-il réglé ? | [topic.md](topic.md) |
| Messages | Que disent les messages d'un topic ? | [messages.md](messages.md) |
| Schémas | Quels subjects et quelles versions le registre contient-il, et qui les utilise ? | [schemas.md](schemas.md) |

L'écran Schémas n'apparaît que si le cluster déclare un Schema Registry.

## Comment lire les dessins

- Les **Blocs** sont des treemaps : un bloc par élément, la surface suit la mesure choisie (« Surface selon » : taille, débit
  produit, débit lu, retard, croissance), la couleur dit comment cela se passe. Les plus petits gardent une taille minimale
  pour rester visibles ; le reste est dans le tableau.
- Les vues **Temps** placent les éléments sur un axe de temps ; la mesure « Croissance » dessine les octets gagnés ou perdus
  sur une seule échelle symétrique.
- Le **Tableau** est la même donnée en liste triée et filtrable.

## Voir aussi

- [Consommation](../consumption/README.md)
- [Masquage des messages](../../3-configure/masking.md)
- [Schema Registry](../../3-configure/schema-registry.md)
