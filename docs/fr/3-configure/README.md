# 3. Configurer

Ce dossier couvre ce que vous réglez une fois Koncierge lancé : où vit chaque réglage, puis une page par domaine (alertes, export, sécurité, masquage, équipes, écosystème, agents, certificats).

Commencez par [yaml-and-database](yaml-and-database.md) : il dit quel fichier ou quel écran utiliser pour tout le reste.

| Page | Elle répond à |
|---|---|
| [yaml-and-database](yaml-and-database.md) | Qu'est-ce qui reste dans le fichier YAML, qu'est-ce qui vit en base, comment fonctionnent les versions et le retour arrière ? |
| [alerts-and-thresholds](alerts-and-thresholds.md) | Comment les problèmes sont-ils notifiés, et comment écrire mes propres seuils ? |
| [thresholds-catalogue](thresholds-catalogue.md) | Quelles métriques un seuil peut-il utiliser, et comment les combiner ou les comparer ? |
| [journal-alerts](journal-alerts.md) | Comment obtenir une seule notification quand un fait survient (topic supprimé, ACL modifiée) ? |
| [mail](mail.md) | Comment écrire et envoyer un courrier à une équipe à partir de ce que montre l'écran ? |
| [export](export.md) | Comment télécharger une liste en CSV ou en JSON ? |
| [observability-export](observability-export.md) | Comment pousser métriques et événements vers un point OTLP ou Elasticsearch ? |
| [security-and-approvals](security-and-approvals.md) | Comment ouvrir les changements d'ACL, de comptes et de quotas, et demander l'accord d'un second opérateur ? |
| [oidc-sign-in](oidc-sign-in.md) | Comment se connecter par un fournisseur d'identité, et quelles sont les limites ? |
| [masking](masking.md) | Comment masquer des champs de messages, et qui en est exempté ? |
| [teams-and-catalogue](teams-and-catalogue.md) | Comment dire qui possède un topic ou un groupe, et décrire les topics ? |
| [schema-registry](schema-registry.md) | Comment connecter un registre, et que peut en faire Koncierge ? |
| [kafka-connect](kafka-connect.md) | Comment connecter Kafka Connect, et que faire des connecteurs ? |
| [broker-host-metrics](broker-host-metrics.md) | Comment lire les métriques internes des brokers et des machines ? |
| [certificates](certificates.md) | Comment être prévenu avant qu'un certificat n'expire ? |

## Voir aussi

- [Installer](../2-install/README.md) pour le premier démarrage et la connexion à un cluster.
- [Utiliser](../4-use/README.md) pour les écrans que ces réglages alimentent.
- [Référence : configuration](../reference/configuration.md) pour chaque option.
