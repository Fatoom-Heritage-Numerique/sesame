<!-- Source : spécification de l'opérateur (dépôt Fatoom-Heritage-Numerique/Fatoom), décisions prises sur Sésame -->

# 0082 · Un dépôt du PIN dont le défi précède un autre dépôt est refusé

**Date** : 2027-01-01 · **Statut** : actée (décision de l'opérateur) · précise [0017](0017-protocole-de-pin-grappe-de-trois-vm.md) et [0081](0081-retour-arriere-et-registre-noye.md)

## Contexte et menace

Un dépôt `nouveau_pin` ou `redepot` remplace la clé OPRF du titulaire. L'app écrit ensuite chez le client la copie de la clé maître qui va avec l'évaluation reçue. Sésame appliquait les dépôts dans l'ordre où ils lui arrivaient : une demande ancienne, signée et au défi encore valable, retenue par le réseau ou par un relais entre VM, pouvait donc être appliquée après une plus récente.

Le titulaire avait alors reçu sa confirmation et sa copie était écrite, mais Sésame évaluait sous une autre clé. Son nouveau PIN, pourtant juste, échouait sur tout autre appareil, et chaque essai y était décompté. Il ne le découvrait qu'en perdant son téléphone.

La panne suffit ; aucun attaquant n'est nécessaire. Qui contrôle le réseau ou le client pouvait aussi la provoquer en retenant une demande, sans rien ouvrir pour autant.

## Décision

- **La marque d'ordre est le défi déjà signé.** La grappe tient, dans l'enregistrement de chaque titulaire, le **nombre de dépôts** `nouveau_pin` et `redepot` appliqués : le rang. Un enregistrement absent vaut 0. En tirant un défi, la VM lit ce rang dans sa propre copie et le garde avec le défi.
- **Un `nouveau_pin` ou un `redepot` n'est appliqué que si le rang n'a pas changé depuis son défi.** Sinon, `defi_invalide` (409) : la clé et les essais ne changent pas. La limite de 10 appels par heure compte ce refus.
- **Contrôle fait deux fois** : par le leader, après la signature et la limite par `uid`, avant toute écriture ; puis par chaque réplique à l'application de l'entrée, seul contrôle qui tranche entre deux dépôts validés ensemble. Dans ce second cas, le changement de grappe a pu être inscrit au registre, ce qui est exact : l'autre dépôt est dans la même grappe. Une fois un dépôt appliqué, le rang ne redescend pas : aucun défi tiré avant lui ne vaut plus.
- **Un changement de grappe qui attend sa ligne (0081) garde le rang de son défi.** Si un autre dépôt est appliqué pendant l'attente, il est refusé : par `pin_indisponible_temporaire` quand la ligne a changé, sinon par `defi_invalide`.
- **`ouverture` n'est pas concernée** : elle garde la clé, donc la copie écrite chez le client, et ne change pas le rang.
- **Le relais entre VM porte le rang** à côté du canal ; un relais sans rang est refusé. L'instantané de la grappe le porte aussi : une VM remplacée et un nouveau leader le retrouvent. Une nouvelle grappe repart de 0, et un défi tiré avant elle est déjà refusé par son `grappeId`.
- **Le rang reste dans la grappe** : il n'est ni rendu au client, ni journalisé, ni recopié au registre. Aucune route, aucune forme de requête ou de réponse, aucun code d'erreur et aucun vecteur ne change.
- **Ce que fait l'app d'un dépôt refusé** : pour un `nouveau_pin` refusé par `defi_invalide`, elle redemande un défi et signe de nouveau, une fois. Un `redepot` envoyé puis refusé, quel que soit le code (`defi_invalide`, `reessayer_plus_tard`, `instance_inconnue`, `canal_invalide` ou un autre), n'est pas renvoyé par l'app d'elle-même et attend la prochaine saisie du PIN : un nouveau PIN a pu être choisi entre-temps, et un nouveau défi ferait admettre l'ancien. Un dépôt resté **sans réponse** n'est jamais renvoyé par l'app d'elle-même.

## Alternatives écartées

- **Numéro d'ordre tenu par l'app et signé** : il change le message signé, donc le contrat et les vecteurs. Deux téléphones ne partagent pas de compteur, et une réinstallation perd le sien.
- **Date de l'appareil signée** : même changement de contrat. L'horloge d'un téléphone peut reculer, et une date en avance bloquerait tous les dépôts suivants.
- **Ordre des heures de tirage des défis, à l'horloge de Sésame** : deux VM peuvent s'écarter de quelques secondes, et un défi tiré avant un dépôt appliqué sur une autre VM pourrait sembler plus récent.
- **Rang rendu à l'app, puis signé par elle** : même garantie, avec un champ de plus au contrat et un rang visible de qui demande un défi.
- **Effacer les autres défis du titulaire à chaque dépôt** : les défis vivent dans la mémoire de chaque VM ; une VM injoignable garderait les siens.
- **Rang recopié au registre** : il survivrait à une nouvelle grappe, où il ne sert à rien.

## Conséquences et limites

- **Deux appareils qui changent le PIN presque ensemble** : Sésame ordonne les dépôts, pas l'écriture des copies chez le client. Si les deux copies s'y écrivent dans l'ordre inverse, le PIN ne rouvre plus sur un nouvel appareil ; le code de récupération rouvre, et un nouveau choix de PIN rétablit l'accord (`THREAT_MODEL.md`, limite 19 (m)).
- Une réponse perdue reste une réponse perdue : le dépôt a pu être appliqué sans que l'app ait reçu son évaluation, et l'ancienne copie ne répond alors plus à la clé. Seul un nouveau dépôt rétablit l'accord.
- Une VM en retard de quelques battements peut tirer un défi au rang déjà dépassé : le dépôt est refusé à tort, jamais admis à tort, et un nouveau défi suffit.
- Une `ouverture` retardée peut encore rendre ses 10 essais à un PIN choisi après elle. Elle exige la signature de la clé de vie et une évaluation sur le même canal, et ne change pas la clé.
- Un entier de plus par titulaire dans la mémoire de la grappe et dans son instantané.

## Documents concernés

`ARCHITECTURE.md` §9.1 à §9.3 et §10.5 ; `API.md` §1.5, §2.12 et §6 ; `THREAT_MODEL.md` §2 (19) ; `README.md`.
