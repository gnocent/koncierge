# Messages

Que contient un topic, et qu'est-ce qui y cloche ?

## Ce que l'écran montre

L'écran Messages d'un cluster et l'onglet Messages d'un topic sont le même lecteur, avec **Lire**, **Produire**, 
**Analyser les clés**, **Lectures enregistrées** et le Journal des lectures. La demande se compose en une phrase : quoi (les derniers, **Depuis
une date**, **Autour d’un offset**, **En continu**), de quel topic, sur quelles partitions (toutes, une, ou par exemple
`5,8-15`), avec quelle condition.

Rien n'est lu avant le bouton **Lire**, qui dit son coût avant de s'exécuter. La liste a des colonnes au choix, et la colonne de
droite détaille le message choisi, jusqu'à ses **Octets**. Les messages sont décodés par le Schema Registry (Avro, Protobuf,
JSON Schema) et passent par les règles de masquage.

## Ce que tu peux faire

- Filtrer sur la clé, la valeur, un en-tête ou un champ décodé (ET, et un groupe OU).
- Arrêter une lecture et garder ce qu'elle a trouvé ; reprendre là où elle s'est arrêtée.
- Chercher dans les messages affichés, et les trier par date ou par taille.
- **Exporter** la sélection, la page ou toute la lecture, en CSV ou en JSON (une entrée d'audit). Deux exports à la fois au
  plus : le troisième reçoit 429. Un export coupé par l'arrêt du serveur répond 503.
- Analyser les clés, enregistrer la lecture, rejouer une plage vers un topic du même cluster ou d'un autre.

La lecture du contenu est réservée aux opérateurs par défaut, et chaque lecture va dans la piste d'audit. Une page pèse 8 Mio au
plus. En continu s'arrête au bout de 10 minutes ; il admet 32 flux en tout et 4 par personne (sans authentification, tout le
monde partage la limite de 4), au-delà la réponse est 429. Les droits d'un flux ouvert sont revérifiés toutes les 30 secondes.
Le téléchargement brut d'un message n'est jamais mis en cache (`Cache-Control: private, no-store`).

## Produire

Fermé par défaut, et réservé aux opérateurs : 100 messages au plus, 1 Mio en tout, vers la partition de la clé ou une partition
choisie. Chaque message se saisit en texte, ou champ par champ quand un schéma est choisi ; **Coller du JSON** et **Partir d’un
message lu** le remplissent. Le dessin montre les partitions visées et les consumer groups qui les liront.

Trois étapes : **Saisie**, **Aperçu**, **Écriture**. **Voir l’aperçu** montre les octets encodés et la partition de chaque
message ; lui seul peut être écrit, et toute modification de la saisie le retire. Sur un cluster à double accord, l'écriture
devient une demande d'approbation. L’**Appel API** de l’aperçu masque les clés, les valeurs et les valeurs d’en-tête (seul leur nombre d’octets reste) ; **Montrer le contenu** les affiche, et **Copier** garde toujours l’appel entier.

Une fois écrit, chaque message dit son offset, son refus, ou qu'il est resté sans réponse (Kafka l'a peut-être écrit : lis la
fin de la partition avant de le renvoyer). **Reprendre le refusé** ne reprend jamais les messages sans réponse.

## Raccourcis

Un topic ouvre ses messages ; un message mène à ses lecteurs et à son schéma.

## Voir aussi

- [Un topic](topic.md)
- [Masquage](../../3-configure/masking.md)
- [Rejeux](../operations/replays.md)
