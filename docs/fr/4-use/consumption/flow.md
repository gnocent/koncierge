# Flux

Le chemin des données, des producteurs aux consumer groups en passant par les topics.

## Ce que l'écran montre

Ce qui est produit est-il lu, et où cela attend-il ? Un verdict et les chiffres, puis les producteurs, les topics, les consumer
groups et le retard de chacun sur la période. L'épaisseur d'un ruban est son débit, sa couleur le retard ; un consumer group
arrêté est hachuré, un topic sans lecteur finit en pointillé.

**Flux** **Bout en bout** (l'axe d'ouverture) suit la chaîne entière : producteurs, topics, brokers dans leur rack, consumers,
consumer groups et leur retard. Un clic allume le chemin d'un objet ; le tableau en donne une ligne par topic et consumer group.
Kafka ne nomme pas les producteurs : l'écran les compte, et ne nomme que les connecteurs source que Connect déclare.

**Flux par** **Famille**, **Topic** ou **Broker**, en **Dessin** ou en **Tableau**. Sur un gros cluster, ce qui n'a pas de place
est réuni en « N autres ». À une date passée, les producteurs ne sont pas comptés.

## Ce que tu peux faire

- Choisir une ligne : la colonne de droite dit ses chiffres et mène à ses autres écrans.
- **Ne montrer que lui** ou **Ouvrir cette famille** zoome ; le fil d'Ariane remonte d'un niveau.
- Filtrer librement : « broker 3 », un rack, une machine, un consumer, un connecteur ou deux mots ensemble ; seuls les chemins qui répondent restent. L'adresse garde le choix.
- Un second clic sur ce qui est choisi ne garde que lui, dans un jeton qu'une croix ou Échap retire.
- **Comparer à** marque ce qui a changé et liste ce qui a disparu.

## Raccourcis

La colonne de droite ouvre les topics et les consumer groups de la ligne choisie.

## Voir aussi

- [Consumer groups](groups.md)
- [Topics](../data/topics.md)
- [Racks et brokers](../physical/overview.md)
