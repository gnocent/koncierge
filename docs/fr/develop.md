# Développer

Cette page répond à : comment compiler, tester et vérifier Koncierge ?

Koncierge est un binaire Go (Go 1.27.5) avec une interface web Svelte dans `web/`, construite dans `web/dist` et embarquée dans le binaire. Les commandes tournent sous Linux.

## Compiler

```bash
make build   # the binary, bin/koncierge, with the embedded interface
make web     # rebuild the interface (npm ci, then npm run build)
```

## Vérifier

```bash
make check   # gofmt, go vet, go test ./..., build: the short one
make verif   # everything: the one command whose green means "ready"
```

`make verif` enchaîne les phases sous `nice` : `gofmt`, `go vet`, les tests Go en mode long, les tests Go sous le détecteur de courses en mode court, le contrôle de
l'interface, la compilation, les tests navigateur, puis les mesures de temps. Une phase rouge n'arrête pas les suivantes (sauf la compilation). La
sortie de chaque phase est dans `bin/verif/<phase>.log`, et la fin est un tableau avec un code de sortie. Il prend la machine pour lui seul et dure
plus de 90 minutes : ne lancez rien à côté.

## Machines lentes

Les tests d'échelle ont des seuils de temps calibrés sur une machine au repos. `KONCIERGE_TEST_SLOW` les étire (un nombre supérieur ou égal à 1). Mettez-la dans
`local.mk`, ignoré par git :

```make
KONCIERGE_TEST_SLOW = 3
```

Elle n'assouplit que les seuils de temps, jamais une assertion sur le comportement. La suite complète des tests d'échelle doit tourner seule, en série.

## Tests ignorés

Aucun n'est ignoré faute de cas. Certains le sont à cause de l'environnement, avec la raison dans `go test -v` : mode court, détecteur de courses,
passes lourdes derrière une variable, image Docker absente, version de Kafka, conditions système.

## Recette sur un banc

Les tests de recette tournent sur un banc Docker de 12 brokers (`bench/`), avec un générateur de trafic donné par `KAFKABEAT` :

```bash
make banc-up       # starts the bench: it slows the machine down
make recette       # plays the acceptance passes
make banc-stop
make recette-complete   # every real pass, one verdict (about 6 hours)
```

Un test ne tire jamais d'images : une image absente fait échouer la passe qui en a besoin, en la nommant. `bash recette/pass-all.sh --dry-run` liste ce qui
serait joué. Des passes dédiées existent pour la sécurité, l'écosystème, les approbations et le masquage, les agents de métriques, l'export Elasticsearch et le disque plein.

## Dépendances

Lancez `make vulncheck` (`govulncheck ./...`) après chaque mise à jour d'une dépendance. `make clean` garde `bin/release-*` et `bin/measures.tsv`.

Voir aussi : [prérequis](2-install/requirements.md), [API REST](reference/rest-api.md), [limites](1-understand/limits.md).
