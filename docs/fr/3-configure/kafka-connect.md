# Kafka Connect

Cette page répond à : comment connecter Kafka Connect, et que faire des connecteurs ?

Un cluster déclare un ou plusieurs clusters Connect sous `connect:` : un nom, les adresses des workers (n'importe quel worker répond pour tout son cluster ; essayés tour à tour, 10 s par appel), et les options d'authentification et de TLS du registre. L'état est lu toutes les 30 s. Les topics d'un connecteur sont demandés quand il est vu la première fois, puis toutes les 5 minutes.

## L'écran Connect

- Connecteurs avec nature (source ou sink), classe, état, tâches et workers, erreur et trace, topics. Filtres sur l'état, le topic, le groupe et le nom.
- Un sink est lié à son groupe `connect-<nom>` et à ses topics, dont les pages nomment à leur tour les connecteurs.
- Les configurations montrent les secrets masqués : noms contenant `password`, `passphrase`, `secret`, `token`, `credential`, `jaas`, `user.info`, ou une clé privée, d'API, de compte ou de keystore, ou finissant par `authorization` ou `signature` ; mot de passe de chaque adresse, même dans une liste ; et secrets écrits dans d'autres valeurs ou dans une trace (`nom=valeur`, un en-tête, une clé privée, ou la valeur même d'un secret du connecteur). Connect donne ses secrets en clair à qui les demande : ce masquage les garde hors des réponses, de la base, du journal, des notifications et de l'assistant de Koncierge. Une référence `${...}` n'est pas un secret. Un secret cité sous une forme rare peut encore échapper au masque : préfère ces références dans tes configurations.
- Un réglage secret dont le nom ne dit rien (`source.cluster.foo`) se déclare dans `secret_settings`, sur le cluster Connect : noms exacts, casse ignorée. Sa valeur est alors masquée partout, comme les autres.

  ```yaml
  connect:
    - name: main
      urls: [https://connect1.example:8083]
      secret_settings: [source.cluster.foo]
  ```

## Ce qui ne va pas

Un connecteur ou une tâche à l'état FAILED est un problème `connector_failed` (avertissement) avec le début de sa trace. Un Connect qui ne répond pas est `connect_unreachable` (information). Les deux passent par les [alertes](alerts-and-thresholds.md). Un connecteur n'est `RUNNING` que si lui et toutes ses tâches le sont.

## Historique

Connect ne garde que le dernier état : Koncierge compare donc chaque lecture à la précédente et écrit les changements dans le journal, avec leur auteur : une personne via Koncierge, « hors Koncierge », ou « inconnu ». Événements : `connector.failed`, `connector.recovered`, `connector.created`, `connector.deleted`, `connector.config_changed` (clés seulement, secrets jamais comparés), `connector.state_changed` et `connect.gap`. Un redémarrage a son résultat : tenu 30 minutes, rechuté, ou encore en observation. La vue Historique montre une frise d'état, le lag du sink et une phrase qui résume. Ce qui n'est pas connu est hachuré, jamais comblé.

## Actions

Les opérateurs d'un cluster avec `actions.enabled` peuvent mettre en pause, reprendre, redémarrer (seul, avec toutes les tâches, ou avec les tâches en échec seulement) et arrêter des connecteurs, et redémarrer une tâche. Chacune passe par l'aperçu, la confirmation et le journal, et relève de la famille d'approbation `ecosystem`.

- **Arrêter** (Connect 3.5 et suivants) libère les tâches ; configuration et offsets restent.
- **Offsets** (Connect 3.6 et suivants) : les offsets d'une source sont montrés et modifiés une fois le connecteur arrêté. Les offsets d'un sink sont les positions de son groupe.
- **En masse** : jusqu'à 200 connecteurs d'un même cluster Connect (redémarrer les tâches en échec, pause, reprise, arrêt), une seule approbation pour l'ensemble, chaque connecteur relu juste avant son tour.
- **Créer, modifier, supprimer** : la validation propre au plugin est lancée dans l'aperçu et chaque erreur est montrée sur son champ. La suppression est aussi `destructive`.
- **Causes probables** : la trace d'une tâche en échec est comparée à douze motifs (message illisible, schéma incompatible, topic absent, droits, délai dépassé...). C'est une piste, jamais une certitude.

## Santé, inventaire, récurrences

Le panneau Workers montre les tâches et la santé de chaque worker (Connect 3.9 et suivants). La file des rejets d'un sink compte son topic de lettres mortes sur 24 heures. L'inventaire signale les topics internes et les configurations à risque, sur ce qui a été lu seulement (« non vérifié » sinon). La carte des récurrences montre par jour de semaine et par heure quand un connecteur échoue.

## Niveau de log temporaire

Un opérateur peut relever le niveau d'un logger Connect pour 5, 15, 30 ou 60 minutes, par le chemin habituel. À l'échéance, Koncierge remet seul le niveau d'origine, la seule écriture qu'il fait sans clic ; l'aperçu l'annonce. Un niveau changé par quelqu'un d'autre n'est jamais écrasé.

## Piloté ailleurs

Dans les réglages du cluster Connect, `repository` dit qu'un dépôt pilote les connecteurs (les gestes peuvent être écrasés à la prochaine synchronisation) ; `none` ne dit rien. « Copier la configuration » donne le JSON avec les secrets masqués.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Sécurité et approbations](security-and-approvals.md)
- [Schema Registry](schema-registry.md)
