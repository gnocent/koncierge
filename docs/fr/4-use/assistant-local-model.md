# L'assistant avec un modèle local

L'assistant parle à tout point d'accès compatible OpenAI : un modèle servi sur votre réseau convient, et rien ne sort
alors de chez vous. Cette page dit comment le brancher, et ce qu'un essai sur processeur seul a donné.

## Brancher un serveur local

Exemple avec [Ollama](https://ollama.com) sur la même machine :

```yaml
assistant:
  url: http://127.0.0.1:11434/v1
  model: qwen2.5:7b
  label: "Qwen 2.5 7B (local)"
  timeout: 9m
  language: fr
```

Aucune clé n'est demandée (`api_key_file` reste vide). Deux réglages du serveur comptent avant le premier essai :

- **La fenêtre de contexte.** Une question part avec les consignes et la description des outils : environ 71 000 tokens
  mesurés sur la 0.60, et jusqu'à 94 000 à la fin d'une question en plusieurs étapes. Une fenêtre plus petite coupe ce
  texte ; réglez-la à 131 072 (`num_ctx`).
- **Le nombre de fils.** Dans un conteneur limité à une partie des cœurs, le serveur de l'essai lançait un fil par cœur
  de l'hôte : 0,1 à 0,2 token par seconde. Fixé au nombre de cœurs alloués (`num_thread`), le même modèle rend 9 tokens
  par seconde.

Avec Ollama, les deux se fixent dans un modèle dérivé :

```text
FROM qwen2.5:7b
PARAMETER num_ctx 131072
PARAMETER num_thread 12
```

## Ce que l'essai a donné

Essai du 14 décembre 2026 : Koncierge 0.37, cluster simulé `demo`, Qwen 2.5 7B servi par Ollama sur 12 cœurs d'un
processeur de 2019, sans carte graphique. Huit questions de l'usage courant, délai de 9 minutes.

| Mesure | Résultat |
|---|---|
| Lecture de la question (8 200 tokens) | environ 4 minutes à chaque tour |
| Écriture de la réponse | 9 tokens par seconde |
| Réponses rendues avant le délai | 5 sur 8, en 25 secondes à 5 minutes |
| Questions où un outil a été appelé | 1 sur 8 (puis délai dépassé) |
| Réponses appuyées sur une lecture du cluster | 0 sur 8 |
| Réponses avec un dessin | 0 sur 8 |

Le modèle de cette taille décrit l'outil à appeler au lieu de l'appeler : il ne lit donc pas le cluster, et ses réponses
restent générales. **Sur processeur seul, avec un modèle de 7 milliards de paramètres, l'assistant n'est pas utilisable.**

L'essai n'a pas été rejoué depuis. La 0.60 envoie près de neuf fois plus de tokens, car l'assistant a plus d'outils : à la
même vitesse de lecture, un tour prendrait environ 35 minutes (calculé, pas mesuré).

Ce que l'essai ne dit pas : le comportement d'un modèle plus grand ou d'un serveur avec carte graphique, non mesurés.
Le choix d'un modèle local doit se faire sur sa tenue des appels d'outils, puis sur sa vitesse de lecture.

## Voir aussi

- [L'assistant](assistant.md)
- [Configuration](../3-configure/yaml-and-database.md)
- [Dictée vocale](voice-dictation.md)
