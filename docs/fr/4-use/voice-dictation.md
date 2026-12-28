# Dictée vocale

Parler à l'assistant au lieu de taper : un modèle local de transcription écrit le texte dans le brouillon.

Le panneau de l'assistant peut recevoir la parole : un bouton micro enregistre, le son part vers un point d'accès de
transcription, et le texte s'insère à l'endroit du curseur dans le brouillon. En mode mains libres (le mode par défaut,
voir plus bas) la question part ensuite seule ; mode coupé, rien n'est jamais envoyé sans vous. La dictée n'existe
que si l'assistant est configuré (`assistant.url` et `assistant.model`) et que `assistant.transcription` est renseigné ;
sinon le bouton n'apparaît pas.

```yaml
assistant:
  transcription:
    url: http://speaches:8000/v1
    model: Systran/faster-whisper-small
    api_key_file: stt.key   # facultatif
    language: fr
```

Koncierge appelle `<url>/audio/transcriptions` (format OpenAI) : ajoutez seulement la base, `/v1`. Le serveur de
transcription est distinct du modèle de conversation.

**Mains libres.** Un clic sur le micro, puis plus rien à toucher : parlez, taisez-vous. Après environ une seconde de
silence l'enregistrement s'arrête seul, le texte transcrit s'affiche dans le brouillon, et la question part au bout de
3 secondes. Pendant ce délai, `Échap`, « Corriger », un clic ou une frappe dans la zone annulent l'envoi et gardent le
texte ; « Envoyer » ou `Entrée` envoient tout de suite. Le carré rouge arrête l'enregistrement sans attendre le silence ; la question part ensuite de la même façon.

Rien ne part seul quand l'enregistrement atteint sa limite d'une minute, quand rien n'a été entendu, quand le modèle de
transcription ne répond pas ou quand le panneau a été fermé entre-temps : le texte reste dans le brouillon. Le silence ne
compte qu'une fois la parole entendue, on peut donc réfléchir avant de parler. Dans une pièce bruyante le silence n'est
pas détecté : une ligne le signale après 20 secondes, et le carré rouge termine la dictée.

Le mode se coupe dans le menu du compte (en haut à droite), case « Dictée mains libres ». Le choix reste dans ce
navigateur, car il dépend du micro et de la pièce. Case décochée : un second clic arrête l'enregistrement et le texte
est déposé sans être envoyé.

**Serveurs compatibles.** [Speaches](https://speaches.ai) (image `ghcr.io/speaches-ai/speaches:latest-cpu`) est celui du
laboratoire (`lab/compose.yaml`, profil `dictee`). Tout serveur qui expose `/v1/audio/transcriptions` à la façon
d'OpenAI devrait convenir, par exemple vLLM ou Ollama avec un modèle audio ; ces deux-là n'ont pas été essayés.

**HTTPS ou localhost.** Un navigateur n'autorise le micro que sur une page en HTTPS ou sur `localhost`. Pour un Koncierge
sur un hôte distant et sans HTTPS, ouvrez un tunnel puis visitez l'adresse locale :

```text
ssh -L 8090:127.0.0.1:8090 <hôte>
```

puis `http://localhost:8090`.

**Hors ligne.** Le serveur télécharge son modèle au premier usage. Sans accès au réseau : sur un poste connecté,
téléchargez le modèle, copiez-le dans le volume de cache du serveur (pour Speaches, `/home/ubuntu/.cache/huggingface/hub`
dans le conteneur), puis démarrez le serveur avec `HF_HUB_OFFLINE=1`.

**Laboratoire.** `KONCIERGE_LAB_CONFIG=./koncierge-dictee.yaml docker compose -f lab/compose.yaml --profile koncierge
--profile dictee up -d --build` démarre Speaches et un Koncierge configuré pour la dictée ; le laboratoire ordinaire ne
change pas.

**Ce qui est journalisé.** Le journal d'audit garde la durée et la taille de chaque dictée, jamais le son ni le texte.
Le son (2 Mio au plus) est relayé tel quel au serveur de transcription et n'est pas conservé par Koncierge.

## Voir aussi

- [L'assistant avec un modèle local](assistant-local-model.md)
- [L'assistant](assistant.md)
- [Lecture à voix haute](read-aloud.md)
- [Configuration](../3-configure/yaml-and-database.md)
