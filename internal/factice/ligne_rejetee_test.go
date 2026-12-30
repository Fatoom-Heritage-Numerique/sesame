package factice_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
)

// Lignes posées, recopiées ou retirées hors de l'enclave, et arrêt d'une
// version en reprise (ARCHITECTURE.md §6.3, §6.4 ; décision 0080) : qui écrit
// dans la base peut bloquer, jamais effacer un geste du titulaire ni ouvrir.

var lea = ports.Verification{Status: "verified", FirstName: "Léa", LastName: "Martin", BirthDate: "1990-05-04"}

func TestLettreRejeteeJamaisResignee(t *testing.T) { // API.md §2.17
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	l := k.add("p-l", "proche", nil, nil)
	path := "titulaires/u-rejet/lettres/" + l.contact
	k.transmit(t, "inactivite")
	e.advance(time.Hour)
	old, oldCode := e.f.Base.Doc(path).Data, e.printed(0)
	ok(t, e.open("a").life(k.h)) // retour du titulaire : première lettre close
	e.advance(time.Hour)
	k.transmit(t, "insee")
	e.advance(time.Hour)
	c := e.open("b")
	id := str(ok(t, c.openCode(e.printed(1), str(e.f.Base.Doc(path).Data, "invitationLookup"))), "sessionId")
	ok(t, c.sid("session/identite/demarrer", id))
	e.f.Identity.Verdict(lea)
	old["identiteVerifieeLe"] = stampOf(e.now()) // contenu que Sésame n'a jamais signé
	e.f.Base.Tamper(path, old, e.now())
	ok(t, c.sid("session/identite/verifier", id))
	if e.f.Base.Doc(path).Data["sig"] != old["sig"] {
		t.Error("lettre rejetée signée de nouveau")
	}
	expect(t, e.open("c").openCode(oldCode, str(old, "invitationLookup")), 403, "code_refuse")
}

func TestArretVersionEnReprise(t *testing.T) { // ARCHITECTURE.md §6.3, §6.4
	for _, d := range []time.Duration{150 * time.Minute, 5 * time.Hour, 8 * 24 * time.Hour} {
		e := newEnv(t)
		e.advance(10 * time.Minute) // bornes de la version déposées
		e.f.Clock.Advance(d)        // toutes les instances arrêtées
		if err := e.f.Restart(context.Background(), "a"); err != nil {
			t.Fatal(err)
		}
		in := e.f.Server.Instances[0]
		for range 3 {
			if in.UpToDate(context.Background()) {
				t.Fatalf("arrêt de %v terminé sans reprise publiée", d)
			}
			e.f.Clock.Advance(10 * time.Minute)
			in.Tick(context.Background(), true)
		}
	}
}

func TestAnnulationMalgreFauxSignalement(t *testing.T) { // API.md §2.4, §2.9
	for _, n := range []int{1, 1001} { // un faux échu ; plus de faux que Sésame n'en lit
		e := newEnv(t)
		k := newCoffre(t, e, "u-rejet")
		p := k.add("p-1", "proche", nil, "p@exemple.fr")
		id := str(ok(t, e.signal("u-rejet", "insee")), "signalementId")
		e.walkTo(e.now().Add(24 * time.Hour))
		path := func(i int) string { return fmt.Sprintf("titulaires/u-rejet/signalements/%022d", i) }
		for i := range n {
			e.unsigned(path(i))
			d := e.f.Base.Doc(path(i)).Data
			d["signaleLe"] = stampOf(e.now()) // plus récent que le vrai
			e.f.Base.Tamper(path(i), d, e.now())
		}
		if r := e.open("a").life(k.h); n == 1 && sub(sub(r, "corps"), "signalement")["signalementId"] != id {
			t.Errorf("vie montre le faux signalement : %v", r)
		}
		if r := e.open("a").cancel(k.h, id); r["statut"] != 200.0 {
			t.Errorf("%d faux : annulation refusée : %v", n, r["erreur"])
		}
		e.walkTo(e.now().Add(8 * 24 * time.Hour))
		for i := range n {
			e.f.Base.Tamper(path(i), nil, e.now())
		}
		if r := e.open("b").openCode(p.code, p.lookup); r["erreur"] != "code_refuse" {
			t.Errorf("%d faux retirés : transmission malgré l'annulation : %v", n, r["statut"])
		}
	}
}

func TestIdentiteRienDInscrit(t *testing.T) { // API.md §2.17
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	s := k.transmit(t, "insee")
	path := "titulaires/u-rejet/identites/" + p.contact
	e.put(path, jcs.Object{"essaisIdentite": 2, "redactionsEnAttente": jcs.Array{}})
	c := e.open("b")
	id := str(ok(t, c.openCode(p.code, p.lookup)), "sessionId")
	ok(t, c.sid("session/identite/bascule", id))
	ok(t, c.sid("session/identite/demarrer", id))
	e.f.Identity.Verdict(lea)
	e.f.Identity.Set("Redact", true) // seule la suppression en attente s'inscrit
	e.reject("titulaires/u-rejet/signalements/" + str(s, "signalementId"))
	expect(t, c.sid("session/identite/verifier", id), 410, "session_expiree")
	d := e.f.Base.Doc(path).Data
	if pend, _ := d["redactionsEnAttente"].([]any); d["essaisIdentite"] != 2.0 || len(pend) != 1 {
		t.Fatalf("document d'identité après le refus : %v", d)
	}
}

