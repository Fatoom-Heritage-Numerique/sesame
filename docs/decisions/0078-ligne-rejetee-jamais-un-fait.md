<!-- Source : spécification de l'opérateur (dépôt Fatoom-Heritage-Numerique/Fatoom), décisions prises sur Sésame -->

# 0078 · Une ligne rejetée du registre ne vaut jamais comme un fait inscrit

**Date** : 2026-12-23 · **Statut** : actée (décision de l'opérateur) · **revue depuis** ([0080](0080-ligne-a-sa-place-et-temoin-de-reprise.md))

## Contexte et menace

À chaque lecture, Sésame vérifie la `sig` et la fraîcheur d'un document du registre, et le tient pour rejeté si l'une manque (`ARCHITECTURE.md` §6.3). Le contrôle était appliqué à la ligne `titulaires/{uid}`, mais pas par tous les lecteurs de ses sous-collections, qui doivent eux-mêmes regarder l'état de chaque ligne lue.

Menace : **qui écrit dans la base du registre sans passer par l'enclave** ne doit gagner que le pouvoir de bloquer, jamais celui de faire croire à Sésame un fait qu'il n'a pas inscrit, ni de lui en faire oublier un.

## Décision

- Un signalement rejeté ne compte jamais comme une transmission. Un seul signalement rejeté fait refuser tout ce qui lit les signalements de ce titulaire : `session/ouvrir` (`code_refuse`, motif journalisé, code compté comme les autres refus), remise du jeton et `session/ouvrir-cles` (session fermée, `session_expiree`), `lettre/secours`, `deces/signaler` et `etat` (`titulaire_indisponible`), lettres et rappels de la tâche horaire. La règle vaut aussi pour le contact de confiance du vivant du titulaire.
- `vie` répond et montre le signalement rejeté, sans rien inscrire, `transmis` ne comptant que les signalements valides. `deces/annuler` reste admise avant l'échéance et réécrit le signalement en l'annulant : ce sens ne fait que clore.
- Une lettre rejetée fait refuser `lettre/secours` pour ce proche ; la tâche horaire ne la suit pas et ne prolonge pas l'invitation qu'elle nomme. Une invitation n'est prolongée que si elle porte l'`uid` du titulaire.
- Un document d'identité rejeté ferme la session (`session_expiree`) : son blocage de 24 h n'est ni oublié ni remis à zéro. Aucune suppression n'est demandée au vérificateur d'identité d'après ce document. De même, un document d'essais rejeté n'est jamais remplacé par un compte neuf.
- Le titulaire est alerté (`ligne_rejetee`, au plus une fois par jour) du rejet de toute ligne qui le concerne, sous-collections comprises, et plus seulement de sa ligne principale.
- Aucun code d'erreur, aucun format et aucun vecteur ne change.

## Alternatives écartées

- **Ignorer la ligne rejetée et juger sur les autres** : un signalement valide recopié depuis une sauvegarde, ou une annulation remplacée par sa version d'avant, disparaîtrait sans bruit ; Sésame oublierait un fait.
- **Rendre une erreur dès la lecture d'une collection** (`Writer.List`) : l'annulation et la preuve de vie, qui doivent rester servies, ne le seraient plus.

## Conséquences et limites

- Qui écrit dans la base peut bloquer un titulaire et ses proches en y posant une ligne rejetée, comme il le pouvait déjà en modifiant la ligne principale ; le blocage se voit (borne, alerte). Il cesse par une annulation avant l'échéance, sinon par une reprise publiée.
- Une preuve de vie n'est pas inscrite tant qu'un signalement est rejeté ; aucune inactivité ne peut être inscrite ni transmise pendant ce temps.

## Documents concernés

`ARCHITECTURE.md` §6.3 et §11.10 ; `API.md` §2.4, §2.5, §2.8, §2.10, §2.14 à §2.17, §2.19 et §6.
