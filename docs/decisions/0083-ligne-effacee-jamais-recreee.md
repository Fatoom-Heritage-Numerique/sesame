<!-- Source : spécification de l'opérateur (dépôt Fatoom-Heritage-Numerique/Fatoom), décisions prises sur Sésame -->

# 0083 · Une ligne de titulaire effacée n'est jamais recréée vierge

**Date** : 2027-01-01 · **Statut** : actée (décision de l'opérateur ; forme du contrôle choisie à la mise en œuvre) · revoit [0022](0022-reprise-publiee-avec-ou-sans-sauvegarde.md), [0051](0051-arret-de-plus-de-2-heures-et-premiere-version.md) et [0081](0081-retour-arriere-et-registre-noye.md) · précise [0021](0021-registre-signe-et-borne-publique.md)

## Contexte et menace

Qui écrit dans la base du registre sans passer par l'enclave ne doit gagner que le pouvoir de bloquer. Une ligne modifiée ou remise dans une version d'avant est rejetée (0078, 0080, 0081). Une ligne **effacée** pouvait encore être recréée, vierge, de deux façons :

- le **rejeu d'un premier enrôlement** : le marqueur d'inscription ne distinguait pas une création interrompue avant sa ligne d'une ligne inscrite puis effacée ;
- l'enrôlement contre **`cleViePubAttendue`**, admis pendant toute reprise publiée. La toute première version en est une (0051) : elle l'acceptait donc durant toute sa vie, pour tout coffre dont la ligne manquait, contre une clé que fournit le client (`THREAT_MODEL.md`, limite 54).

La ligne vierge avait tout oublié : générations de charte, donc proches révoqués, refus de rôle, preuve de vie, décès en cours, grappe du PIN, rotation, suppression du titulaire.

## Décision

- **Des objets « ligne inscrite »** dans le bucket des marqueurs, avec les mêmes droits et la même rétention que le marqueur, création et lecture seulement : `lignes/<hex(SHA-256(uid))>`, commun à toutes les versions, et `lignes/<hex(SHA-256(uid))>/<imageDigest>`, un par version qui a réécrit la ligne. Ils ne contiennent rien d'autre qu'un numéro de format.
- **Ils sont créés avant la première réécriture de la ligne par chaque version**, quel que soit le geste, dans la transaction qui réécrit, et non après la création de la ligne. Leur création échoue ⇒ rien n'est inscrit. La ligne porte ensuite dans `inscrite` l'empreinte de cette version : ses réécritures suivantes n'appellent plus le bucket. Aucun fait porté par la ligne n'existe donc sans l'objet de la version qui l'a écrit.
- **Ligne absente et objet commun présent ⇒ `titulaire_indisponible`**, même avec la preuve de la clé du marqueur. Le contrôle est refait dans la transaction qui crée la ligne : une demande retardée, jugée avant que l'objet existe, ne recrée rien.
- **Ligne absente sans l'objet** : la ligne n'a jamais existé, ou n'a jamais été réécrite depuis sa création ; elle ne portait rien à protéger. Le rejeu prouvé la recrée, comme avant. Pendant une reprise, `cleViePubAttendue` doit alors être la clé du marqueur, la seule que cette ligne ait pu porter ; sinon, `titulaire_indisponible`.
- **Seule une reprise publiée postérieure la rétablit** : `cleViePubAttendue` est refusée par `titulaire_indisponible` quand l'objet de la version en service existe, car la perte que cette reprise répare a eu lieu avant que cette version écrive. `/vie` et `/etat` ne répondent alors pas `details.reprise`.
- **Une ligne recréée pendant une reprise reçoit ses objets aussitôt après son écriture**, et non avant : un échec ou une simple reprise de la transaction bloquerait sinon le compte que l'on répare. Si leur création échoue, `/enroler` répond `registre_indisponible` ; la ligne est là, et le rescellement qui suit les crée.
- **L'étape de démarrage d'une reprise**, décrite par 0022, n'est pas encore construite ; elle recréera aussi ces objets, et doit l'être avant toute reprise avec sauvegarde.
- **Contrat intact** : aucune route, aucune forme, aucun code et aucun vecteur ne change.

## Alternatives écartées

- **Objet créé après la première écriture de la ligne, rescellement qui le crée s'il manque, `charte/generation` refusée sans lui** : la protection ne couvrirait que les révocations, alors que tous les gestes écrivent sur la ligne, et une panne entre les deux écritures laisserait un coffre à réparer.
- **Objet créé avant la ligne** : une création interrompue bloquerait le compte, et le marqueur d'inscription suffirait à le faire.
- **Objet vérifié à chaque geste, sans `inscrite`** : un appel au bucket par geste, sous la sérialisation des écritures, pour un fait qui ne change qu'une fois.
- **Copier les générations de charte dans le bucket** : un objet par geste et un second registre à tenir.
- **Un seul objet, avec l'empreinte de la première version qui a réécrit la ligne** : pendant une reprise ultérieure, une révocation inscrite par la version en service serait encore oubliée avec la ligne.
- **Refuser `cleViePubAttendue` à toute première version** : une règle propre à une version, alors que l'objet de chaque version couvre aussi les reprises ultérieures.

## Conséquences et limites

- **Qui écrit dans la base peut bloquer un compte en effaçant sa ligne**, jusqu'à une nouvelle reprise publiée : ni ouverture, ni révocation, ni preuve de vie, ni suppression, ni annulation d'un décès en cours ; aucune transmission n'a lieu non plus pour ce titulaire. Sésame publie `ligne_absente` dans sa borne quand il rencontre ce cas, mais ne peut pas alerter le titulaire : sa fiche d'alerte était dans la ligne. L'app reçoit `titulaire_indisponible`.
- **Qui pourrait créer des objets dans le bucket des marqueurs bloquerait de même** : seule la charge attestée en a le droit (`ARCHITECTURE.md`, §4).
- **Pendant une reprise, une ligne que la version en service n'a encore ni réécrite ni recréée**, mais qu'une version d'avant a réécrite, se ré-enrôle si elle est effacée contre la `cleViePubAttendue` que fournit le client, et perd les faits que les versions d'avant y avaient inscrits : Sésame ne distingue pas cette perte de celle que la reprise répare (limite 54). Elle sort de ce cas à sa première réécriture, preuve de vie comprise.
- **Un objet peut exister sans qu'aucun fait soit inscrit**, si la transaction échoue après sa création : la ligne reste intacte, mais, effacée ensuite, elle n'est plus recréable.
- **Quelques secondes séparent la recréation d'une ligne, pendant une reprise, de la création de ses objets** : effacée dans cet intervalle, elle peut encore être recréée ; elle ne porte alors que sa nouvelle clé.
- **Suppression définitive** : un `uid` supprimé ne se ré-enrôle jamais, même si sa pierre tombale est effacée, au cas de la limite 54 près.
- La première réécriture d'une ligne par chaque version dépend du bucket des marqueurs ; pour un coffre neuf, c'est en pratique le dépôt du PIN ou la fiche d'alerte, à sa création. Deux versions en service ensemble refont ces appels à chaque fois que l'une réécrit après l'autre.
- Les objets suivent la rétention de 10 ans du marqueur (limite 55).
- Les documents des sous-collections (ouvertures, essais, identités) ne sont pas couverts : leur effacement garde les effets décrits par `THREAT_MODEL.md` (limite 22).

## Documents concernés

`ARCHITECTURE.md` §4, §6.1, §6.2, §6.4 et §11.8 ; `API.md` §2.3, §2.4, §2.11 et §6 ; `THREAT_MODEL.md` §1 et §2 (8, 24, 54, 55) ; `README.md`.
