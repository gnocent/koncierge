# Lecture à voix haute

Les explications des écrans et les réponses de l'assistant peuvent être lues à voix haute, phrase par phrase.

**L'activer.** Dans le menu du compte (en haut à droite), cochez « Lecture à voix haute », ou touchez le haut-parleur d'une
explication. Le choix reste dans ce navigateur. La case n'apparaît que si une voix existe. `Échap` fait taire la voix, tout
comme le micro de la dictée.

**Quelles voix.** Deux sources, dans cet ordre :

1. La voix du serveur, si l'administrateur en a configuré une (ci-dessous). C'est celle que tout le monde entend.
2. Sinon, une voix installée dans votre navigateur, dans la langue de l'interface. Une voix qui travaille en ligne n'est
   jamais utilisée : le texte quitterait votre poste.

```yaml
assistant:
  url: http://llm:8000/v1
  model: mon-modele
  speech:
    url: http://kokoro:8880/v1
    model: kokoro
    voice: ff_siwis         # la voix de toutes les langues, sauf celles nommées dessous
    voices: {en: af_heart}  # facultatif : une voix par langue de l'interface (en ou fr)
    api_key_file: tts.key   # facultatif
```

Koncierge appelle `<url>/audio/speech` (format OpenAI, mp3 demandé) : ajoutez seulement la base, `/v1`. `model` et `voice`
sont requis avec `url`, et la voix va avec `assistant.url`. Le fichier de clé est lu au démarrage, jamais montré ni exporté.
Vide par défaut : la voix du navigateur est utilisée. Rien à choisir à l'écran : la voix est celle de l'administrateur.

**La voix conseillée en français : Kokoro**, servie par [Kokoro-FastAPI](https://github.com/remsky/Kokoro-FastAPI). Ses voix sont dans
l'image : rien à télécharger ensuite, elle marche sans accès à Internet et sur un simple processeur.

```sh
docker run -d --restart unless-stopped -p 8880:8880 ghcr.io/remsky/kokoro-fastapi-cpu:v0.11.0
```

Comptez 2 Go de mémoire, et une à trois secondes avant le premier mot sur une machine disponible : la voix occupe plusieurs
cœurs pendant qu'elle calcule. Sur une machine à nombreux cœurs, partagée avec d'autres programmes, ajoutez `-e OMP_NUM_THREADS=12` :
un tiers de temps en moins à l'essai, sur 36 cœurs. Pour que l'attente reste courte, Koncierge envoie un début de phrase bref, prépare la suite pendant
la lecture, et garde les derniers sons : une explication déjà lue, même par quelqu'un d'autre, repart aussitôt. « La voix arrive… »
s'affiche pendant l'attente. Pour donner une voix à chaque langue, nommez-la dans `voices` ; `voice` lit les autres.

Plus rapide, mais moins nette : Piper, par [speaches](https://github.com/speaches-ai/speaches), avec `model: speaches-ai/piper-fr_FR-siwis-medium`
et `voice: siwis`. Gardez le modèle en mémoire (`WHISPER__TTL=-1`), sinon la première phrase après une pause attend son chargement.

**Ce qui est dit.** Les unités et les abréviations sont dites en entier : « 1,5 msg/s » devient « 1,5 message par seconde », « 5 j 21 h »
« 5 jours 21 heures », et les points d'un nom de topic ne se disent pas. En français, les nombres sont dits en lettres (« 93 % »
devient « quatre-vingt-treize pour cent »), et un deux-points ou un point-virgule fait une vraie pause. L'écran, lui, ne change pas.

Si la voix du serveur ne répond pas, la lecture s'arrête et une ligne le dit une seule fois ; la voix du navigateur ne prend
jamais le relais (une seule voix par lecture), et l'écran reste en place.

**Ce qui part, et où.** Chaque phrase (en plusieurs fois quand elle est longue) part vers votre serveur de voix, par Koncierge, et le son
(2 Mio au plus) revient. Koncierge garde les derniers sons dans sa mémoire seulement (32 Mio au plus, perdus à l'arrêt), jamais le
texte. Le journal d'audit garde la longueur et la durée, une ligne par minute au plus pour chaque personne, jamais le texte. Une redirection vers un autre hôte est refusée.

## Voir aussi

- [L'assistant](assistant.md)
- [Dictée vocale](voice-dictation.md)
