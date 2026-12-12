# Export

Cette page répond à : comment télécharger une liste, une courbe ou une carte en fichier ?

## Listes

Le bouton **Exporter** d'une liste (topics, groupes et familles ; ACL, comptes et quotas ; journal des événements) écrit la liste entière aux filtres de l'écran, pas seulement la page affichée. Koncierge relit l'API page par page (500 lignes à la fois) et n'écrit le fichier qu'une fois la dernière page reçue.

- Une page qui échoue arrête la lecture, dit laquelle et pourquoi, et n'écrit rien : un export tronqué ne passe jamais pour complet. « Reprendre à la page N » repart de cette page.
- Le fichier s'appelle `koncierge-<cluster>-<vue>-<date>.csv` ou `.json` ; la date est celle de la vue.

### JSON

`{cluster, view, at, filters, items}`. `at` est la date de la vue en millisecondes, `filters` ce qui est envoyé à l'API (les vides omis), `items` ce que l'API renvoie, tel qu'elle le renvoie.

### CSV

Deux lignes de commentaire (`# at=<date ISO>` et `# filters=<JSON>`), une ligne d'en-têtes, puis une ligne par élément. Les lignes finissent par CRLF et les cellules sont entre guillemets comme dans la RFC 4180. Les colonnes sont les clés des éléments dans l'ordre de première apparition. Une valeur imbriquée est écrite en JSON dans sa cellule. Pas d'unités, pas de BOM.

## Cohérence

- Le journal est exporté comme l'écran le montre : une ligne par capture et par type. Les événements qu'une ligne résume ne sont pas dans le fichier.
- Une liste de l'organisation lue en direct porte la date de sa première page. Si la topologie est collectée entre deux pages, la liste est relue depuis la première page, deux fois au plus, puis l'export s'arrête sans fichier (« La liste a changé pendant l'export »).
- Les listes de sécurité n'ont pas de date. Un total qui change entre deux pages arrête l'export. Une partie que Kafka refuse de lire (pas de droit `Describe`, pas d'autorisateur) l'arrête aussi, car un fichier vide passerait pour « aucune ACL ».

## Courbes, carte et flux

Chaque courbe (broker, machine, groupe, topic, partition) a le même bouton, avec quatre formats.

- CSV et JSON : la série telle que l'API la sert, points `{t, v}` (`t` en secondes Unix, `v` dans l'unité brute).
- SVG et PNG : l'image de la courbe avec son titre, son échelle, ses dates et ses seuils, dans un fichier autonome. L'image a toujours un fond clair, quel que soit le thème, car elle est faite pour un document.
- La carte et le flux n'ont qu'un format, JSON : `items` est la réponse de l'API que l'écran montre.

## Messages

Les messages ont un export à eux, fait par le serveur. Il suit les règles de [masquage](masking.md).

## Voir aussi

- [Export vers l'observabilité](observability-export.md)
- [Masquage](masking.md)
- [Référence : API REST](../reference/rest-api.md)
