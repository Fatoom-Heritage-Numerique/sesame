<!-- Source : spécification de l'opérateur (dépôt Fatoom-Heritage-Numerique/Fatoom), décisions prises sur Sésame -->

# 0079 · Avant la première publication de l'app au public : clients disponibles aux testeurs des boutiques avant la mise en service

**Date** : 2026-12-30 · **Statut** : actée (décision de l'opérateur) · revoit [0014](0014-liste-des-versions-compilee.md)

## Contexte et menace

`RELEASE.md` §4, étape 2, exige que l'app qui contient la ligne d'une version soit disponible dans les deux boutiques avant toute mise en service, jamais l'inverse (décision 0014). Or l'opérateur ne publie aucune app au public avant que l'enclave soit en service : sans elle, l'app ne peut pas tenir la promesse faite aux proches. Les deux exigences se bloquent l'une l'autre.

Le blocage ne tient pas à la seule première version. Tant qu'aucune app n'est publiée au public, une version qui en remplace une autre le rencontre aussi : reprise publiée après un arrêt de plus de 2 heures (décision 0051), correction avant le lancement.

Menaces, une de chaque côté :

- **mettre en service une version qu'aucun client ne sait vérifier** : les clients portent la liste des versions compilée et refusent toute empreinte absente (0014) ;
- **distribuer au public une app sans enclave**, qui promet une transmission que rien ne peut encore assurer.

## Décision

- **Toute version mise en service avant la première publication de l'app au public** : les versions des clients qui contiennent sa ligne sont disponibles aux testeurs des deux boutiques (TestFlight, test interne de Google Play) avant la mise en service. La publication au public suit la mise en service.
- **Après la première publication au public, pour toujours** : la règle ordinaire. L'app qui contient la ligne est disponible au public dans les deux boutiques avant la mise en service, jamais l'inverse.
- **Essais d'avant la mise en service** : ils se font sur une version candidate, sans ligne `en_service`, hors du registre, des clés et du bucket d'audit de production. La version 1.0.0 reçoit son tag et sa ligne au moment de sa mise en service, dont ils sont la première étape (`RELEASE.md` §4), jamais pour un essai.

## Alternatives écartées

- **Supprimer l'exigence avant la publication au public** : il faut au moins un client qui sache vérifier l'enclave avant de l'allumer.
- **Publier l'app au public d'abord** : la promesse faite aux proches ne serait pas tenue tant que l'enclave est éteinte.
- **Limiter l'exception à la première version** : une reprise publiée ou une correction avant le lancement resterait bloquée.

## Conséquences et limites

- Jusqu'à la première publication au public, seuls des testeurs utilisent l'enclave. Pendant ce temps, un tiers voit une version `en_service` sans app publique dans les boutiques : cet état est attendu et ne trahit rien (`THREAT_MODEL.md` §2, limite 12).
- Le régime de fusion change dès que la première ligne `en_service` entre dans `versions.json`, donc avant la mise en service elle-même : les 7 jours de publicité s'appliquent à partir de là (décision 0062). Une version candidate, sans ligne, ne le déclenche pas.
- La première version démarre sans aucune borne et prend l'époque 0 pour référence, jusqu'à sa première borne ; ensuite, un arrêt de plus de 2 heures ne se termine que par une reprise publiée, donc par une nouvelle version (décision 0051). Le passage par les testeurs n'y change rien. L'arrêt d'une version candidate, qui ne dépose aucune borne de production, n'impose aucune reprise.
- L'écart de 30 jours entre deux versions et ses exceptions valent aussi avant la publication au public (`RELEASE.md` §4).

## Documents concernés

`RELEASE.md` §4 ; `README.md` (« La liste des versions ») ; `ARCHITECTURE.md` §11.6 ; `THREAT_MODEL.md` §2 (12).
