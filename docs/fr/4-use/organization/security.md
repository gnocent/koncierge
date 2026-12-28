# Sécurité

Cette page répond à : qui peut lire et écrire quoi, avec quels comptes et quelles limites ?

## Ce que l'écran montre

Le cluster tel que Kafka le dit maintenant, sans historique. Trois onglets :

- **ACL** : qui peut écrire et lire chaque ressource, **Par ressource** ou **Par compte**, avec les droits donnés à tout compte,
  les refus et les super.users.
- **Comptes** : les comptes SCRAM, ce qu'ils lisent et écrivent, leur mécanisme et leurs itérations, ceux à revoir d'abord.
  Jamais un secret.
- **Quotas** : les limites par broker, la règle la plus précise d'abord, et celles sans effet.

Chaque onglet se lit en **Dessin** ou en **Tableau**. Les droits sont calculés comme le fait l'autorizer standard de Kafka : un
refus l'emporte ; Read, Write, Delete et Alter autorisent Describe. Ce qui ne peut pas être lu (pas d'autorizer, droit
manquant, super.users non dits par les brokers) est annoncé, pas deviné.

## Ce que tu peux faire

- Chercher un compte ou un topic ; poser la question **Qui peut ?**.
- Sur un cluster ouvert aux actions de sécurité : **Nouvelle ACL…**, **Retirer des ACL…**, **Nouveau compte…**,
  **Changer son secret…**, **Retirer le compte…**, **Nouveau quota…**, **Changer la limite…**, **Retirer un quota…**. L'aperçu
  dit qui gagne et perd des droits ; un changement qui verrouillerait Koncierge est refusé. Un mot de passe n'est montré qu'une
  fois.
- L'assistant peut préparer une ACL, jamais l'exécuter.

## Raccourcis

La colonne de droite ouvre **Ses droits, un par un**, les topics, les consumer groups, les fiches et le journal.

## Voir aussi

- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Approbations](../operations/approvals.md)
- [Événements](../operations/events.md)
