# Messages

Lire le contenu d'un topic.

## Ce qu'ils montrent

L'écran Messages d'un cluster, et le volet Messages d'un topic, lisent une partition ou toutes. Choisissez un mode : **Les
derniers** (les N derniers, répartis entre les partitions), **Depuis une date**, **Autour d'un offset** (une partition),
**Depuis un offset**, ou **En continu** (10 minutes au plus). Les boutons **Lire** et **Produire**, sous **Mode**, sont en haut. L'ouverture ne lit
rien : le bouton Lire est le seul geste qui demande des messages à Kafka, et chaque mode dit son coût avant de s'exécuter.

Trois vues, qui changent sans relire : **Liste** (JSON), **Tableau** (colonnes tirées des champs décodés, les plus fréquents
d'abord ; les groupes de champs se replient en une colonne) et **Brut** (les octets tels que Kafka les a donnés). Brut est grisé
quand une règle de masquage vise le topic. Une bande du log montre les partitions et permet de cliquer une position.

Le suivi en direct admet 32 flux en tout et 4 par personne (sans authentification, tout le monde partage la limite de 4) ; au-delà, la réponse est 429. Les droits d'un flux ouvert sont revérifiés toutes les 30 secondes. Le téléchargement brut d'un message n'est jamais mis en cache (`Cache-Control: private, no-store`).

Les messages sont décodés par le Schema Registry (Avro, Protobuf, JSON Schema) et passent par les règles de masquage.

## Ce que vous pouvez faire

- Filtrer en blocs sur la clé, la valeur, un en-tête ou un champ décodé (ET, et un groupe OU).
- Arrêter une lecture en cours et garder ce qu'elle a trouvé ; reprendre là où elle s'est arrêtée.
- **Exporter le résultat** en CSV ou en JSON (une entrée d'audit). Deux exports à la fois au plus : le troisième reçoit 429. Un export coupé par l'arrêt du serveur répond 503.
- Analyser les clés et **Enregistrer cette lecture** ; rejouer une plage vers un topic du même cluster ou d'un autre.
- Produire des messages, encodés par un schéma si vous en choisissez un. Fermé par défaut ; l'aperçu montre les octets encodés
  et la partition cible.

La lecture du contenu est réservée aux opérateurs par défaut, et chaque lecture va dans la piste d'audit. Une page pèse 8 Mio au plus.

## Voir aussi

- [Un topic](topic.md)
- [Masquage](../../3-configure/masking.md)
- [Rejeux](../operations/replays.md)
