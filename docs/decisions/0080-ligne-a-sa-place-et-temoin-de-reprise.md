<!-- Source : spécification de l'opérateur (dépôt Fatoom-Heritage-Numerique/Fatoom), décisions prises sur Sésame -->

# 0080 · Une ligne du registre ne vaut qu'à sa place, un faux signalement ne retient pas les gestes du titulaire, et une reprise laisse un témoin

**Date** : 2026-12-30 · **Statut** : actée (décision de l'opérateur) · revoit [0078](0078-ligne-rejetee-jamais-un-fait.md) · précise [0021](0021-registre-signe-et-borne-publique.md), [0040](0040-bornes-en-echec-hors-du-controle-anti-retour.md), [0051](0051-arret-de-plus-de-2-heures-et-premiere-version.md) · **revue depuis** ([0081](0081-retour-arriere-et-registre-noye.md))

## Contexte et menace

La décision 0078 tient une ligne rejetée hors des faits. Menace, la même : **qui écrit dans la base du registre sans passer par l'enclave** ne doit gagner que le pouvoir de bloquer. Quatre cas lui donnaient davantage :

- la `sig` couvre le contenu d'une ligne, pas sa place : une ligne valide recopiée sous un autre chemin pouvait y passer pour valide, par exemple le signalement échu d'un titulaire chez un autre ;
- un signalement rejeté, posé puis retiré, faisait refuser l'annulation d'un décès ou laissait une preuve de vie sans effet pendant qu'il était là ; une fois retiré, le vrai signalement, jamais touché, arrivait à terme ;
- une lettre rejetée pendant une session était réécrite, donc signée de nouveau avec son contenu ;
- une annulation se vérifiait avec la `cleViePub` d'une ligne dont la `sig` était fausse.

Un cinquième cas ne demande aucune écriture : une version en reprise, première version comprise, ne se souvenait de ses propres bornes que par les 3 dernières heures du bucket d'audit. Après un arrêt plus long, elle repartait de sa constante `reprise`, alors qu'un arrêt de plus de 2 heures ne doit se terminer que par une reprise publiée (0051).

## Décision

- **Chaque ligne porte son chemin** : champ `chemin`, le chemin du document dans la base, écrit par Sésame et couvert par la `sig`. Une ligne lue ailleurs qu'à son `chemin`, ou sans lui, est rejetée comme une ligne à la `sig` fausse. La règle de signature ne change pas. Une ligne écrite avant cette décision, sans `chemin`, est donc rejetée : aucun registre n'existe à cette date, il n'y a rien à reprendre.
- **Une preuve de vie s'inscrit** quand la ligne du titulaire est valide, même si un de ses signalements est rejeté : `vivantLe` avance d'abord, dans une écriture qui ne lit aucun signalement ; les signalements d'inactivité valides sont ensuite annulés ou clos, les signalements rejetés laissés tels quels. Une inactivité signalée au plus tard au `vivantLe` de la ligne ne vaut pas comme une transmission. Ce sens ne fait que fermer. C'est le point de 0078 que cette décision revoit.
- **L'annulation vise le signalement demandé** : un décès valide et non annulé s'annule avant son échéance même si un autre signalement est rejeté. Comme signalement courant, un décès valide et non annulé passe avant un décès rejeté.
- **Un signalement rejeté qui porte une annulation** que Sésame n'a pas inscrite est réécrit, annulé, avant son échéance, comme un signalement rejeté qui n'en porte pas ; après, il reçoit `deja_transmis` : Sésame n'atteste jamais une annulation qu'il n'a pas inscrite. Une annulation valide se rejoue même si un autre signalement est rejeté.
- **Une session ne survit pas à sa transmission** : sans transmission en cours, une session de base `deces` ou `inactivite` ne reçoit plus ni jeton ni clé (`session_expiree`).
- **Les rappels d'un signalement valide partent** même si un autre signalement du titulaire est rejeté, tant que les signalements du titulaire se lisent. La fiche d'alerte d'une ligne à la `sig` fausse ou hors de sa place ne sert jamais : rien ne part, `alerte_refusee` est publié avec `ligne_rejetee`.
- **Une ligne rejetée n'est jamais signée de nouveau à partir de son contenu**, lettre comprise : seule l'annulation d'un signalement, qui ne fait que le clore, y déroge. Une ligne du titulaire à la `sig` fausse ne sert à vérifier aucune signature : `message_refuse`.
- **Une ouverture rejetée** peut être montrée, mais n'avance pas le repère d'`etat`.
- **Témoin de reprise** : une version en reprise crée au bucket d'audit, en création seule, `reprises/<imageDigest>.json` (contenu `{}`) à son premier démarrage ; sans témoin, elle ne démarre pas. Sa constante `reprise` n'est une référence que sans aucune borne de cette version, et 2 heures au plus après la création du témoin ; ensuite, seules comptent ses bornes.
- Aucun code d'erreur, aucune forme de requête ou de réponse et aucun vecteur ne change.

## Alternatives écartées

- **Chemin dans le préfixe du message signé** : même garantie, mais la règle de signature et ses vecteurs changent.
- **Cacher les signalements rejetés** : `vie` ne montrerait plus le blocage, et un signalement rejeté ne s'annulerait plus.
- **Refuser toute ligne rejetée à l'annulation** : une ligne recopiée empêcherait le titulaire d'annuler.
- **Relire toutes les bornes au démarrage** au lieu d'un témoin : une lecture sans plafond, qui grandit avec l'âge de la version.
- **Déduire du registre qu'une version a déjà servi** (`instances/`) : la référence viendrait de ce que le contrôle vérifie.

## Conséquences et limites

- Une version en reprise qui n'a déposé aucune borne 2 heures après son premier démarrage reste en échec fermé : seule une nouvelle reprise publiée en sort.
- Le témoin n'est pas signé. Il ne peut que fermer : qui le créerait avant Sésame raccourcit ou supprime ces 2 heures.
- Qui écrit dans la base du registre peut, tant que ses lignes y restent, faire échouer des réponses de Sésame au titulaire et retenir ses rappels (`THREAT_MODEL.md`, limite 8).
- Effacer le document d'identité d'un proche remet à zéro ses échecs et son blocage de 24 h, comme effacer son document d'essais (`THREAT_MODEL.md`, limite 22).
- Tant qu'un signalement rejeté reste, ouvertures, lettres et nouveaux signalements de ce titulaire restent refusés (0078).

## Documents concernés

`ARCHITECTURE.md` §4, §6 à §6.4, §8.1 et §11.10 ; `API.md` §2.4, §2.5, §2.9, §2.14, §2.15, §2.17 et §2.19 ; `THREAT_MODEL.md` §1 et §2 (8, 22).