func TestAnnulationFausseReinscrite(t *testing.T) { // API.md §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	id := str(ok(t, e.signal("u-rejet", "insee")), "signalementId")
	path := "titulaires/u-rejet/signalements/" + id
	d := e.f.Base.Doc(path).Data
	d["annuleLe"] = stampOf(e.now()) // jamais annulé par Sésame
	e.f.Base.Tamper(path, d, e.now())
	ok(t, e.open("a").cancel(k.h, id))
	ok(t, e.open("a").etat(k.h, nil, 0))
}

func TestMotifLettreRejetee(t *testing.T) { // API.md §2.14
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	l := k.add("p-l", "proche", nil, nil)
	k.transmit(t, "insee")
	e.advance(time.Hour)
	path := "titulaires/u-rejet/lettres/" + l.contact
	e.reject(path)
	expect(t, e.open("b").openCode(e.printed(0), str(e.f.Base.Doc(path).Data, "invitationLookup")), 403, "code_refuse")
	n := 0
	for _, x := range e.f.Journal.Events() {
		if x.Event == "code_refuse" {
			if n++; x.CodeErreur != "lettre_rejetee" {
				t.Fatalf("motif journalisé : %s", x.CodeErreur)
			}
		}
	}
	if n != 1 {
		t.Fatalf("codes refusés journalisés : %d", n)
	}
}

func TestPreuveDeVieMalgreFauxSignalement(t *testing.T) { // API.md §2.4
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	line := e.line("u-rejet")
	line["vivantLe"] = stampOf(e.now().Add(-months))
	e.put("titulaires/u-rejet", line)
	ok(t, e.signal("u-rejet", "inactivite"))
	faux := "titulaires/u-rejet/signalements/AAAAAAAAAAAAAAAAAAAAAA"
	e.unsigned(faux)
	for range 8 { // le titulaire ouvre son app chaque jour
		ok(t, e.open("a").life(k.h))
		e.walkTo(e.now().Add(24 * time.Hour))
	}
	e.f.Base.Tamper(faux, nil, e.now())
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
}

func TestAnnulationCleEtrangere(t *testing.T) { // ARCHITECTURE.md §6.3
	e := newEnv(t)
	newCoffre(t, e, "u-rejet")
	id := str(ok(t, e.signal("u-rejet", "insee")), "signalementId")
	x := newTitulaire("u-rejet")
	d := e.line("u-rejet")
	d["cleViePub"] = b64(x.pub) // sig fausse
	e.f.Base.Tamper("titulaires/u-rejet", d, e.now())
	expect(t, e.open("a").cancel(x, id), 400, "message_refuse")
}

func TestRepereOuvertureRejetee(t *testing.T) { // API.md §2.5
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	g := k.add("p-g", "gardien", "+33612345647", nil)
	path := "titulaires/u-rejet/ouvertures/AAAAAAAAAAAAAAAAAAAAAA"
	e.f.Base.Tamper(path, jcs.Object{"contactId": "p-g", "role": "gardien", "ouvertLe": "2999-01-01T00:00:00.000Z", "instanceId": "x",
		"ecritLe": stampOf(e.now()), "sig": "AAAA"}, e.now())
	o := e.payload(str(ok(t, e.open("a").etat(k.h, nil, 0)), "etat"), false)
	e.f.Base.Tamper(path, nil, e.now())
	k.session(t, g)
	o = e.payload(str(ok(t, e.open("a").etat(k.h, sub(o, "repere")["ouvertures"], 0)), "etat"), false)
	if len(o["ouvertures"].(jcs.Array)) != 1 {
		t.Fatalf("vraie ouverture cachée au titulaire : %v", o)
	}
}

func TestLigneRecopieeSousUnAutreChemin(t *testing.T) { // ARCHITECTURE.md §6, §6.3
	e := newEnv(t)
	k := newCoffre(t, e, "u-cible")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	enrolled(t, e, "u-autre")
	s := "/signalements/" + str(ok(t, e.signal("u-autre", "insee")), "signalementId")
	e.walkTo(e.now().Add(9 * 24 * time.Hour)) // à l'échéance, la tâche horaire réécrit et date la ligne
	d := e.f.Base.Doc("titulaires/u-autre" + s)
	e.f.Base.Tamper("titulaires/u-cible"+s, d.Data, d.UpdateTime.Add(time.Second))
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
}
