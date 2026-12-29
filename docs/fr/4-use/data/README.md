# Données

Le menu qui montre ce que Kafka stocke : familles de topics, topics, messages et schémas.

Utilise-le quand la question est « quoi » : ce qui existe, quelle taille, quelle vitesse, qui écrit, ce que contient un message.

| Écran | Il répond à | Page |
|---|---|---|
| Familles | Comment les topics sont-ils groupés, et quelle famille pèse, grossit ou prend du retard ? | [families.md](families.md) |
| Topics | Quels topics sont à traiter, et lesquels pèsent ? | [topics.md](topics.md) |
| Petits lots | Quels messages partent un par un, et comment régler Logstash ? | [small-batches.md](small-batches.md) |
| Un topic | Que contient ce topic, qui le lit, comment est-il réglé ? | [topic.md](topic.md) |
| Messages | Que disent les messages d'un topic ? | [messages.md](messages.md) |
| Schémas | Qu'est-ce qui a changé dans les schémas, et qui ne peut plus relire quoi ? | [schemas.md](schemas.md) |

L'écran Schémas n'apparaît que si le cluster déclare un Schema Registry.

## Comment lire les dessins

- La **surface** d'un bloc suit la mesure choisie (taille, débit, retard…) ; sa couleur dit comment cela se passe.
- **Temps** place les éléments sur un axe de temps.
- **Tableau** donne les mêmes données en lignes triables.

## Voir aussi

- [Consommation](../consumption/README.md)
- [Masquage des messages](../../3-configure/masking.md)
- [Schema Registry](../../3-configure/schema-registry.md)
