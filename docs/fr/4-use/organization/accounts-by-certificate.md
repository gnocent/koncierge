# Comptes par certificat

Cette page répond à : quel nom Kafka donne-t-il à un certificat, et que peut faire ce nom ?

Dans [Sécurité](security.md), onglet **Comptes**, bloc **Certificats**.

## Ce que montre le bloc

![Dix-neuf comptes par certificat, le listener qui peut donner chaque nom, et un nom qu'aucun ne donne](../../../assets/security-accounts-fr.png)

Kafka ne tient pas de liste des certificats. Koncierge réunit les noms que citent les ACL et les quotas, puis cherche, listener
par listener, lequel peut les donner. Un compte que ni une ACL ni un quota ne nomme n'y est donc pas.

- Une colonne par listener qui demande un certificat : une coche quand il peut donner ce nom, une case vide quand il ne le donne
  pas, une croix quand aucun ne le donne.
- Chaque listener a ses règles (`ssl.principal.mapping.rules`) : le même certificat peut s'appeler
  `CN=facturation,OU=Paiement,O=Exemple` sur l'un et `facturation` sur l'autre. La fiche du compte dit le nom que donne chacun.
- **Nom jamais donné** : aucun listener ne peut donner ce nom, ses ACL ne servent à rien. Un espace après une virgule, une
  majuscule ou une règle suffisent ; **Que faire ?** dit lequel, et propose le plus souvent de copier ses droits vers le nom que
  Kafka donne. Si les règles refusent ce certificat, il n'y a pas de nom vers lequel copier : **Retirer ses ACL…**, ou
  ajouter une règle. Avant de dire « jamais donné », Koncierge relit les réglages des brokers qu'il connaît (ceux de sa dernière
  collecte) et la liste des comptes SCRAM ; s'il ne peut pas, il dit qu'il ne sait pas.
- Aucun nom n'est dit ainsi quand un listener peut donner n'importe lequel (SASL autre que SCRAM, `principal.builder.class` à vous),
  ni quand des contrôleurs à part écoutent autrement qu'en `PLAINTEXT` : les brokers ne disent pas les règles de ce listener.
- **Origine inconnue** : la raison est sous chaque compte (comptes SCRAM pas lus, listener SASL qui peut donner n'importe quel
  nom, règle qui ne se calcule pas).
- L'outil MCP `accounts` donne les mêmes réponses (`origin` : `password`, `certificate` ou `unknown`).

## Essayer un certificat

![Un certificat essayé : un listener donne un nom sans ACL, l'autre un nom qui lit deux topics](../../../assets/security-certificate-fr.png)

**Essayer un certificat…**, en tête du bloc **Certificats**, prend un certificat (texte PEM) ou un nom (`CN=…,OU=…,O=…`) et dit,
pour chaque listener qui demande un certificat, le nom que Kafka lui donnera et ce que ce nom pourra lire et écrire. Rien n'est
envoyé à Kafka ni gardé, et un lecteur peut s'en servir. Le bloc apparaît dès qu'une ACL ou un quota nomme un tel compte ; avant
cela, un opérateur fait l'essai par l'outil MCP `accounts` (`certificate`).

- Ne collez que le certificat (`BEGIN CERTIFICATE`). Une clé privée est refusée dans le navigateur, sans partir, et le champ est vidé.
- Un certificat périmé, pas encore valable ou qui n'est pas fait pour un client est dit refusé. Un certificat signé par lui-même
  n'est pris que par un broker qui le garde dans son propre magasin ; ses dates ne comptent alors pas. Un certificat refusé n'a
  aucun droit à montrer.
- Kafka ne dit pas à quelles autorités un listener fait confiance : la réponse vaut s'il accepte celle qui a signé le certificat.

## Voir aussi

- [Sécurité](security.md)
- [Copier les droits d'un compte](copy-rights.md)
- [Connexion](../../2-install/connect.md)
