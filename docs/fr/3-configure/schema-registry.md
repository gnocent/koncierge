# Schema Registry

Cette page répond à : comment connecter un registre de schémas, et que peut en faire Koncierge ?

Un cluster déclare son registre dans `schema_registry:` (voir le fichier de référence) : une ou plusieurs adresses, essayées tour à tour, 10 s par appel ; HTTP ou HTTPS (CA, certificat client) ; authentification basique ou jeton, secrets lus dans des fichiers. Koncierge parle l'API Confluent dans le contexte par défaut ; il fonctionne avec les registres compatibles comme Karapace. L'API propre d'Apicurio et Glue ne sont pas pris en charge. Sans la section, rien ne change.

## Lecture

- **Écran Schémas** : sujets (filtre, pages de 500), versions, type (Avro, Protobuf, JSON Schema), références, niveau de compatibilité (du sujet et global). Deux versions se comparent ligne à ligne.
- **Page d'un topic** : les sujets `<topic>-key` et `<topic>-value`. Un schéma sous un autre nom se trouve depuis l'écran Schémas.
- **Messages décodés** : la lecture, le suivi en direct et la recherche décodent le format de fil du registre et montrent du JSON avec sujet, version et id. Avro sort en JSON naturel, Protobuf en `protojson`. Un message qui ne peut pas être décodé reste en hexadécimal, avec la raison.
- L'écran n'attend jamais plus de 3 s un schéma ; un échec est retenu 30 s ; un schéma est mis en cache par id. Le décodage suit `messages.readers`, et le [masquage](masking.md) s'applique après lui.
- Une clé ou une valeur est coupée à 64 Kio pour l'affichage, après masquage ; les filtres cherchent dans le message entier.

## Tester un schéma

Demande au registre si un schéma collé est compatible avec un sujet au niveau qui s'applique, sans rien enregistrer. Un lecteur peut le faire.

## Écriture

Ces actions demandent `actions.enabled` et le rôle opérateur, passent par l'aperçu et la confirmation, et relèvent de la famille d'approbation `ecosystem`. Elles n'écrivent que dans le registre.

- **Changer un niveau de compatibilité**, d'un sujet ou le global. Les versions existantes sont laissées telles quelles.
- **Enregistrer une version** : l'aperçu est le test de compatibilité du registre ; une incompatibilité bloque avec les raisons du registre. Aux niveaux transitifs, l'aperçu ne teste que la dernière version et le dit.
- **Supprimer** une version ou un sujet, en deux temps comme le registre. La suppression douce cache les versions. La suppression définitive est irréversible, demande de retaper le nom et est une action `destructive`. Une suppression est refusée tant qu'un autre schéma s'y réfère.
- Un sujet en `READONLY` refuse les écritures ; le mode du sujet l'emporte sur le mode global.

Un aperçu devient périmé (409) si une version ou un niveau a changé depuis. Une écriture ne va qu'à une seule adresse ; si la réponse n'est pas entendue, l'erreur dit que l'état est inconnu et Koncierge relit.

## Produire un message encodé

Dans « Produire un message », nommez un schéma pour la valeur et, si vous voulez, pour la clé : un sujet et une version ou « latest ». Le JSON saisi est encodé comme le fait le sérialiseur Confluent. Avro gère les types logiques usuels (dates, horodatages, décimaux, uuid), Protobuf le mapping JSON standard, et JSON Schema est vérifié avant toute écriture. Un message non conforme bloque l'aperçu et nomme le champ fautif. Le journal garde l'id, le sujet, la version et la taille, jamais le contenu. Si le broker ne répond pas en 30 s, l'action est rapportée en échec alors que le message a pu être écrit : regardez le topic avant de réessayer.

## Notes de compatibilité

Confluent Schema Registry et Karapace ont été rejoués de la même façon. Karapace n'a pas de mode `READONLY` ni de route de version : `koncierge check` n'affiche donc pas sa version. Apicurio et le registre de Redpanda n'ont pas été essayés.

## Voir aussi

- [Kafka Connect](kafka-connect.md)
- [Sécurité et approbations](security-and-approvals.md)
- [Masquage](masking.md)
