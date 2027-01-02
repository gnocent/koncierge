# Copier les droits d'un compte

Cette page répond à : comment donner à un compte les mêmes droits qu'à un autre ?

![Quatre ACL, dont un refus, d'un compte à un autre, avant que rien ne soit écrit](../../../assets/security-copy-fr.png)

Pour un opérateur, sur un cluster ouvert aux actions de sécurité (`actions.security: true`) : dans la fiche d'un compte,
**Copier ses droits…** copie vers un autre compte toutes les ACL qui nomment celui-ci. Le dessin met
les deux comptes face à face : chaque ACL de la source, comme le destinataire la recevrait, marquée **à créer**, **déjà là**
ou **retirée**, et le nombre d'ACL du destinataire avant et après (« 1 ACL, puis 4 »). Le destinataire peut ne pas exister encore.

- Un clic sur une ACL la retire de la copie ; l'aperçu suit chaque clic.
- Retirer un refus peut donner au destinataire des droits que ce refus ôtait à la source : la phrase sous le dessin dit lesquels.
- Les refus s'écrivent d'abord : si Kafka en rejette un, aucun droit n'est donné. Ce qu'il a accepté reste ; refaire la copie écrit
  ce qui manque.
- Ne se copient pas : les quotas et le mot de passe du compte. L'écran le dit ; il dit aussi quand il ne les a pas lus.
- Bloqué : même compte des deux côtés, aucune ACL qui nomme la source (un super-utilisateur n'en a pas besoin), plus de 500 ACL
  à créer. Une demande en attente est bloquée si les ACL de la source ont changé depuis : refaites la copie.
- L'assistant et l'outil MCP `plan_acl` (`copy_from`, `principal` reçoit) préparent la copie et donnent le lien ; retirer une ACL
  se fait à l'écran.

## Voir aussi

- [Sécurité](security.md)
- [Approbations](../operations/approvals.md)
- [Comptes par certificat](accounts-by-certificate.md)
